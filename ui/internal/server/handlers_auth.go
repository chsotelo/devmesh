package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/auth"
)

type signInView struct {
	Page
	Failed bool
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
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// setSession writes the session cookie. It is HttpOnly (no script reads it) and SameSite=Strict.
// It is not marked Secure: the panel is plain HTTP on the loopback address, which never leaves
// this device, and browsers disagree on Secure cookies there.
func (s *Server) setSession(w http.ResponseWriter, id string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookie,
		Value:    id,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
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
	http.SetCookie(w, &http.Cookie{Name: langCookie, Value: in.Lang, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return result{Target: in.Lang, Data: map[string]bool{"reload": true}}, nil
}
