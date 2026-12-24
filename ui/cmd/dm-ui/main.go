// dm-ui is the devmesh panel: a small web server that listens on this device only and does
// what the "dm" command does, as the user who started it. It is started by "dm ui", and kept
// running by the system's service manager where there is one.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/audit"
	"github.com/chsotelo/devmesh/ui/internal/auth"
	"github.com/chsotelo/devmesh/ui/internal/config"
	"github.com/chsotelo/devmesh/ui/internal/demo"
	"github.com/chsotelo/devmesh/ui/internal/dmcli"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/internal/outbox"
	"github.com/chsotelo/devmesh/ui/internal/server"
	"github.com/chsotelo/devmesh/ui/internal/updater"
)

// version is set at build time (-ldflags "-X main.version=1.2.3").
var version = "dev"

// When the panel looks for a newer devmesh: soon after it starts, then now and then.
const (
	updateFirst = 45 * time.Second
	updateEvery = 30 * time.Minute
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, config.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "dm ui:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Parse(args, os.Getenv, os.Stderr)
	if err != nil {
		return err
	}
	switch cfg.Command {
	case "version":
		fmt.Println(version)
		return nil
	case "serve":
		return serve(cfg)
	case "start":
		info, err := ensureRunning(cfg)
		if err == nil {
			fmt.Println(info.URL)
		}
		return err
	case "stop":
		return stop(cfg)
	case "status":
		return status(cfg)
	case "link":
		return open(cfg, false)
	case "share":
		return share(cfg)
	}
	return open(cfg, cfg.Open)
}

// open gets the user into the panel: it makes sure the panel is running, mints a one-time
// sign-in link and shows it in the browser (or only prints it).
func open(cfg config.Config, browser bool) error { return openAt(cfg, browser, "") }

// share keeps what it was given (files, or text such as a link shared from another app) in the
// panel's outbox and opens the panel on the page that sends it: one tap on a machine from there.
func share(cfg config.Config) error {
	box, err := outbox.Open(cfg.StateDir)
	if err != nil {
		return err
	}
	done, err := stage(box, cfg.Share, cfg.ShareText, time.Now())
	if err != nil {
		return err
	}
	return openAt(cfg, cfg.Open, "/send?id="+done.ID)
}

// stage keeps what was shared in the outbox. An argument that names a regular file is that
// file, unless onlyText says everything is text (what another app shared through Android's
// share sheet: a text that happens to be a path on this device must not bring that file along).
// Text travels as one small text file.
func stage(box *outbox.Box, args []string, onlyText bool, now time.Time) (outbox.Batch, error) {
	batch, err := box.New()
	if err != nil {
		return outbox.Batch{}, err
	}
	defer batch.Abort()
	var text []string
	for _, arg := range args {
		info, err := os.Stat(arg)
		if onlyText || err != nil || !info.Mode().IsRegular() {
			text = append(text, arg)
			continue
		}
		f, err := os.Open(arg)
		if err != nil {
			return outbox.Batch{}, err
		}
		err = batch.Add(filepath.Base(arg), f)
		f.Close()
		if err != nil {
			return outbox.Batch{}, fmt.Errorf("%s: %w", filepath.Base(arg), err)
		}
	}
	if len(text) > 0 {
		name := "shared-" + now.Format("20060102-150405") + ".txt"
		if err := batch.Add(name, strings.NewReader(strings.Join(text, "\n")+"\n")); err != nil {
			return outbox.Batch{}, err
		}
	}
	return batch.Commit()
}

// openAt is open, going on to the panel's page next ("" for the first one).
func openAt(cfg config.Config, browser bool, next string) error {
	info, err := ensureRunning(cfg)
	if err != nil {
		return err
	}
	secret, err := auth.LoadSecret(cfg.StateDir)
	if err != nil {
		return err
	}
	token, err := secret.NewLinkToken(time.Now())
	if err != nil {
		return err
	}
	link := info.URL + "/auth?t=" + token
	if next != "" {
		link += "&next=" + url.QueryEscape(next)
	}
	if !browser {
		fmt.Println(link)
		return nil
	}
	fmt.Fprintf(os.Stderr, "\n  devmesh panel   %s\n\n  Opening it in your browser. If nothing opens, use this link\n  (works once, for %d minutes):\n  %s\n\n",
		info.URL, int(auth.LinkTTL/time.Minute), link)
	openBrowser(link)
	return nil
}

func status(cfg config.Config) error {
	info, ok := readRuntime(cfg.StateDir)
	if !ok {
		return errors.New("the panel is not running (start it with: dm ui)")
	}
	fmt.Printf("running at %s (pid %d)\n", info.URL, info.PID)
	return nil
}

func stop(cfg config.Config) error {
	info, ok := readRuntime(cfg.StateDir)
	if !ok {
		fmt.Println("the panel was not running")
		return nil
	}
	if err := syscall.Kill(info.PID, syscall.SIGTERM); err != nil {
		return err
	}
	fmt.Println("panel stopped")
	return nil
}

// serve runs the panel until it is interrupted.
func serve(cfg config.Config) error {
	// The panel acts with the keys of whoever runs it. Root has no devmesh identity of its
	// own, and a root-owned panel would be a way to act as root from a browser.
	if os.Geteuid() == 0 {
		return errors.New("refusing to run as root: start it as your own user")
	}
	if running, ok := readRuntime(cfg.StateDir); ok {
		return fmt.Errorf("the panel is already running at %s (open it with: dm ui)", running.URL)
	}
	secret, err := auth.LoadSecret(cfg.StateDir)
	if err != nil {
		return err
	}
	sessions, err := auth.OpenSessions(cfg.StateDir, secret, time.Now())
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)

	var srv *server.Server
	var backend mesh.Backend
	if cfg.Demo != "" {
		backend = demo.New(cfg.Demo)
	} else {
		client := dmcli.New(cfg.DM, func() string { return srv.Language() })
		client.UpdateLog = filepath.Join(cfg.StateDir, "update.log")
		backend = client
	}
	srv, err = server.New(server.Options{
		Backend:  backend,
		Secret:   secret,
		Sessions: sessions,
		Audit:    audit.Open(cfg.StateDir),
		Port:     cfg.Port,
		Demo:     cfg.Demo != "",
		Version:  version,
		StateDir: cfg.StateDir,
		Lang:     locale(),
		Log:      logger,
	})
	if err != nil {
		return err
	}

	listeners, err := listenLoopback(cfg)
	if err != nil {
		return err
	}
	info := runtimeInfo{PID: os.Getpid(), URL: panelURL(cfg)}
	if err := writeRuntime(cfg.StateDir, info); err != nil {
		closeAll(listeners)
		return err
	}
	defer removeRuntime(cfg.StateDir)

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      90 * time.Second, // an action on a sleeping machine can take a while
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          logger,
	}

	// The first page is drawn from what is asked now, before anyone opens it.
	go srv.Warm(context.Background())
	if cfg.Demo == "" {
		// Phones and Macs have nothing else that updates devmesh: the panel does.
		up := &updater.Updater{Backend: backend, StateDir: cfg.StateDir, Log: logger, Now: time.Now}
		go up.Run(context.Background(), updateFirst, updateEvery)
	}

	if cfg.Open {
		// In a terminal: show the way in. As a service nothing is printed, so no sign-in link
		// ever lands in a log; "dm ui" hands one out when somebody asks.
		token, err := secret.NewLinkToken(time.Now())
		if err != nil {
			closeAll(listeners)
			return err
		}
		link := info.URL + "/auth?t=" + token
		fmt.Fprintf(os.Stderr, "\n  devmesh panel   %s\n\n  Open this link (works once, for %d minutes):\n  %s\n\n  New link: dm ui link    Stop: Ctrl+C\n\n",
			info.URL, int(auth.LinkTTL/time.Minute), link)
		openBrowser(link)
	} else {
		logger.Printf("devmesh panel %s listening at %s (sign in with: dm ui)", version, info.URL)
	}

	stopped := make(chan os.Signal, 1)
	signal.Notify(stopped, os.Interrupt, syscall.SIGTERM)
	failed := make(chan error, len(listeners))
	for _, l := range listeners {
		go func(l net.Listener) { failed <- httpServer.Serve(l) }(l)
	}

	select {
	case err := <-failed:
		return err
	case <-stopped:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	return sessions.Flush(time.Now())
}

func closeAll(listeners []net.Listener) {
	for _, l := range listeners {
		l.Close()
	}
}

// locale is the language this device is set to.
func locale() string {
	for _, name := range []string{"DM_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			return v
		}
	}
	return ""
}

// listenLoopback opens the panel's port on the loopback addresses, and nowhere else: there is no
// option to listen anywhere else.
func listenLoopback(cfg config.Config) ([]net.Listener, error) {
	listener, err := net.Listen("tcp4", cfg.Addr())
	if err != nil {
		return nil, fmt.Errorf("cannot listen on %s: %w (another port: dm ui serve --port N)", cfg.Addr(), err)
	}
	listeners := []net.Listener{listener}
	// The friendly name may resolve to the IPv6 loopback first. A device without IPv6 simply
	// has no such address to listen on. But if another program already holds that address, it
	// would answer the friendly name in the panel's place (and be handed the sign-in link): the
	// panel refuses to start beside it instead of starting on IPv4 alone.
	l6, err := net.Listen("tcp6", cfg.Addr6())
	switch {
	case err == nil:
		listeners = append(listeners, l6)
	case errors.Is(err, syscall.EADDRINUSE):
		closeAll(listeners)
		return nil, fmt.Errorf("another program is listening on %s, where the panel's address leads: "+
			"the panel does not start beside it (find it with: lsof -i :%d)", cfg.Addr6(), cfg.Port)
	}
	return listeners, nil
}
