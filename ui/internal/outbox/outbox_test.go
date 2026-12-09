package outbox

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg":                   "photo.jpg",
		"../../etc/passwd":            "passwd",
		`C:\Users\me\notes.txt`:       "notes.txt",
		"Captura de pantalla (2).png": "Captura_de_pantalla_(2).png",
		".bashrc":                     "bashrc",
		"-rf":                         "rf",
		"a\x00b\nc;$(id).sh":          "ab_c(id).sh",
		"":                            "file",
		"///":                         "file",
		"año.pdf":                     "año.pdf",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
	long := CleanName(strings.Repeat("x", 300) + ".tar.gz")
	if len(long) > maxName || !strings.HasSuffix(long, ".tar.gz") {
		t.Errorf("long name: %q", long)
	}
}

func TestBatchRoundTrip(t *testing.T) {
	box, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w, err := box.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "a.txt", "../b.txt"} {
		if err := w.Add(name, strings.NewReader("hello")); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := w.Commit()
	if err != nil {
		t.Fatal(err)
	}
	got, err := box.Get(batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range got.Files {
		names = append(names, f.Name)
		if filepath.Dir(f.Path) != filepath.Join(box.dir, batch.ID) {
			t.Errorf("%s is outside its batch", f.Path)
		}
		if info, _ := os.Stat(f.Path); info.Mode().Perm() != 0o600 {
			t.Errorf("%s is readable by others: %v", f.Name, info.Mode())
		}
	}
	if strings.Join(names, " ") != "a-2.txt a.txt b.txt" || got.Bytes != 15 {
		t.Fatalf("batch: %v, %d bytes", names, got.Bytes)
	}
	box.Remove(batch.ID)
	if _, err := box.Get(batch.ID); !errors.Is(err, ErrNoBatch) {
		t.Fatalf("after Remove: %v", err)
	}
}

func TestOnlyItsOwnBatchesAreReachable(t *testing.T) {
	box, _ := Open(t.TempDir())
	for _, id := range []string{"", "..", "../outbox", "zzzzzzzzzzzzzzzz", "0123456789abcdef/..", "0123456789ABCDEF"} {
		if _, err := box.Get(id); !errors.Is(err, ErrNoBatch) {
			t.Errorf("Get(%q) = %v", id, err)
		}
	}
}

func TestEmptyAndAbortedBatchesLeaveNothing(t *testing.T) {
	box, _ := Open(t.TempDir())
	w, _ := box.New()
	if _, err := w.Commit(); !errors.Is(err, ErrNoBatch) {
		t.Fatalf("empty commit: %v", err)
	}
	w, _ = box.New()
	_ = w.Add("x", strings.NewReader("x"))
	w.Abort()
	if entries, _ := os.ReadDir(box.dir); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

func TestTooManyFiles(t *testing.T) {
	box, _ := Open(t.TempDir())
	w, _ := box.New()
	defer w.Abort()
	for i := 0; i < MaxFiles; i++ {
		if err := w.Add("f", strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Add("f", strings.NewReader("x")); !errors.Is(err, ErrTooMany) {
		t.Fatalf("file %d: %v", MaxFiles+1, err)
	}
}

func TestSweepDropsWhatNobodySent(t *testing.T) {
	box, _ := Open(t.TempDir())
	w, _ := box.New()
	_ = w.Add("x", strings.NewReader("x"))
	batch, _ := w.Commit()
	_ = os.WriteFile(filepath.Join(box.dir, "stray"), nil, 0o600)
	box.Sweep()
	if _, err := box.Get(batch.ID); err != nil {
		t.Fatal("a fresh batch was swept")
	}
	if _, err := os.Stat(filepath.Join(box.dir, "stray")); err == nil {
		t.Fatal("a stray file was kept")
	}
	box.now = func() time.Time { return time.Now().Add(KeepFor + time.Minute) }
	box.Sweep()
	if _, err := box.Get(batch.ID); !errors.Is(err, ErrNoBatch) {
		t.Fatal("an old batch was kept")
	}
}
