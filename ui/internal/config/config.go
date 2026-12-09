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

// Host is the only address the panel ever listens on.
const Host = "127.0.0.1"

// Config is everything the server needs to start.
type Config struct {
	Command  string // "serve", "link" or "version"
	Port     int
	DM       string // path of the dm client
	StateDir string
	Demo     string // "", "machine" or "phone"
	Open     bool   // open the browser on start
}

// Addr is the listening address.
func (c Config) Addr() string { return Host + ":" + strconv.Itoa(c.Port) }

// URL is the panel's address in a browser.
func (c Config) URL() string { return "http://" + c.Addr() }

// ErrHelp is returned when the user asked for the usage text.
var ErrHelp = flag.ErrHelp

const usage = `dm ui: the devmesh panel in a browser tab.

  dm ui [--port N] [--no-open]   start the panel and open it
  dm ui link                     print a new one-time link for a panel that is running
  dm ui version

The panel listens on this device only (127.0.0.1) and does what "dm" does, as you.
`

// Parse reads the settings from args (without the program name) and the environment.
func Parse(args []string, getenv func(string) string, stderr io.Writer) (Config, error) {
	c := Config{Command: "serve", Open: true}
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		c.Command, args = args[0], args[1:]
	}
	switch c.Command {
	case "serve", "link", "version":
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
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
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
	if c.Command == "serve" && c.Demo == "" {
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
