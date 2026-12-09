package auth

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// LinkTTL is how long a sign-in link can be used.
const LinkTTL = 5 * time.Minute

// NewLinkToken mints a sign-in token: "<expiry>.<nonce>.<mac>". Any process that can read the
// secret can make one; that is exactly the set of people who may open the panel.
func (s Secret) NewLinkToken(now time.Time) (string, error) {
	nonce, err := randomID(16)
	if err != nil {
		return "", err
	}
	exp := strconv.FormatInt(now.Add(LinkTTL).Unix(), 10)
	return exp + "." + nonce + "." + b64.EncodeToString(s.mac("link", exp, nonce)), nil
}

// Links remembers which tokens were used, so each one works once.
type Links struct {
	secret Secret
	mu     sync.Mutex
	used   map[string]time.Time // nonce -> expiry
}

// NewLinks returns the redeemer for tokens made with secret.
func NewLinks(secret Secret) *Links {
	return &Links{secret: secret, used: map[string]time.Time{}}
}

// Redeem reports whether token is genuine, fresh and unused, and marks it used.
func (l *Links) Redeem(token string, now time.Time) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 200 {
		return false
	}
	exp, nonce := parts[0], parts[1]
	sum, err := b64.DecodeString(parts[2])
	if err != nil || !equal(sum, l.secret.mac("link", exp, nonce)) {
		return false
	}
	secs, err := strconv.ParseInt(exp, 10, 64)
	if err != nil {
		return false
	}
	expiry := time.Unix(secs, 0)
	if !now.Before(expiry) {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for n, e := range l.used {
		if !now.Before(e) {
			delete(l.used, n)
		}
	}
	if _, seen := l.used[nonce]; seen {
		return false
	}
	l.used[nonce] = expiry
	return true
}
