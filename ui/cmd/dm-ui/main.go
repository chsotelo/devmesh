// dm-ui is the devmesh panel: a small web server that listens on this device only and does
// what the "dm" command does, as the user who started it. It is started by "dm ui".
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/audit"
	"github.com/chsotelo/devmesh/ui/internal/auth"
	"github.com/chsotelo/devmesh/ui/internal/config"
	"github.com/chsotelo/devmesh/ui/internal/demo"
	"github.com/chsotelo/devmesh/ui/internal/dmcli"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/internal/server"
)

// version is set at build time (-ldflags "-X main.version=1.2.3").
var version = "dev"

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
	case "link":
		return link(cfg)
	}
	return serve(cfg)
}

// serve runs the panel until it is interrupted.
func serve(cfg config.Config) error {
	// The panel acts with the keys of whoever runs it. Root has no devmesh identity of its
	// own, and a root-owned panel would be a way to act as root from a browser.
	if os.Geteuid() == 0 {
		return errors.New("refusing to run as root: start it as your own user")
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
		backend = dmcli.New(cfg.DM, func() string { return srv.Language() })
	}
	srv, err = server.New(server.Options{
		Backend:  backend,
		Secret:   secret,
		Sessions: sessions,
		Audit:    audit.Open(cfg.StateDir),
		Port:     cfg.Port,
		Demo:     cfg.Demo != "",
		Version:  version,
		Lang:     locale(),
		Log:      logger,
	})
	if err != nil {
		return err
	}

	// Loopback only, always: there is no option to listen anywhere else.
	listener, err := net.Listen("tcp4", cfg.Addr())
	if err != nil {
		if running, ok := readRuntime(cfg.StateDir); ok && running.URL == cfg.URL() {
			return fmt.Errorf("the panel is already running at %s (new link: dm ui link)", cfg.URL())
		}
		return fmt.Errorf("cannot listen on %s: %w (another port: dm ui --port N)", cfg.Addr(), err)
	}
	if err := writeRuntime(cfg.StateDir, runtimeInfo{PID: os.Getpid(), URL: cfg.URL()}); err != nil {
		listener.Close()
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

	token, err := secret.NewLinkToken(time.Now())
	if err != nil {
		listener.Close()
		return err
	}
	signIn := cfg.URL() + "/auth?t=" + token
	fmt.Fprintf(os.Stderr, "\n  devmesh panel   %s\n\n  Open this link (works once, for %d minutes):\n  %s\n\n  New link: dm ui link    Stop: Ctrl+C\n\n",
		cfg.URL(), int(auth.LinkTTL/time.Minute), signIn)
	if cfg.Open {
		openBrowser(signIn)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	failed := make(chan error, 1)
	go func() { failed <- httpServer.Serve(listener) }()

	select {
	case err := <-failed:
		return err
	case <-stop:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
	return sessions.Flush(time.Now())
}

// link prints a new sign-in link for the panel that is running.
func link(cfg config.Config) error {
	running, ok := readRuntime(cfg.StateDir)
	if !ok {
		return errors.New("the panel is not running (start it with: dm ui)")
	}
	secret, err := auth.LoadSecret(cfg.StateDir)
	if err != nil {
		return err
	}
	token, err := secret.NewLinkToken(time.Now())
	if err != nil {
		return err
	}
	fmt.Println(running.URL + "/auth?t=" + token)
	return nil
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
