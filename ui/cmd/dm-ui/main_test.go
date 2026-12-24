package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/config"
	"github.com/chsotelo/devmesh/ui/internal/outbox"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestThePanelListensOnLoopbackOnly(t *testing.T) {
	cfg := config.Config{Port: freePort(t)}
	listeners, err := listenLoopback(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(listeners)
	for _, l := range listeners {
		if ip := l.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
			t.Errorf("listening on %s", l.Addr())
		}
	}
}

// Another program on the IPv6 loopback would answer devmesh.localhost in the panel's place.
func TestThePanelDoesNotStartBesideAnotherProgramOnItsAddress(t *testing.T) {
	cfg := config.Config{Port: freePort(t)}
	squatter, err := net.Listen("tcp6", cfg.Addr6())
	if err != nil {
		t.Skipf("no IPv6 loopback here: %v", err)
	}
	defer squatter.Close()
	listeners, err := listenLoopback(cfg)
	if err == nil {
		closeAll(listeners)
		t.Fatal("the panel started beside a program on its IPv6 address")
	}
	if !strings.Contains(err.Error(), "another program") {
		t.Errorf("error = %v", err)
	}
	// And it let go of the IPv4 port it had opened.
	if l, err := net.Listen("tcp4", cfg.Addr()); err != nil {
		t.Errorf("the IPv4 port was kept: %v", err)
	} else {
		l.Close()
	}
}

func TestSharedTextThatNamesAFileIsOnlyText(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "id_devmesh")
	if err := os.WriteFile(secret, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	box, err := outbox.Open(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	// From the share sheet (--text): the path travels as text, the key stays where it is.
	batch, err := stage(box, []string{secret}, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Files) != 1 || !strings.HasSuffix(batch.Files[0].Name, ".txt") {
		t.Fatalf("staged: %+v", batch.Files)
	}
	data, _ := os.ReadFile(batch.Files[0].Path)
	if strings.Contains(string(data), "PRIVATE KEY") || strings.TrimSpace(string(data)) != secret {
		t.Errorf("the text file holds %q", data)
	}
	// From the user's own "dm share FILE": the file itself.
	batch, err = stage(box, []string{secret}, false, time.Now())
	if err != nil || len(batch.Files) != 1 || batch.Files[0].Name != "id_devmesh" {
		t.Fatalf("a file shared by name: %+v %v", batch.Files, err)
	}
}
