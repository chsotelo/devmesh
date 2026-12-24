package dmcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		func() error { _, _, err := b.Knocks(ctx, "1; id"); return err }(),
		b.AnswerKnock(ctx, "Lap", true),
		b.SendKnock(ctx, "fon", "9h", ""),
		b.SendKnock(ctx, "fon", "20m", "two\nlines"),
		b.SendKnock(ctx, "-fon", "20m", ""),
		func() error { _, err := b.SendFiles(ctx, "lap", nil); return err }(),
		func() error { _, err := b.SendFiles(ctx, "lap", []string{"relative.txt"}); return err }(),
		func() error { _, err := b.SendFiles(ctx, "lap", []string{"/tmp/a\tb"}); return err }(),
		func() error { _, err := b.SendFiles(ctx, "lap;id", []string{"/tmp/a"}); return err }(),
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

func TestKnocksKeepsOnlyValidRows(t *testing.T) {
	b, log := backend(t, `printf 'token\t42\n'
printf 'knock\tlap\t20m\t1700000000\tneed the photos\n'
printf 'knock\tdesk\t1h\t1700000000\t-\n'
printf 'knock\tBad Name\t20m\t1700000000\tx\n'
printf 'knock\tpc\tforever\t1700000000\tx\n'
printf 'knock\tpc\t20m\tsoon\tx\n'`)
	knocks, next, err := b.Knocks(context.Background(), "7")
	if err != nil {
		t.Fatal(err)
	}
	if next != "42" || len(knocks) != 2 {
		t.Fatalf("next %q, knocks %+v", next, knocks)
	}
	if k := knocks[0]; k.From != "lap" || k.Duration != "20m" || k.Reason != "need the photos" || k.At.Unix() != 1700000000 {
		t.Errorf("first knock = %+v", k)
	}
	if knocks[1].Reason != "" {
		t.Errorf("an empty reason became %q", knocks[1].Reason)
	}
	if !strings.Contains(logged(t, log), "_ui knocks wait 7") {
		t.Errorf("dm was called with %q", logged(t, log))
	}
}

func TestKnockAnswerAndReasonAreSingleArguments(t *testing.T) {
	b, log := backend(t, `printf 'ok\tknock\n'`)
	ctx := context.Background()
	if err := b.AnswerKnock(ctx, "lap", true); err != nil {
		t.Fatal(err)
	}
	if err := b.SendKnock(ctx, "fon", "20m", "copy $(id); the `photos`"); err != nil {
		t.Fatal(err)
	}
	got := logged(t, log)
	if !strings.Contains(got, "_ui knock-answer lap yes") || !strings.Contains(got, "_ui knock fon 20m copy $(id); the `photos`") {
		t.Errorf("dm was called with %q", got)
	}
}

func TestUpdateInfo(t *testing.T) {
	b, _ := backend(t, `printf 'update\t1.2.3\t1.3.0\t1\tauto\n'`)
	u, err := b.UpdateInfo(context.Background())
	if err != nil || u != (mesh.Update{Current: "1.2.3", Available: "1.3.0", Newer: true, Mode: mesh.UpdateAuto}) {
		t.Errorf("update = %+v, %v", u, err)
	}
	// The hub did not answer: nothing is newer, whatever the row claims.
	b, _ = backend(t, `printf 'update\t1.2.3\t-\t1\twhatever\n'`)
	u, err = b.UpdateInfo(context.Background())
	if err != nil || u != (mesh.Update{Current: "1.2.3", Mode: mesh.UpdateManual}) {
		t.Errorf("update without the hub = %+v, %v", u, err)
	}
}

func TestStartUpdateRunsDMOnItsOwn(t *testing.T) {
	b, log := backend(t, `echo updating`)
	if err := b.StartUpdate(context.Background()); err == nil {
		t.Fatal("an update started without a place to log it")
	}
	b.UpdateLog = filepath.Join(t.TempDir(), "update.log")
	if err := b.StartUpdate(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, _ := os.ReadFile(b.UpdateLog)
		if strings.Contains(string(out), "updating") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the update did not run; log: %q", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := logged(t, log); !strings.HasPrefix(got, "update") {
		t.Errorf("dm was called with %q, want plain \"update\"", got)
	}
}

func TestSendFiles(t *testing.T) {
	b, log := backend(t, `printf 'sent\tlap\t/home/dev/devmesh-inbox\t2\n'`)
	folder, err := b.SendFiles(context.Background(), "lap", []string{"/tmp/a b.txt", "/tmp/c.txt"})
	if err != nil || folder != "/home/dev/devmesh-inbox" {
		t.Fatalf("folder %q, %v", folder, err)
	}
	if !strings.Contains(logged(t, log), "_ui send lap /tmp/a b.txt /tmp/c.txt") {
		t.Errorf("dm was called with %q", logged(t, log))
	}
	b, _ = backend(t, `printf 'sent\tlap\t$(id)\t2\n'`)
	if _, err := b.SendFiles(context.Background(), "lap", []string{"/tmp/a"}); err == nil {
		t.Error("a folder that is not a plain path was accepted")
	}
}

func TestFirewallSaysWhetherItIsActive(t *testing.T) {
	for answer, want := range map[string]bool{"mesh\\t1\\ton": true, "mesh\\t1\\toff": false, "mesh\\t1": false} {
		b, _ := backend(t, "printf '"+answer+"\\nopen\\ttcp/22\\tssh\\n'")
		fw, err := b.Firewall(context.Background())
		if err != nil || !fw.Supported || fw.Active != want || len(fw.Open) != 1 {
			t.Errorf("%q: got %+v, %v; want active=%t", answer, fw, err, want)
		}
	}
}
