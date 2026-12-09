package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// SessionTTL is the longest a browser stays signed in. The panel is always running and
	// signing in again means going to a terminal, so this is long; "Lock this browser" and
	// "Sign out everywhere" end it at any time.
	SessionTTL = 365 * 24 * time.Hour
	// SessionIdle is how long a browser may stay away before it has to sign in again.
	SessionIdle = 90 * 24 * time.Hour
	maxSessions = 32
	saveEvery   = time.Minute
)

// Session is one signed-in browser.
type Session struct {
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"last_seen"`
	Agent    string    `json:"agent"` // what the browser called itself, for the sessions list
}

// Sessions is the set of signed-in browsers. Only the SHA-256 of each id is kept, in memory
// and on disk: reading the file does not let anyone in.
type Sessions struct {
	secret Secret
	path   string

	mu    sync.Mutex
	byKey map[string]*Session
	saved time.Time
}

// OpenSessions loads the sessions stored in dir.
func OpenSessions(dir string, secret Secret, now time.Time) (*Sessions, error) {
	s := &Sessions{secret: secret, path: filepath.Join(dir, "sessions.json"), byKey: map[string]*Session{}}
	data, err := os.ReadFile(s.path)
	if err == nil {
		// A damaged file only means everyone signs in again.
		_ = json.Unmarshal(data, &s.byKey)
		if s.byKey == nil {
			s.byKey = map[string]*Session{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	return s, s.save(now)
}

func key(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func (s *Sessions) expire(now time.Time) {
	for k, sess := range s.byKey {
		if sess == nil || now.Sub(sess.Created) > SessionTTL || now.Sub(sess.LastSeen) > SessionIdle {
			delete(s.byKey, k)
		}
	}
}

func (s *Sessions) save(now time.Time) error {
	data, err := json.Marshal(s.byKey)
	if err != nil {
		return err
	}
	s.saved = now
	return WriteFile(s.path, data)
}

// Create signs a browser in and returns the id for its cookie.
func (s *Sessions) Create(agent string, now time.Time) (string, error) {
	id, err := randomID(32)
	if err != nil {
		return "", err
	}
	if len(agent) > 120 {
		agent = agent[:120]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	for len(s.byKey) >= maxSessions {
		oldest := ""
		for k, sess := range s.byKey {
			if oldest == "" || sess.LastSeen.Before(s.byKey[oldest].LastSeen) {
				oldest = k
			}
		}
		delete(s.byKey, oldest)
	}
	s.byKey[key(id)] = &Session{Created: now, LastSeen: now, Agent: agent}
	return id, s.save(now)
}

// Valid reports whether id belongs to a signed-in browser, and notes that it was seen.
func (s *Sessions) Valid(id string, now time.Time) bool {
	if id == "" || len(id) > 100 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.byKey[key(id)]
	if sess == nil {
		return false
	}
	if now.Sub(sess.Created) > SessionTTL || now.Sub(sess.LastSeen) > SessionIdle {
		delete(s.byKey, key(id))
		_ = s.save(now)
		return false
	}
	sess.LastSeen = now
	if now.Sub(s.saved) > saveEvery {
		_ = s.save(now)
	}
	return true
}

// Delete signs one browser out.
func (s *Sessions) Delete(id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byKey, key(id))
	return s.save(now)
}

// DeleteAll signs every browser out.
func (s *Sessions) DeleteAll(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byKey = map[string]*Session{}
	return s.save(now)
}

// List returns the signed-in browsers, with current marking the one that owns id.
func (s *Sessions) List(id string) (all []Session, current int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current = -1
	mine := key(id)
	for k, sess := range s.byKey {
		if k == mine {
			current = len(all)
		}
		all = append(all, *sess)
	}
	return all, current
}

// Flush writes the last-seen times to disk (on shutdown).
func (s *Sessions) Flush(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(now)
}

// CSRFToken is the token a page of the session id must send back with every change.
func (s *Sessions) CSRFToken(id string) string {
	return b64.EncodeToString(s.secret.mac("csrf", id))
}

// CSRFValid reports whether token is the one of session id.
func (s *Sessions) CSRFValid(id, token string) bool {
	got, err := b64.DecodeString(token)
	return err == nil && id != "" && equal(got, s.secret.mac("csrf", id))
}
