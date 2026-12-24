// Package updater keeps devmesh current on devices that nothing else updates: phones and Macs.
// The panel is always running there, so it asks the hub now and then and, when the hub offers
// a newer client that this device may install by itself (signed mode: the bundle is verified
// against the device's approvers before anything is installed), it starts "dm update".
package updater

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const (
	recordName = "update.json"
	offName    = "update-auto-off" // present: the user turned automatic updates off here
	// A version whose install was started is not started again for this long: an install that
	// fails must not be retried in a loop.
	retryAfter = 6 * time.Hour
)

// Backend is the part of mesh.Backend the updater uses.
type Backend interface {
	UpdateInfo(ctx context.Context) (mesh.Update, error)
	StartUpdate(ctx context.Context) error
}

// Record is the last update this device started by itself.
type Record struct {
	From string    `json:"from"`
	To   string    `json:"to"`
	At   time.Time `json:"at"`
}

// Updater asks and installs.
type Updater struct {
	Backend  Backend
	StateDir string
	Log      *log.Logger
	Now      func() time.Time
}

// Run checks after first, then every interval, until ctx ends.
func (u *Updater) Run(ctx context.Context, first, interval time.Duration) {
	timer := time.NewTimer(first)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		u.Check(ctx)
		timer.Reset(interval)
	}
}

// Check asks once and starts the install when there is one to do. It reports whether it did.
func (u *Updater) Check(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	info, err := u.Backend.UpdateInfo(ctx)
	if err != nil || !info.Newer || info.Mode != mesh.UpdateAuto || !Auto(u.StateDir) {
		return false
	}
	now := u.Now()
	if last, ok := Last(u.StateDir); ok && last.To == info.Available && now.Sub(last.At) < retryAfter {
		return false
	}
	// Written first: the install restarts the panel, and the next one reads what happened.
	if err := u.record(Record{From: info.Current, To: info.Available, At: now}); err != nil {
		u.Log.Printf("update to %s not started: %v", info.Available, err)
		return false
	}
	if err := u.Backend.StartUpdate(ctx); err != nil {
		u.Log.Printf("update to %s not started: %v", info.Available, err)
		return false
	}
	u.Log.Printf("updating devmesh %s -> %s", info.Current, info.Available)
	return true
}

func (u *Updater) record(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := filepath.Join(u.StateDir, recordName+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(u.StateDir, recordName))
}

// Last returns the last update this device started by itself.
func Last(stateDir string) (Record, bool) {
	data, err := os.ReadFile(filepath.Join(stateDir, recordName))
	if err != nil {
		return Record{}, false
	}
	var r Record
	if json.Unmarshal(data, &r) != nil || r.To == "" {
		return Record{}, false
	}
	return r, true
}

// Auto reports whether this device installs updates by itself (the user's choice; on unless
// turned off in the panel).
func Auto(stateDir string) bool {
	_, err := os.Stat(filepath.Join(stateDir, offName))
	return err != nil
}

// SetAuto records the user's choice.
func SetAuto(stateDir string, on bool) error {
	path := filepath.Join(stateDir, offName)
	if on {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	return os.WriteFile(path, nil, 0o600)
}
