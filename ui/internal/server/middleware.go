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

const csrfHeader = "X-DM-CSRF"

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

func isNavigation(r *http.Request) bool {
	return r.Method == http.MethodGet && r.Header.Get("Sec-Fetch-Mode") == "navigate" &&
		r.Header.Get("Sec-Fetch-Dest") == "document"
}

// page serves a full page to a signed-in browser. Another site may link to it (a navigation),
// but may not load it any other way.
func (s *Server) page(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if site := fetchSite(r); site != "" && site != "same-origin" && site != "none" && !isNavigation(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		id := s.sessionOf(r)
		if id == "" {
			http.Redirect(w, r, "/signin", http.StatusSeeOther)
			return
		}
		s.current.Store(s.langOf(r))
		next(w, withSession(r, id))
	})
}

// partial serves a fragment, only to the panel's own pages.
func (s *Server) partial(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if site := fetchSite(r); site != "" && site != "same-origin" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		id := s.sessionOf(r)
		if id == "" {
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
