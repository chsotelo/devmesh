package server

import (
	"context"
	"net/http"
	"time"
)

// How long an answer is shown before it is asked again (it is still shown while it is).
const (
	doorsTTL    = 10 * time.Second
	portsTTL    = 10 * time.Second
	forwardsTTL = 5 * time.Second
	pendingTTL  = 15 * time.Second
	trustTTL    = 30 * time.Second
	notifyTTL   = 30 * time.Second
	firewallTTL = time.Minute
	updateTTL   = 10 * time.Minute
)

// The questions the panel remembers the answer to.
const (
	keyDoors    = "doors"
	keyPorts    = "ports:" // + machine
	keyForwards = "forwards"
	keyPending  = "pending"
	keyTrust    = "trust"
	keyNotify   = "notify"
	keyFirewall = "firewall"
	keyUpdate   = "update"
)

// refreshingHeader tells the page that what it just got is being asked again, so it looks once
// more in a moment instead of waiting for its next turn.
const refreshingHeader = "X-DM-Refreshing"

// known is an answer of the cache with its type back.
type known[T any] struct {
	Value      T
	Err        error
	Known      bool
	Refreshing bool
}

// recalled answers from what the panel remembers. A page asks without waiting (and shows a
// placeholder for what was never asked); the part that fills the placeholder waits.
func recalled[T any](ctx context.Context, s *Server, key string, ttl time.Duration, wait bool, ask func(context.Context) (T, error)) known[T] {
	a := s.recall.Get(ctx, key, ttl, wait, func(ctx context.Context) (any, error) { return ask(ctx) })
	out := known[T]{Err: a.Err, Known: a.Known, Refreshing: a.Refreshing}
	if v, ok := a.Value.(T); ok {
		out.Value = v
	}
	return out
}

// versionHeader carries the panel's version with every refreshed part of a page.
const versionHeader = "X-DM-Version"

func markRefreshing(w http.ResponseWriter, refreshing bool) {
	if refreshing {
		w.Header().Set(refreshingHeader, "1")
	}
}

// warm asks, without waiting, for what the other pages show when that is old or was never asked,
// so that the page opened next is already drawn from an answer.
func (s *Server) warm(r *http.Request) {
	s.doors(r, false)
	s.forwards(r, false)
	s.pending(r, false)
	recalled(r.Context(), s, keyTrust, trustTTL, false, s.backend.Trust)
	recalled(r.Context(), s, keyFirewall, firewallTTL, false, s.backend.Firewall)
	s.update(r, false)
	recalled(r.Context(), s, keyNotify, notifyTTL, false, func(ctx context.Context) (string, error) {
		return s.backend.Notify(ctx, "status")
	})
}

// Warm asks for what the first page shows before anyone opens it (when the panel starts).
func (s *Server) Warm(ctx context.Context) {
	s.fleet.View(ctx)
}
