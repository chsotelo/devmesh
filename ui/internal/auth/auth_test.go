package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func secret(t *testing.T) (Secret, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	s, err := LoadSecret(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestSecretIsPrivateAndStable(t *testing.T) {
	s, dir := secret(t)
	info, err := os.Stat(filepath.Join(dir, "secret"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("secret mode = %04o, want 0600", info.Mode().Perm())
	}
	again, err := LoadSecret(dir)
	if err != nil || string(again) != string(s) {
		t.Errorf("second load: err=%v same=%v", err, string(again) == string(s))
	}
	if err := os.Chmod(filepath.Join(dir, "secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSecret(dir); err == nil {
		t.Error("a secret readable by others was accepted")
	}
}

func TestLinkWorksOnceAndExpires(t *testing.T) {
	s, _ := secret(t)
	links := NewLinks(s)
	tok, err := s.NewLinkToken(t0)
	if err != nil {
		t.Fatal(err)
	}
	if !links.Redeem(tok, t0.Add(time.Minute)) {
		t.Fatal("a fresh link was refused")
	}
	if links.Redeem(tok, t0.Add(2*time.Minute)) {
		t.Error("a link worked twice")
	}
	late, _ := s.NewLinkToken(t0)
	if links.Redeem(late, t0.Add(LinkTTL)) {
		t.Error("an expired link was accepted")
	}
}

func TestLinkForgeriesAreRefused(t *testing.T) {
	s, _ := secret(t)
	other, _ := secret(t)
	links := NewLinks(s)
	tok, _ := s.NewLinkToken(t0)
	parts := strings.Split(tok, ".")
	far := "9999999999"
	foreign, _ := other.NewLinkToken(t0)
	for name, forged := range map[string]string{
		"empty":           "",
		"garbage":         "a.b.c",
		"longer expiry":   far + "." + parts[1] + "." + parts[2],
		"other nonce":     parts[0] + ".AAAA." + parts[2],
		"other secret":    foreign,
		"missing mac":     parts[0] + "." + parts[1] + ".",
		"session as link": parts[0] + "." + parts[1] + "." + b64.EncodeToString(s.mac("csrf", parts[0], parts[1])),
	} {
		if links.Redeem(forged, t0) {
			t.Errorf("%s: accepted", name)
		}
	}
	if !links.Redeem(tok, t0) {
		t.Error("the genuine link stopped working after the forgeries")
	}
}

func TestSessionsLifeCycle(t *testing.T) {
	s, dir := secret(t)
	sessions, err := OpenSessions(dir, s, t0)
	if err != nil {
		t.Fatal(err)
	}
	id, err := sessions.Create("browser", t0)
	if err != nil {
		t.Fatal(err)
	}
	if !sessions.Valid(id, t0.Add(time.Hour)) {
		t.Fatal("a new session is not valid")
	}
	if sessions.Valid("someone-else", t0) || sessions.Valid("", t0) {
		t.Error("an unknown id is valid")
	}
	data, _ := os.ReadFile(filepath.Join(dir, "sessions.json"))
	if strings.Contains(string(data), id) {
		t.Error("the session id itself is stored on disk")
	}
	// Survives a restart.
	reopened, err := OpenSessions(dir, s, t0.Add(2*time.Hour))
	if err != nil || !reopened.Valid(id, t0.Add(2*time.Hour)) {
		t.Errorf("session lost on restart (err=%v)", err)
	}
	// Idle and absolute limits.
	if reopened.Valid(id, t0.Add(2*time.Hour+SessionIdle+time.Minute)) {
		t.Error("an idle session is still valid")
	}
	id2, _ := reopened.Create("browser", t0)
	now := t0
	for now.Sub(t0) <= SessionTTL {
		now = now.Add(24 * time.Hour)
		reopened.Valid(id2, now)
	}
	if reopened.Valid(id2, now) {
		t.Error("a session outlived its absolute limit")
	}
}

func TestSignOut(t *testing.T) {
	s, dir := secret(t)
	sessions, _ := OpenSessions(dir, s, t0)
	a, _ := sessions.Create("a", t0)
	b, _ := sessions.Create("b", t0)
	if err := sessions.Delete(a, t0); err != nil {
		t.Fatal(err)
	}
	if sessions.Valid(a, t0) || !sessions.Valid(b, t0) {
		t.Error("sign out hit the wrong session")
	}
	if all, cur := sessions.List(b); len(all) != 1 || cur != 0 {
		t.Errorf("list = %d sessions, current %d", len(all), cur)
	}
	if err := sessions.DeleteAll(t0); err != nil {
		t.Fatal(err)
	}
	if sessions.Valid(b, t0) {
		t.Error("a session survived sign out everywhere")
	}
}

func TestCSRFBelongsToOneSession(t *testing.T) {
	s, dir := secret(t)
	sessions, _ := OpenSessions(dir, s, t0)
	a, _ := sessions.Create("a", t0)
	b, _ := sessions.Create("b", t0)
	tok := sessions.CSRFToken(a)
	if !sessions.CSRFValid(a, tok) {
		t.Error("the session's own token was refused")
	}
	if sessions.CSRFValid(b, tok) || sessions.CSRFValid(a, "") || sessions.CSRFValid("", tok) || sessions.CSRFValid(a, "!!") {
		t.Error("a foreign or empty token was accepted")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	if !l.Allow(t0) || !l.Allow(t0) || l.Allow(t0) {
		t.Error("limit of 2 not enforced")
	}
	if !l.Allow(t0.Add(time.Minute)) {
		t.Error("the window did not reset")
	}
}
