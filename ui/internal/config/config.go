// Package config turns the command line and the environment into the panel's settings.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// DefaultPort is where the panel listens unless told otherwise. A fixed port keeps the address
// (and with it the installed app and the saved session) the same from one start to the next.
const DefaultPort = 7373

// Host is the address the panel listens on: this device and nothing else. (The IPv6 loopback,
// Host6, is added when the device has one, because the friendly name may resolve to it.)
const (
	Host  = "127.0.0.1"
	Host6 = "::1"
)

// FriendlyHost is the name people type. Every name under "localhost" means "this device"
// (RFC 6761): browsers resolve it to the loopback address by themselves, so nothing has to be
// added to a hosts file and nothing is announced on the network.
const FriendlyHost = "devmesh.localhost"

// Config is everything the server needs to start.
type Config struct {
	Command   string   // "open", "serve", "start", "stop", "status", "link", "share" or "version"
	Share     []string // what "share" was given: files, or text such as a link
	ShareText bool     // Share is text only, even where it names a file (--text)
	Port      int
	DM        string // path of the dm client
	StateDir  string
	Demo      string // "", "machine" or "phone"
	Open      bool   // open the browser on start
}

// Addr is the listening address.
func (c Config) Addr() string { return Host + ":" + strconv.Itoa(c.Port) }

// Addr6 is the listening address on the IPv6 loopback.
func (c Config) Addr6() string { return "[" + Host6 + "]:" + strconv.Itoa(c.Port) }

// URL is the panel's address by number, which always works.
func (c Config) URL() string { return "http://" + c.Addr() }

// FriendlyURL is the panel's address by name.
func (c Config) FriendlyURL() string { return "http://" + FriendlyHost + ":" + strconv.Itoa(c.Port) }

// NeedsClient reports whether the command talks to the mesh (and so needs the dm client).
func (c Config) NeedsClient() bool {
	return c.Demo == "" && (c.Command == "serve" || c.Command == "start" || c.Command == "open" || c.Command == "share")
}

// ErrHelp is returned when the user asked for the usage text.
var ErrHelp = flag.ErrHelp

const usage = `dm ui: the devmesh panel in a browser tab.

  dm ui                 open the panel, signed in (starts it in the background if needed)
  dm ui link            print a one-time sign-in link instead of opening the browser
  dm ui share FILE...   open the panel ready to send those files to a machine (dm share)
  dm ui share --text -- TEXT   the same for a text or a link (never read as a file name)
  dm ui status          is it running, and where
  dm ui start | stop    start it in the background | stop it
  dm ui serve           run it in this terminal (what the system service runs)
  dm ui version

  --port N              port on this device (default 7373)
  --no-open             do not open the browser

The panel listens on this device only and does what "dm" does, as you. Once installed it is
kept running for you, at http://devmesh.localhost:7373
`

// Parse reads the settings from args (without the program name) and the environment.
func Parse(args []string, getenv func(string) string, stderr io.Writer) (Config, error) {
	c := Config{Command: "open", Open: true}
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		c.Command, args = args[0], args[1:]
	}
	switch c.Command {
	case "open", "serve", "start", "stop", "status", "link", "share", "version":
	case "help":
		fmt.Fprint(stderr, usage)
		return c, ErrHelp
	default:
		return c, fmt.Errorf("unknown command %q (try: dm ui help)", c.Command)
	}

	fs := flag.NewFlagSet("dm ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	port := DefaultPort
	if v := getenv("DM_UI_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			port = n
		}
	}
	noOpen := false
	fs.IntVar(&c.Port, "port", port, "port on 127.0.0.1")
	fs.BoolVar(&noOpen, "no-open", false, "do not open the browser")
	fs.StringVar(&c.DM, "dm", getenv("DM_UI_DM"), "path of the dm client")
	fs.StringVar(&c.StateDir, "state", getenv("DM_UI_STATE"), "directory for the panel's own files")
	fs.StringVar(&c.Demo, "demo", "", "show made-up devices instead of the mesh: machine or phone")
	fs.BoolVar(&c.ShareText, "text", false, "share: what follows is text, never a file name")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if c.Command == "share" {
		if fs.NArg() == 0 {
			return c, errors.New("share what? (dm share <file>...)")
		}
		c.Share = fs.Args()
	} else if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c.Open = !noOpen
	if c.Port < 1024 || c.Port > 65535 {
		return c, errors.New("the port must be between 1024 and 65535")
	}
	switch c.Demo {
	case "", "machine", "phone":
	default:
		return c, errors.New(`--demo takes "machine" or "phone"`)
	}
	if c.StateDir == "" {
		dir, err := defaultStateDir(getenv)
		if err != nil {
			return c, err
		}
		c.StateDir = dir
	}
	if c.Demo != "" {
		// The demo never shares sessions or the audit log with the real panel.
		c.StateDir = filepath.Join(c.StateDir, "demo")
	}
	if c.NeedsClient() {
		if c.DM == "" {
			path, err := exec.LookPath("dm")
			if err != nil {
				return c, errors.New(`the "dm" client was not found (start the panel with: dm ui)`)
			}
			c.DM = path
		}
		abs, err := filepath.Abs(c.DM)
		if err != nil {
			return c, err
		}
		c.DM = abs
	}
	return c, nil
}

func defaultStateDir(getenv func(string) string) (string, error) {
	if x := getenv("XDG_STATE_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "devmesh", "ui"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "devmesh", "ui"), nil
}
