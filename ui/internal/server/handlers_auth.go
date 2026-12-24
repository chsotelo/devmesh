package server

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/auth"
)

type signInView struct {
	Page
	Failed bool
	Next   string // where the panel goes on after signing in
	Key    string // the session's key, handed to the browser once (see keyHeader)
}

// The only places a sign-in link may lead besides the first page: a batch waiting to be sent
// ("dm share" opens the panel there).
var nextRE = regexp.MustCompile(`^/send\?id=[0-9a-f]{16}$`)

func nextOf(r *http.Request) string {
	if next := r.URL.Query().Get("next"); nextRE.MatchString(next) {
		return next
	}
	return "/"
}

// signInPage explains how to get in: with the one-time link "dm ui" prints.
func (s *Server) signInPage(w http.ResponseWriter, r *http.Request) {
	if s.sessionOf(r) != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	p := s.newPage(r, "")
	p.Title = p.T("signin.title")
	s.renderPage(w, http.StatusOK, "signin", "bare", signInView{Page: p, Failed: r.URL.Query().Has("failed")})
}

// tokenOf accepts the token alone or the whole link pasted into the sign-in form.
func tokenOf(raw string) string {
	raw = strings.TrimSpace(raw)
	if i := strings.LastIndex(raw, "t="); i >= 0 {
		raw = raw[i+2:]
	}
	return raw
}

// signIn trades a one-time link for a session cookie.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	if !s.signIns.Allow(now) {
		http.Error(w, "too many attempts, wait a minute", http.StatusTooManyRequests)
		return
	}
	if !s.links.Redeem(tokenOf(r.URL.Query().Get("t")), now) {
		http.Redirect(w, r, "/signin?failed", http.StatusSeeOther)
		return
	}
	id, err := s.sessions.Create(r.UserAgent(), now)
	if err != nil {
		s.log.Printf("sign in: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.setSession(w, id, int(auth.SessionTTL/time.Second))
	// Not a redirect: a link opened from another app (the terminal on a phone, a chat) starts a
	// navigation that browsers treat as coming from another site, and some do not send a cookie
	// set half way through it. This page is the end of that navigation; going on from here is
	// the panel's own.
	p := s.newPage(r, "")
	p.Title = p.T("signin.done")
	// The page stores the session's key in the browser (key.js) and goes on to the panel. It is
	// not a Refresh header: the key must be stored before the browser leaves the page.
	next := nextOf(r)
	s.renderPage(w, http.StatusOK, "welcome", "bare", signInView{Page: p, Next: next, Key: s.sessions.CSRFToken(id)})
}

// setSession writes the session cookie. It is HttpOnly: no script reads it.
//
// The cookie alone is not enough to use the panel. Browsers send a cookie to every port of the
// host it was set for, so any program listening on another loopback port (another app on a
// phone, another user of a computer) can get the browser to hand it over. Everything that reads
// the mesh in a fragment or changes it also needs the session's key (keyHeader), which only the
// panel's own pages can read: it lives in the browser's storage of this origin, port included.
//
// SameSite is Lax, not Strict: with Strict, opening the panel from anywhere outside it (the
// link "dm ui" hands to the browser, a bookmark in another app, a home-screen shortcut on some
// phones) arrives without the cookie and looks signed out. Lax sends it on such top-level
// visits and on nothing else from other sites. No protection relies on it: a visit only reads
// a page, and every change needs the panel's own origin, JSON and the session's token.
//
// It is not marked Secure: the panel is plain HTTP on the loopback address, which never leaves
// this device, and browsers disagree on Secure cookies there.
func (s *Server) setSession(w http.ResponseWriter, id string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookie,
		Value:    id,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// apiLock signs this browser out.
func (s *Server) apiLock(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	if err := s.sessions.Delete(sessionID(r), s.now()); err != nil {
		return result{}, err
	}
	s.setSession(w, "", -1)
	return result{Data: map[string]string{"redirect": "/signin"}}, nil
}

// apiLockAll signs every browser out.
func (s *Server) apiLockAll(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	if err := s.sessions.DeleteAll(s.now()); err != nil {
		return result{}, err
	}
	s.setSession(w, "", -1)
	return result{Data: map[string]string{"redirect": "/signin"}}, nil
}

// apiLanguage remembers the language the user picked.
func (s *Server) apiLanguage(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Lang string `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	if !s.words.Has(in.Lang) {
		return result{}, refuse("error.invalid")
	}
	http.SetCookie(w, &http.Cookie{Name: langCookie, Value: in.Lang, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return result{Target: in.Lang, Data: map[string]bool{"reload": true}}, nil
}
