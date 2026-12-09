// Package outbox holds what the user is about to send to a machine: files shared from another
// app (or picked in the panel) wait here, in a folder only the user can read, until a machine
// is chosen. A batch that is never sent is deleted after a while.
package outbox

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	// MaxFiles and MaxBytes bound one batch.
	MaxFiles = 50
	MaxBytes = 2 << 30
	// KeepFor is how long a batch nobody sent stays on disk.
	KeepFor = 2 * time.Hour

	maxName = 120
)

// ErrTooBig is returned when a batch goes over MaxBytes, and ErrTooMany over MaxFiles.
var (
	ErrTooBig  = errors.New("too much to send at once")
	ErrTooMany = errors.New("too many files at once")
	ErrNoBatch = errors.New("nothing is waiting to be sent under that name")
)

var idRE = regexp.MustCompile(`^[0-9a-f]{16}$`)

// File is one staged file.
type File struct {
	Name string
	Size int64
	Path string
}

// Batch is what was shared together.
type Batch struct {
	ID    string
	Files []File
	Bytes int64
}

// Box is the folder the batches live in.
type Box struct {
	dir string
	now func() time.Time
}

// Open returns the outbox under stateDir, emptied of what is too old.
func Open(stateDir string) (*Box, error) {
	b := &Box{dir: filepath.Join(stateDir, "outbox"), now: time.Now}
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(b.dir, 0o700); err != nil {
		return nil, err
	}
	b.Sweep()
	return b, nil
}

// ValidID reports whether s can name a batch.
func ValidID(s string) bool { return idRE.MatchString(s) }

// CleanName turns a name that came from another app into a plain file name: no folders, no
// control characters, nothing that starts with a dot or a dash.
func CleanName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = name[strings.LastIndex(name, "/")+1:]
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), strings.ContainsRune("._-+@()", r):
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune('_')
		}
	}
	name = strings.TrimLeft(b.String(), ".-")
	if r := []rune(name); len(r) > maxName {
		// The end holds the extension: keep it.
		name = string(r[len(r)-maxName:])
		name = strings.TrimLeft(name, ".-")
	}
	if name == "" {
		name = "file"
	}
	return name
}

// Writer stages one batch, file by file.
type Writer struct {
	box   *Box
	batch Batch
	dir   string
	done  bool
}

// New starts a batch.
func (b *Box) New() (*Writer, error) {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	id := hex.EncodeToString(raw)
	dir := filepath.Join(b.dir, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	return &Writer{box: b, batch: Batch{ID: id}, dir: dir}, nil
}

// Add copies r into the batch under a clean version of name.
func (w *Writer) Add(name string, r io.Reader) error {
	if len(w.batch.Files) >= MaxFiles {
		return ErrTooMany
	}
	name = w.free(CleanName(name))
	path := filepath.Join(w.dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	left := MaxBytes - w.batch.Bytes
	n, err := io.Copy(f, io.LimitReader(r, left+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > left {
		err = ErrTooBig
	}
	if err != nil {
		_ = os.Remove(path)
		return err
	}
	w.batch.Files = append(w.batch.Files, File{Name: name, Size: n, Path: path})
	w.batch.Bytes += n
	return nil
}

// free returns name, or name with a number when the batch already has one called that.
func (w *Writer) free(name string) string {
	taken := func(n string) bool {
		for _, f := range w.batch.Files {
			if f.Name == n {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		if n := base + "-" + itoa(i) + ext; !taken(n) {
			return n
		}
	}
}

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}

// Commit keeps the batch. An empty one is dropped.
func (w *Writer) Commit() (Batch, error) {
	w.done = true
	if len(w.batch.Files) == 0 {
		_ = os.RemoveAll(w.dir)
		return Batch{}, ErrNoBatch
	}
	return w.batch, nil
}

// Abort drops a batch that was not committed.
func (w *Writer) Abort() {
	if !w.done {
		w.done = true
		_ = os.RemoveAll(w.dir)
	}
}

// Get returns the batch called id.
func (b *Box) Get(id string) (Batch, error) {
	if !ValidID(id) {
		return Batch{}, ErrNoBatch
	}
	dir := filepath.Join(b.dir, id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Batch{}, ErrNoBatch
	}
	out := Batch{ID: id}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out.Files = append(out.Files, File{Name: e.Name(), Size: info.Size(), Path: filepath.Join(dir, e.Name())})
		out.Bytes += info.Size()
	}
	if len(out.Files) == 0 {
		return Batch{}, ErrNoBatch
	}
	sort.Slice(out.Files, func(i, j int) bool { return out.Files[i].Name < out.Files[j].Name })
	return out, nil
}

// Remove deletes a batch (it was sent, or the user dropped it).
func (b *Box) Remove(id string) {
	if ValidID(id) {
		_ = os.RemoveAll(filepath.Join(b.dir, id))
	}
}

// Sweep deletes the batches nobody sent in time.
func (b *Box) Sweep() {
	entries, err := os.ReadDir(b.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || b.now().Sub(info.ModTime()) > KeepFor || !ValidID(e.Name()) {
			_ = os.RemoveAll(filepath.Join(b.dir, e.Name()))
		}
	}
}
