package server

import (
	"context"
	"net/http"
	"strings"
)

// The panel loads nothing from anywhere else and runs no inline code: every script and style is
// one of its own files. That is also why no template carries a <script> body or a style attribute.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; " +
	"worker-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// keyHeader carries the session's key: the second half of a session, kept by the browser in
// the storage of this exact origin (port included) and sent by the panel's own scripts. It is
// handed out once, when a sign-in link is redeemed, and never written into a page.
const keyHeader = "X-DM-Key"

type ctxKey int

const sessionKey ctxKey = iota

// protected answers only requests addressed to this device by name or loopback address, and
// puts the security headers on everything.
func (s *Server) protected(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		h.Set("Cache-Control", "no-store")
		// A page of another site that resolves its own name to 127.0.0.1 (DNS rebinding) arrives
		// with that name in Host: it gets nothing.
		if !s.origins[r.Host] {
			s.refused(r, "host")
			http.Error(w, "this address is not served here", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// recovered turns a crash in a handler into a plain 500.
func (s *Server) recovered(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				s.log.Printf("panic on %s %s: %v", r.Method, r.URL.Path, v)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// sessionOf returns the id of the signed-in browser behind r, or "".
func (s *Server) sessionOf(r *http.Request) string {
	c, err := r.Cookie(s.cookie)
	if err != nil || !s.sessions.Valid(c.Value, s.now()) {
		return ""
	}
	return c.Value
}

func sessionID(r *http.Request) string {
	id, _ := r.Context().Value(sessionKey).(string)
	return id
}

func withSession(r *http.Request, id string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), sessionKey, id))
}

// fetchSite is what the browser says about who made the request ("" from old browsers and
// from tools, which carry no cookie of a victim either).
func fetchSite(r *http.Request) string { return r.Header.Get("Sec-Fetch-Site") }

// refused notes a request the panel turned down, with what the browser said about it and
// nothing secret: enough to tell why a browser was refused, from panel.log.
func (s *Server) refused(r *http.Request, why string) {
	_, cookieErr := r.Cookie(s.cookie)
	s.log.Printf("refused (%s): %s %s host=%q site=%q mode=%q dest=%q origin=%q cookie=%t",
		why, r.Method, r.URL.Path, r.Host, fetchSite(r), r.Header.Get("Sec-Fetch-Mode"),
		r.Header.Get("Sec-Fetch-Dest"), r.Header.Get("Origin"), cookieErr == nil)
}

// embedded reports whether another site is loading the request into something of its own: a
// frame, a script, an image... That is the only way of asking for a page that is refused.
//
// Everything else is let through, because browsers start visits to the panel in many ways that
// are "another site" to them: the link "dm ui" opens, a home-screen icon, an installed app, a
// service worker passing the visit on. None of them lets another site read the answer (there
// is no CORS here), and a page is only ever read: changes have their own checks.
func embedded(r *http.Request) bool {
	switch fetchSite(r) {
	case "", "same-origin", "none":
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "", "document", "empty":
		return false
	}
	return true
}

// page serves a full page to a signed-in browser.
func (s *Server) page(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if embedded(r) {
			s.refused(r, "embedded page")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		id := s.sessionOf(r)
		if id == "" {
			http.Redirect(w, r, "/signin", http.StatusSeeOther)
			return
		}
		s.current.Store(s.langOf(r))
		r = withSession(r, id)
		next(w, r)
		s.warm(r)
	})
}

// partial serves a fragment, only to the panel's own pages.
func (s *Server) partial(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if site := fetchSite(r); site != "" && site != "same-origin" {
			s.refused(r, "fragment from elsewhere")
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		id := s.sessionOf(r)
		if id == "" || !s.sessions.CSRFValid(id, r.Header.Get(keyHeader)) {
			if id != "" {
				s.refused(r, "fragment without the session's key")
			}
			w.Header().Set("X-DM-Signin", "1")
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		next(w, withSession(r, id))
	})
}

// sameOrigin reports whether a change was asked by one of the panel's own pages: the Origin
// header names this exact address (port included), and the browser agrees.
func (s *Server) sameOrigin(r *http.Request) bool {
	if site := fetchSite(r); site != "" && site != "same-origin" {
		return false
	}
	return r.Header.Get("Origin") == "http://"+r.Host
}

func isJSON(r *http.Request) bool {
	ct := r.Header.Get("Content-Type")
	return ct == "application/json" || strings.HasPrefix(ct, "application/json;")
}
