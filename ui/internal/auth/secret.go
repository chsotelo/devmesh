// Package auth decides who may use the panel. There are no passwords: whoever can run "dm ui"
// on this device gets a one-time link, and the browser that opens it gets a session.
//
//   - secret:   32 random bytes in the state directory (mode 0600). Links and CSRF tokens are
//     HMACs made with it, so only this user account can mint them.
//   - link:     valid for a few minutes and for a single use.
//   - session:  a random id in an HttpOnly cookie; only its hash is stored.
//   - CSRF:     a token derived from the session id, required on every change.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const secretSize = 32

var b64 = base64.RawURLEncoding

// Secret is the key every token of this installation is made with.
type Secret []byte

// LoadSecret reads the secret from dir, creating it on first use. The directory is made private
// to the user; a secret file that others could read is refused rather than used, because it
// may already have been copied.
func LoadSecret(dir string) (Secret, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// The directory may have existed with a wider mode (the umask's): close it.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "secret")
	if data, err := os.ReadFile(path); err == nil {
		if err := private(path, 0o077); err != nil {
			return nil, err
		}
		if len(data) != secretSize {
			return nil, fmt.Errorf("%s is damaged: delete it to start over (every browser signs in again)", path)
		}
		return Secret(data), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	if err := WriteFile(path, secret); err != nil {
		return nil, err
	}
	return Secret(secret), nil
}

// private fails when others can reach path (any of the mask bits is set).
func private(path string, mask os.FileMode) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&mask != 0 {
		return fmt.Errorf("%s is open to other users (mode %04o): refusing to use it", path, info.Mode().Perm())
	}
	return nil
}

// WriteFile replaces path with data, readable by the user only, without ever leaving a
// half-written file behind.
func WriteFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// mac is the HMAC of the purpose and its parts. The purpose keeps one kind of token from being
// accepted as another.
func (s Secret) mac(purpose string, parts ...string) []byte {
	h := hmac.New(sha256.New, s)
	h.Write([]byte(purpose))
	for _, p := range parts {
		h.Write([]byte{0})
		h.Write([]byte(p))
	}
	return h.Sum(nil)
}

func equal(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// randomID returns n random bytes as text.
func randomID(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return b64.EncodeToString(buf), nil
}
