package dmcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// fakeDM writes a "dm" that logs its arguments and stdin, then prints the given script's output.
func fakeDM(t *testing.T, body string) (path, log string) {
	t.Helper()
	dir := t.TempDir()
	path, log = filepath.Join(dir, "dm"), filepath.Join(dir, "log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>'" + log + "'\ncat >>'" + log + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path, log
}

func backend(t *testing.T, body string) (*Backend, string) {
	path, log := fakeDM(t, body)
	return New(path, func() string { return "en" }), log
}

func logged(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestDevicesKeepsOnlyValidRows(t *testing.T) {
	b, _ := backend(t, `printf 'device\tlap\tmachine\t10.0.0.2\t24\tdev\thome\taa:bb:cc:dd:ee:01\n'
printf 'device\tBAD NAME\tmachine\t10.0.0.3\t-\t-\t-\t-\n'
printf 'device\tfon\tphone\t<script>\t999\t-\t-\tzz\n'
printf 'noise\n'`)
	got, err := b.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d devices, want 2: %+v", len(got), got)
	}
	if got[0] != (mesh.Device{Name: "lap", Kind: "machine", IP: "10.0.0.2", Color: 24, User: "dev", LAN: "home", MAC: "aa:bb:cc:dd:ee:01"}) {
		t.Errorf("first device = %+v", got[0])
	}
	if got[1].IP != "" || got[1].Color != -1 || got[1].MAC != "" {
		t.Errorf("invalid fields were kept: %+v", got[1])
	}
}

func TestStatus(t *testing.T) {
	b, log := backend(t, `printf 'status\tlap\tlan\t1\t0\t0\tok\t-\n'`)
	s, err := b.Status(context.Background(), "lap")
	if err != nil {
		t.Fatal(err)
	}
	if !s.Online() || s.Path != mesh.PathLAN || !s.CanSuspend || s.CanOff || s.WhyText != "" {
		t.Errorf("status = %+v", s)
	}
	if !strings.Contains(logged(t, log), "_ui status lap") {
		t.Errorf("dm was called with %q", logged(t, log))
	}
}

func TestInvalidArgumentsNeverReachDM(t *testing.T) {
	b, log := backend(t, `echo ok`)
	ctx := context.Background()
	checks := []error{
		func() error { _, err := b.Status(ctx, "lap; rm -rf /"); return err }(),
		b.Power(ctx, "lap", "reboot"),
		b.Power(ctx, "$(id)", "off"),
		b.OpenDoor(ctx, "9h"),
		func() error { _, err := b.Ports(ctx, "-x"); return err }(),
		func() error { _, err := b.StartForward(ctx, "lap", 70000); return err }(),
		b.StopForward(ctx, 0),
		b.Approve(ctx, "fon", false, []string{"short"}),
		b.Approve(ctx, "fon", false, nil),
		b.Approve(ctx, "fon", false, []string{"AAAAAAAAAAAAAAAA\nBBBBBBBBBBBBBBBB"}),
		func() error { _, err := b.Invite(ctx, "hub-x", "", false); return err }(),
		func() error { _, err := b.Invite(ctx, "desk", "my lan", false); return err }(),
		b.Remove(ctx, "Desk", nil),
		func() error { _, err := b.Notify(ctx, "maybe"); return err }(),
	}
	for i, err := range checks {
		if !errors.Is(err, mesh.ErrInvalid) {
			t.Errorf("check %d: err = %v, want ErrInvalid", i, err)
		}
	}
	if got := logged(t, log); got != "" {
		t.Errorf("dm was run: %q", got)
	}
}

func TestApproveSendsCodesOnStdin(t *testing.T) {
	b, log := backend(t, `printf 'ok\tapprove\tfon\n'`)
	err := b.Approve(context.Background(), "fon", true, []string{"AAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBB"})
	if err != nil {
		t.Fatal(err)
	}
	want := "_ui approve fon signer\nAAAAAAAAAAAAAAAA\nBBBBBBBBBBBBBBBB\n"
	if got := logged(t, log); got != want {
		t.Errorf("dm saw %q, want %q", got, want)
	}
}

func TestErrorsBecomeOnePlainSentence(t *testing.T) {
	b, _ := backend(t, `printf 'noise first\n' >&2
printf '\033[31merror:\033[0m the hub refused\tit\n' >&2
exit 1`)
	err := b.Refresh(context.Background())
	var ce *mesh.CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want a CommandError", err)
	}
	if ce.Message != "the hub refused it" {
		t.Errorf("message = %q", ce.Message)
	}
}

func TestLanguageAndPrivateEnvironment(t *testing.T) {
	t.Setenv("DM_UI_DM", "/somewhere/dm")
	t.Setenv("DM_LANG", "en")
	path, _ := fakeDM(t, `printf 'self\tlap\tmachine\t10.0.0.2\tlinux\t1.2.3\tsigned\t1\thub.example.test\t'"$DM_LANG${DM_UI_DM:+LEAK}"'\n'`)
	b := New(path, func() string { return "es" })
	s, err := b.Self(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Lang != "es" {
		t.Errorf("lang = %q, want es without the server's private variables", s.Lang)
	}
	if s.Trust != "signed" || !s.Approver || s.Version != "1.2.3" || s.Hub != "hub.example.test" {
		t.Errorf("self = %+v", s)
	}
}

func TestInviteDecodesTheQR(t *testing.T) {
	b, log := backend(t, `printf 'join\tcurl -fsS https://hub.example.test/j/abc | bash\n'
printf 'note\tvalid 15 min\n'
printf 'qr\tPHN2Zz48L3N2Zz4=\n'`)
	inv, err := b.Invite(context.Background(), "desk", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Join != "curl -fsS https://hub.example.test/j/abc | bash" || len(inv.Notes) != 1 || string(inv.QRSVG) != "<svg></svg>" {
		t.Errorf("invite = %+v", inv)
	}
	if !strings.Contains(logged(t, log), "_ui invite desk - watch") {
		t.Errorf("dm was called with %q", logged(t, log))
	}
}

// On Android the kernel cannot follow dm's "#!/usr/bin/env bash": the panel must not depend on it.
func TestDMRunsEvenWhenItsFirstLineCannotBeFollowed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dm")
	script := "#!/no/such/interpreter bash\nprintf 'hub\\t1\\t1.2.3\\n'\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	h, err := New(path, nil).Hub(context.Background())
	if err != nil || !h.Reachable || h.Version != "1.2.3" {
		t.Errorf("hub = %+v, err = %v", h, err)
	}
}

func TestAClientThatCannotRunSaysSo(t *testing.T) {
	b := New(filepath.Join(t.TempDir(), "missing-dm"), nil)
	b.r.shell = "" // as on a device without bash in PATH
	err := b.Refresh(context.Background())
	var ce *mesh.CommandError
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "could not run dm") {
		t.Errorf("err = %v", err)
	}
}

func TestTimeout(t *testing.T) {
	path, _ := fakeDM(t, `sleep 5`)
	r := NewRunner(path, nil)
	_, err := r.run(context.Background(), call{timeout: 200_000_000, args: []string{"self"}})
	if !errors.Is(err, mesh.ErrTimeout) {
		t.Errorf("err = %v, want ErrTimeout", err)
	}
}
