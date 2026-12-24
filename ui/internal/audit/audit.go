// Package audit keeps a record of every change made from the panel: what was asked, on which
// device, and whether devmesh did it. One JSON object per line, readable by the user only.
package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxSize = 1 << 20 // bytes before the log is rotated once

// Entry is one line of the log.
type Entry struct {
	Time   time.Time `json:"time"`
	Action string    `json:"action"`
	Target string    `json:"target,omitempty"`
	OK     bool      `json:"ok"`
	Error  string    `json:"error,omitempty"`
}

// Log appends entries to a file. A nil *Log records nothing.
type Log struct {
	mu   sync.Mutex
	path string
}

// Open returns the log kept in dir.
func Open(dir string) *Log { return &Log{path: filepath.Join(dir, "audit.log")} }

// Record appends one entry. Failing to write the log never fails the action itself.
func (l *Log) Record(e Entry) {
	if l == nil {
		return
	}
	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if info, err := os.Stat(l.path); err == nil && info.Size() > maxSize {
		_ = os.Rename(l.path, l.path+".1")
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}
