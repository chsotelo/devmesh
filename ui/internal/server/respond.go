package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/audit"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const maxBody = 8 << 10 // bytes of an action's JSON

// reply is the JSON every action answers with.
type reply struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

// result is what an action hands back: the sentence for the user and, for the record, what it
// acted on.
type result struct {
	Message string
	Data    any
	Target  string
}

// refusal is a request the panel itself turns down, with a sentence from the catalog.
type refusal struct {
	key    string
	args   []any
	status int
}

func (e *refusal) Error() string { return e.key }

func refuse(key string, args ...any) error {
	return &refusal{key: key, args: args, status: http.StatusBadRequest}
}

// message is the sentence shown for err, in the reader's language.
func (s *Server) message(p Page, err error) string {
	var ref *refusal
	var cmd *mesh.CommandError
	switch {
	case errors.As(err, &ref):
		return p.T(ref.key, ref.args...)
	case errors.As(err, &cmd):
		return cmd.Message
	case errors.Is(err, mesh.ErrTimeout):
		return p.T("error.timeout")
	case errors.Is(err, mesh.ErrInvalid):
		return p.T("error.invalid")
	}
	s.log.Printf("unexpected error: %v", err)
	return p.T("error.internal")
}

func statusOf(err error) int {
	var ref *refusal
	var cmd *mesh.CommandError
	switch {
	case errors.As(err, &ref):
		return ref.status
	case errors.As(err, &cmd):
		return http.StatusUnprocessableEntity
	case errors.Is(err, mesh.ErrTimeout):
		return http.StatusGatewayTimeout
	case errors.Is(err, mesh.ErrInvalid):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func writeJSON(w http.ResponseWriter, status int, v reply) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// decode reads an action's JSON body into v: small, one object, no unknown fields.
func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return refuse("error.invalid")
	}
	if dec.More() {
		return refuse("error.invalid")
	}
	return nil
}

// action wraps a change to the mesh. It runs only for a signed-in browser, asked by one of the
// panel's own pages (same origin, JSON, the session's key), within the rate limit; and
// every attempt that gets that far is written to the audit log.
func (s *Server) action(name string, do func(w http.ResponseWriter, r *http.Request, p Page) (result, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := s.newPage(r, "")
		if !s.sameOrigin(r) || !isJSON(r) {
			s.refused(r, "change from elsewhere")
			writeJSON(w, http.StatusForbidden, reply{Message: p.T("error.forbidden")})
			return
		}
		id := s.sessionOf(r)
		if id == "" {
			w.Header().Set("X-DM-Signin", "1")
			writeJSON(w, http.StatusUnauthorized, reply{Message: p.T("error.signin")})
			return
		}
		if !s.sessions.CSRFValid(id, r.Header.Get(keyHeader)) {
			s.refused(r, "change without the session's key")
			// Sign in again: a browser signed in before keys existed has none to send.
			w.Header().Set("X-DM-Signin", "1")
			writeJSON(w, http.StatusUnauthorized, reply{Message: p.T("error.signin")})
			return
		}
		if !s.changes.Allow(s.now()) {
			writeJSON(w, http.StatusTooManyRequests, reply{Message: p.T("error.busy")})
			return
		}
		r = withSession(r, id)
		p = s.newPage(r, "")
		s.current.Store(p.Lang)

		res, err := do(w, r, p)
		entry := audit.Entry{Time: s.now(), Action: name, Target: res.Target, OK: err == nil}
		if err != nil {
			entry.Error = s.message(p, err)
			s.audit.Record(entry)
			writeJSON(w, statusOf(err), reply{Message: entry.Error})
			return
		}
		s.audit.Record(entry)
		writeJSON(w, http.StatusOK, reply{OK: true, Message: res.Message, Data: res.Data})
	})
}
