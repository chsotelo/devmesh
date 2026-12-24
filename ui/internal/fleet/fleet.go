// Package fleet keeps a recent picture of every device, so pages never wait for the network.
// Asking a machine whether it is on can take many seconds when it is not; a page gets what is
// known right now, and whatever is old is asked again in the background.
package fleet

import (
	"context"
	"sync"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const (
	devicesTTL = 20 * time.Second
	statusTTL  = 8 * time.Second
	slowTTL    = 30 * time.Second // identity and hub: they rarely change
	askTimeout = 60 * time.Second
	workers    = 4
)

// Member is a device with what is known about it.
type Member struct {
	mesh.Device
	Status  mesh.Status
	Known   bool // Status holds an answer (possibly an old one)
	Failed  bool // the last question about it failed
	IsSelf  bool
	Checked time.Time
}

// View is the picture a page is drawn from.
type View struct {
	Self     mesh.Self
	Hub      mesh.Hub
	HubKnown bool
	Members  []Member
	Err      error // the device list could not be read
}

// Machines and Phones split the members by kind.
func (v View) Machines() []Member { return v.pick(true) }
func (v View) Phones() []Member   { return v.pick(false) }

func (v View) pick(machines bool) []Member {
	var out []Member
	for _, m := range v.Members {
		if (m.Kind == mesh.KindMachine) == machines {
			out = append(out, m)
		}
	}
	return out
}

// Member returns the device called name.
func (v View) Member(name string) (Member, bool) {
	for _, m := range v.Members {
		if m.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

type entry struct {
	status  mesh.Status
	at      time.Time
	known   bool
	failed  bool
	loading bool
}

// Service is the cache. It is safe for concurrent use.
type Service struct {
	b   mesh.Backend
	now func() time.Time
	sem chan struct{}

	first sync.Mutex // held while something is read for the very first time

	mu       sync.Mutex
	self     mesh.Self
	selfAt   time.Time
	selfBusy bool
	hub      mesh.Hub
	hubAt    time.Time
	hubKnown bool
	hubBusy  bool
	devices  []mesh.Device
	devAt    time.Time
	devErr   error
	devBusy  bool
	status   map[string]*entry
	wg       sync.WaitGroup
}

// New returns a cache over b.
func New(b mesh.Backend) *Service {
	return &Service{b: b, now: time.Now, sem: make(chan struct{}, workers), status: map[string]*entry{}}
}

// Wait blocks until the questions asked in the background have been answered (tests).
func (s *Service) Wait() { s.wg.Wait() }

func (s *Service) background(f func(ctx context.Context)) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.sem <- struct{}{}
		defer func() { <-s.sem }()
		ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
		defer cancel()
		f(ctx)
	}()
}

// Self returns the identity of this device. Only the first question waits: after that the
// last answer is returned at once, and asked again in the background when it is old.
func (s *Service) Self(ctx context.Context) (mesh.Self, error) {
	s.mu.Lock()
	if !s.selfAt.IsZero() {
		if s.now().Sub(s.selfAt) >= slowTTL && !s.selfBusy {
			s.selfBusy = true
			s.background(s.loadSelf)
		}
		defer s.mu.Unlock()
		return s.self, nil
	}
	s.mu.Unlock()
	// The first question is asked once, whoever arrives while it is on its way waits for it.
	s.first.Lock()
	defer s.first.Unlock()
	s.mu.Lock()
	if !s.selfAt.IsZero() {
		defer s.mu.Unlock()
		return s.self, nil
	}
	s.mu.Unlock()
	self, err := s.b.Self(ctx)
	if err != nil {
		return mesh.Self{}, err
	}
	s.mu.Lock()
	s.self, s.selfAt = self, s.now()
	s.mu.Unlock()
	return self, nil
}

func (s *Service) loadSelf(ctx context.Context) {
	self, err := s.b.Self(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selfBusy = false
	if err == nil {
		s.self = self
	}
	// A failure keeps the old answer and waits a full turn before asking again.
	s.selfAt = s.now()
}

// View returns what is known now and starts asking for whatever is old.
func (s *Service) View(ctx context.Context) View {
	self, selfErr := s.Self(ctx)

	s.mu.Lock()
	first := s.devAt.IsZero() && s.devErr == nil
	s.mu.Unlock()
	if first {
		// The list is a local file: the first page waits for it instead of showing nothing
		// (once: a second page that arrives meanwhile waits for the same read).
		s.first.Lock()
		s.mu.Lock()
		first = s.devAt.IsZero() && s.devErr == nil
		s.mu.Unlock()
		if first {
			s.loadDevices(ctx)
		}
		s.first.Unlock()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if !first && now.Sub(s.devAt) > devicesTTL && !s.devBusy {
		s.devBusy = true
		s.background(func(ctx context.Context) { s.loadDevices(ctx) })
	}
	if now.Sub(s.hubAt) > slowTTL && !s.hubBusy {
		s.hubBusy = true
		s.background(s.loadHub)
	}
	v := View{Self: self, Hub: s.hub, HubKnown: s.hubKnown, Err: s.devErr}
	if selfErr != nil && v.Err == nil {
		v.Err = selfErr
	}
	for _, d := range s.devices {
		e := s.status[d.Name]
		if e == nil {
			e = &entry{}
			s.status[d.Name] = e
		}
		if !e.loading && (!e.known && !e.failed || now.Sub(e.at) > statusTTL) {
			e.loading = true
			name := d.Name
			s.background(func(ctx context.Context) { s.loadStatus(ctx, name) })
		}
		v.Members = append(v.Members, Member{
			Device: d, Status: e.status, Known: e.known, Failed: e.failed,
			IsSelf: d.Name == self.Name, Checked: e.at,
		})
	}
	return v
}

func (s *Service) loadDevices(ctx context.Context) {
	devices, err := s.b.Devices(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devBusy = false
	s.devAt = s.now()
	s.devErr = err
	if err != nil {
		return
	}
	s.devices = devices
	keep := make(map[string]bool, len(devices))
	for _, d := range devices {
		keep[d.Name] = true
	}
	for name := range s.status {
		if !keep[name] {
			delete(s.status, name)
		}
	}
}

func (s *Service) loadHub(ctx context.Context) {
	hub, err := s.b.Hub(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hubBusy = false
	s.hubAt = s.now()
	s.hubKnown = err == nil
	if err == nil {
		s.hub = hub
	}
}

func (s *Service) loadStatus(ctx context.Context, name string) {
	st, err := s.b.Status(ctx, name)
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.status[name]
	if e == nil {
		return
	}
	e.loading = false
	e.at = s.now()
	e.failed = err != nil
	if err == nil {
		e.status, e.known = st, true
	}
}

// Forget drops what is known about one device, so the next View asks again (after an action).
func (s *Service) Forget(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.status[name]; e != nil {
		e.at = time.Time{}
	}
}

// ForgetAll drops the device list and every status (after the list changed).
func (s *Service) ForgetAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devAt = time.Unix(1, 0) // old, but not "never read": the next View refreshes in the background
	s.hubAt = time.Time{}
	if !s.selfAt.IsZero() {
		s.selfAt = time.Unix(1, 0)
	}
	for _, e := range s.status {
		e.at = time.Time{}
	}
}

// Reload reads the device list now (after it was changed from this panel).
func (s *Service) Reload(ctx context.Context) {
	s.loadDevices(ctx)
	s.ForgetAll()
}
