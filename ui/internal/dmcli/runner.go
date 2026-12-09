// Package dmcli is the mesh.Backend that runs the installed "dm" client. It only ever calls
// "dm _ui <verb> ..." with arguments that passed validation, never through a shell, and it
// reads the answer as rows of tab-separated fields.
package dmcli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const (
	maxOutput   = 1 << 20 // bytes of stdout kept from one command
	maxStderr   = 16 << 10
	maxMessage  = 300 // characters of an error shown to the user
	readWorkers = 6   // read-only commands running at once
	waitDelay   = 3 * time.Second
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// Runner executes "dm _ui" commands.
type Runner struct {
	path  string
	lang  func() string
	reads chan struct{}
	write sync.Mutex // one change to the mesh at a time
}

// NewRunner returns a Runner for the dm client at path. lang gives the language the client's
// sentences should come in ("en", "es").
func NewRunner(path string, lang func() string) *Runner {
	return &Runner{path: path, lang: lang, reads: make(chan struct{}, readWorkers)}
}

type call struct {
	timeout time.Duration
	stdin   string
	change  bool // serialised with every other change
	args    []string
}

// run executes one command and returns its rows.
func (r *Runner) run(ctx context.Context, c call) ([][]string, error) {
	if c.change {
		r.write.Lock()
		defer r.write.Unlock()
	} else {
		select {
		case r.reads <- struct{}{}:
			defer func() { <-r.reads }()
		case <-ctx.Done():
			return nil, mesh.ErrTimeout
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, r.path, append([]string{"_ui"}, c.args...)...)
	cmd.Env = r.env()
	cmd.Stdin = strings.NewReader(c.stdin)
	stdout := &capped{max: maxOutput}
	stderr := &capped{max: maxStderr}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// A helper that outlives dm (a forward, a door) must not keep the command "running".
	cmd.WaitDelay = waitDelay
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, mesh.ErrTimeout
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil, &mesh.CommandError{Message: userMessage(stderr.String())}
	}
	return parseRows(stdout.String()), nil
}

// env is the client's environment: the server's own, with the language the user picked.
func (r *Runner) env() []string {
	env := make([]string, 0, len(os.Environ())+2)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "DM_LANG=") || strings.HasPrefix(kv, "DM_UI_") {
			continue
		}
		env = append(env, kv)
	}
	if r.lang != nil {
		env = append(env, "DM_LANG="+r.lang())
	}
	return append(env, "DM_AUTO_UPDATE=0")
}

// userMessage turns what dm wrote on stderr into one plain sentence.
func userMessage(stderr string) string {
	clean := ansiRE.ReplaceAllString(stderr, "")
	msg := ""
	for _, line := range strings.Split(clean, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "error:"); ok {
			msg = strings.TrimSpace(rest)
			continue
		}
		if msg == "" {
			msg = line
		}
	}
	msg = strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f {
			return ' '
		}
		return c
	}, msg)
	if r := []rune(msg); len(r) > maxMessage {
		msg = string(r[:maxMessage]) + "…"
	}
	if msg == "" {
		msg = "devmesh did not say why"
	}
	return msg
}

// parseRows splits the answer into rows of fields. An empty field is written "-".
func parseRows(out string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		for i, f := range fields {
			if f == "-" {
				fields[i] = ""
			}
		}
		rows = append(rows, fields)
	}
	return rows
}

// capped is a buffer that keeps the first max bytes and drops the rest.
type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) > room {
			c.buf.Write(p[:room])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *capped) String() string { return c.buf.String() }
