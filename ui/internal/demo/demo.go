// Package demo is a mesh.Backend with made-up devices that lives in memory. "dm ui --demo"
// uses it to show the panel without a mesh, and the server's tests run against it.
package demo

import (
	"context"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// Code is the fingerprint tail the demo accepts wherever one is asked for.
const Code = "DEMOdemoDEMOdemo"

type machine struct {
	path    string
	suspend bool
	off     bool
	ports   []mesh.Port
}

// Backend is the in-memory mesh.
type Backend struct {
	mu       sync.Mutex
	self     mesh.Self
	devices  []mesh.Device
	machines map[string]*machine
	pending  []mesh.Pending
	doors    map[string]time.Time // phone -> closes at (zero: closed)
	guests   []string             // who this phone's open door lets in (nil: every machine)
	knocks   []mesh.Knock
	forwards []mesh.Forward
	notify   string
	now      func() time.Time
	delay    time.Duration
}

var _ mesh.Backend = (*Backend)(nil)

// New returns a demo mesh seen from a machine ("machine") or from a phone ("phone").
func New(kind string) *Backend {
	b := &Backend{
		devices: []mesh.Device{
			{Name: "notebook", Kind: mesh.KindMachine, IP: "10.73.0.2", Color: 33, User: "dev", LAN: "home", MAC: "02:00:00:00:00:02"},
			{Name: "workstation", Kind: mesh.KindMachine, IP: "10.73.0.3", Color: 135, User: "dev", LAN: "home", MAC: "02:00:00:00:00:03"},
			{Name: "server", Kind: mesh.KindMachine, IP: "10.73.0.4", Color: 36, User: "ops", LAN: "office", MAC: "02:00:00:00:00:04"},
			{Name: "mini", Kind: mesh.KindMachine, IP: "10.73.0.5", Color: 208, User: "dev", LAN: "home", MAC: "02:00:00:00:00:05"},
			{Name: "phone", Kind: mesh.KindPhone, IP: "10.73.0.6", Color: -1},
			{Name: "tablet", Kind: mesh.KindPhone, IP: "10.73.0.7", Color: -1},
		},
		machines: map[string]*machine{
			"notebook": {path: mesh.PathSelf, suspend: true, ports: []mesh.Port{{Number: 3000, Process: "node"}, {Number: 5432, Process: "postgres"}}},
			"workstation": {path: mesh.PathLAN, suspend: true, off: true, ports: []mesh.Port{
				{Number: 5173, Process: "vite"}, {Number: 8000, Process: "python3"}, {Number: 8080, Process: "java"}}},
			"server": {path: mesh.PathTunnel, ports: []mesh.Port{{Number: 9090, Process: "prometheus"}}},
			"mini":   {path: mesh.PathOffline},
		},
		pending: []mesh.Pending{{Name: "desk", Kind: mesh.KindMachine, EnrolledAt: "2026-01-15 10:42", Origin: "203.0.113.7", Need: "client+host"}},
		doors:   map[string]time.Time{},
		notify:  mesh.NotifyOff,
		now:     time.Now,
		delay:   350 * time.Millisecond,
	}
	b.self = mesh.Self{Name: "notebook", Kind: mesh.KindMachine, IP: "10.73.0.2", Platform: "linux", Version: "0.0.0",
		Trust: "signed", Approver: true, Hub: "hub.example.test", Lang: "en"}
	b.doors["phone"] = b.now().Add(25 * time.Minute)
	if kind == mesh.KindPhone {
		b.self = mesh.Self{Name: "phone", Kind: mesh.KindPhone, IP: "10.73.0.6", Platform: "termux", Version: "0.0.0",
			Trust: "signed", Hub: "hub.example.test", Lang: "en"}
		b.machines["notebook"].path = mesh.PathMesh
		b.doors["phone"] = time.Time{}
		b.knocks = []mesh.Knock{{From: "workstation", Duration: "20m", At: b.now(), Reason: "copy today's screenshots into the report"}}
	}
	return b
}

// Instant removes the pauses that make the demo feel like a real network (tests).
func (b *Backend) Instant() *Backend {
	b.delay = 0
	return b
}

func (b *Backend) wait(ctx context.Context, n int) {
	if b.delay == 0 {
		return
	}
	select {
	case <-time.After(time.Duration(n) * b.delay):
	case <-ctx.Done():
	}
}

func refuse(msg string) error { return &mesh.CommandError{Message: msg} }

func (b *Backend) device(name string) (mesh.Device, bool) {
	for _, d := range b.devices {
		if d.Name == name {
			return d, true
		}
	}
	return mesh.Device{}, false
}

func (b *Backend) Self(context.Context) (mesh.Self, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.self, nil
}

func (b *Backend) Hub(ctx context.Context) (mesh.Hub, error) {
	b.wait(ctx, 1)
	return mesh.Hub{Reachable: true, Version: "0.0.0"}, nil
}

func (b *Backend) Devices(context.Context) ([]mesh.Device, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mesh.Device(nil), b.devices...), nil
}

func (b *Backend) Status(ctx context.Context, host string) (mesh.Status, error) {
	if !mesh.ValidName(host) {
		return mesh.Status{}, mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	d, ok := b.device(host)
	if !ok {
		return mesh.Status{}, refuse("no device '" + host + "'")
	}
	if d.Kind != mesh.KindMachine {
		path := mesh.PathNone
		if host == b.self.Name {
			path = mesh.PathSelf
		}
		return mesh.Status{Host: host, Path: path, Why: "unsupported"}, nil
	}
	m := b.machines[host]
	s := mesh.Status{Host: host, Path: m.path, Why: "ok"}
	switch {
	case m.path == mesh.PathOffline:
		s.CanWake = true
	case m.path == mesh.PathSelf:
		s.CanSuspend = m.suspend
		s.Why = "self"
	case m.suspend || m.off:
		s.CanSuspend, s.CanOff = m.suspend, m.off
	default:
		s.Why, s.WhyText = "other-lan", "It could not be woken from here: it is on another network"
	}
	return s, nil
}

func (b *Backend) Power(ctx context.Context, host, action string) error {
	if !mesh.ValidName(host) || !mesh.ValidPowerAction(action) {
		return mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.machines[host]
	if !ok {
		return refuse(host + " is not a machine")
	}
	switch action {
	case mesh.PowerWake:
		if m.path != mesh.PathOffline {
			return refuse("Nothing to do")
		}
		m.path = mesh.PathLAN
		m.suspend, m.off = true, true
	case mesh.PowerSuspend, mesh.PowerOff:
		if m.path == mesh.PathOffline || (action == mesh.PowerSuspend && !m.suspend) || (action == mesh.PowerOff && !m.off) {
			return refuse("That machine does not allow it")
		}
		if m.path != mesh.PathSelf {
			m.path = mesh.PathOffline
		}
	}
	return nil
}

func (b *Backend) Doors(ctx context.Context) (mesh.Doors, error) {
	b.mu.Lock()
	host := b.self.Kind == mesh.KindPhone
	b.mu.Unlock()
	if !host {
		b.wait(ctx, 2)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	state := func(name string) mesh.Door {
		until := b.doors[name]
		if until.After(b.now()) {
			door := mesh.Door{Device: name, State: mesh.DoorOpen, ClosesAt: until}
			if name == b.self.Name {
				door.Guests = b.guests
				if door.Guests == nil {
					for _, d := range b.devices {
						if d.Kind == mesh.KindMachine {
							door.Guests = append(door.Guests, d.Name)
						}
					}
				}
			}
			return door
		}
		return mesh.Door{Device: name, State: mesh.DoorClosed}
	}
	if host {
		return mesh.Doors{Role: mesh.DoorHost, CanOpen: true, Doors: []mesh.Door{state(b.self.Name)}}, nil
	}
	out := mesh.Doors{Role: mesh.DoorVisitor}
	for _, d := range b.devices {
		if d.Kind == mesh.KindPhone {
			door := state(d.Name)
			door.ClosesAt = time.Time{} // a visitor only sees whether it gets in
			out.Doors = append(out.Doors, door)
		}
	}
	return out, nil
}

func (b *Backend) OpenDoor(ctx context.Context, duration string) error {
	if !mesh.ValidDuration(duration) {
		return mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.self.Kind != mesh.KindPhone {
		return refuse("dm door open runs on a phone or tablet")
	}
	d, _ := time.ParseDuration(duration)
	b.doors[b.self.Name] = b.now().Add(d)
	b.guests = nil
	return nil
}

func (b *Backend) Knocks(ctx context.Context, token string) ([]mesh.Knock, string, error) {
	if token != "" {
		// Like the hub: the answer is held while nothing changes.
		for i := 0; i < 20 && b.knockToken() == token && ctx.Err() == nil; i++ {
			b.wait(ctx, 3)
			if b.delay == 0 {
				break
			}
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mesh.Knock(nil), b.knocks...), strconv.Itoa(len(b.knocks) + 1), nil
}

func (b *Backend) knockToken() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strconv.Itoa(len(b.knocks) + 1)
}

func (b *Backend) AnswerKnock(ctx context.Context, from string, accept bool) error {
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	var kept []mesh.Knock
	var found *mesh.Knock
	for i, k := range b.knocks {
		if k.From == from {
			found = &b.knocks[i]
			continue
		}
		kept = append(kept, k)
	}
	if found == nil {
		return refuse("there is no knock from " + from + " (it may have expired)")
	}
	if accept {
		d, _ := time.ParseDuration(found.Duration)
		open := b.doors[b.self.Name].After(b.now())
		if until := b.now().Add(d); until.After(b.doors[b.self.Name]) {
			b.doors[b.self.Name] = until
		}
		// A door already open for every machine stays that way.
		if !open || b.guests != nil {
			b.guests = append(b.guests, from)
		}
	}
	b.knocks = kept
	return nil
}

func (b *Backend) SendKnock(ctx context.Context, device, _, _ string) error {
	b.wait(ctx, 1)
	if d, ok := b.device(device); !ok || d.Kind != mesh.KindPhone {
		return refuse("no phone or tablet called '" + device + "'")
	}
	return nil
}

func (b *Backend) CloseDoor(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.doors[b.self.Name] = time.Time{}
	b.guests = nil
	return nil
}

func (b *Backend) Ports(ctx context.Context, host string) ([]mesh.Port, error) {
	if !mesh.ValidName(host) {
		return nil, mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.machines[host]
	if !ok {
		return nil, refuse(host + " is not a machine")
	}
	if m.path == mesh.PathOffline {
		return nil, refuse(host + " is unreachable")
	}
	return append([]mesh.Port(nil), m.ports...), nil
}

func (b *Backend) Forwards(context.Context) ([]mesh.Forward, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mesh.Forward(nil), b.forwards...), nil
}

func (b *Backend) StartForward(ctx context.Context, host string, port int) (mesh.Forward, error) {
	if !mesh.ValidName(host) || !mesh.ValidPort(port) {
		return mesh.Forward{}, mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.machines[host]
	if !ok || m.path == mesh.PathOffline {
		return mesh.Forward{}, refuse("could not forward " + host)
	}
	local := port
	for _, f := range b.forwards {
		if f.LocalPort == local {
			local = port + 10000
		}
	}
	if !mesh.ValidPort(local) {
		return mesh.Forward{}, refuse("could not forward " + host)
	}
	fw := mesh.Forward{LocalPort: local, RemotePort: port, Host: host}
	b.forwards = append(b.forwards, fw)
	sort.Slice(b.forwards, func(i, j int) bool { return b.forwards[i].LocalPort < b.forwards[j].LocalPort })
	return fw, nil
}

func (b *Backend) StopForward(_ context.Context, localPort int) error {
	if !mesh.ValidPort(localPort) {
		return mesh.ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, f := range b.forwards {
		if f.LocalPort == localPort {
			b.forwards = append(b.forwards[:i], b.forwards[i+1:]...)
			return nil
		}
	}
	return refuse("no forward on that port")
}

func (b *Backend) Firewall(context.Context) (mesh.Firewall, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.self.Platform != "linux" {
		return mesh.Firewall{}, nil
	}
	return mesh.Firewall{
		Supported: true,
		Active:    true,
		Open: []mesh.FirewallRule{{Rule: "tcp/22", Label: "ssh"}, {Rule: "udp/60000-61000", Label: "mosh"},
			{Rule: "icmp", Label: "ping"}, {Rule: "tcp/8000", Label: "extra"}},
		LANs: []mesh.TrustedLAN{{CIDR: "192.168.1.0/24", Router: "02:00:00:00:00:01"}},
	}, nil
}

func (b *Backend) Pending(ctx context.Context) ([]mesh.Pending, error) {
	b.wait(ctx, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mesh.Pending(nil), b.pending...), nil
}

func (b *Backend) Approve(ctx context.Context, name string, _ bool, codes []string) error {
	if !mesh.ValidName(name) || len(codes) == 0 {
		return mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.self.Approver {
		return refuse("this device is not an approver")
	}
	for i, p := range b.pending {
		if p.Name != name {
			continue
		}
		for _, c := range codes {
			if c != Code {
				return refuse("fingerprint does not match: nothing signed")
			}
		}
		b.pending = append(b.pending[:i], b.pending[i+1:]...)
		b.devices = append(b.devices, mesh.Device{Name: p.Name, Kind: p.Kind, IP: "10.73.0.9", Color: 71, User: "dev"})
		if p.Kind == mesh.KindMachine {
			b.machines[p.Name] = &machine{path: mesh.PathMesh}
		}
		return nil
	}
	return refuse("nothing to approve for " + name)
}

func (b *Backend) Trust(ctx context.Context) (mesh.Trust, error) {
	b.wait(ctx, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	t := mesh.Trust{
		Mode:       "signed",
		ClientFP:   "SHA256:demoClientKeyFingerprint0123456789abcdefghij",
		Approvers:  []mesh.Approver{{Name: "notebook", Fingerprint: "SHA256:demoClientKeyFingerprint0123456789abcdefghij"}},
		IsApprover: b.self.Approver,
		Waiting:    len(b.pending),
	}
	if b.self.Kind == mesh.KindMachine {
		t.HostFP = "SHA256:demoHostKeyFingerprint0123456789abcdefghijkl"
	} else {
		t.ClientFP = "SHA256:demoPhoneKeyFingerprint0123456789abcdefghijk"
	}
	return t, nil
}

func (b *Backend) Invite(ctx context.Context, name, lan string, _ bool) (mesh.Invite, error) {
	if !mesh.ValidNewName(name) || (lan != "" && !mesh.ValidLAN(lan)) {
		return mesh.Invite{}, mesh.ErrInvalid
	}
	b.wait(ctx, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, taken := b.device(name); taken {
		return mesh.Invite{}, refuse("name already in use: " + name)
	}
	return mesh.Invite{
		Join:  "curl -fsS https://hub.example.test/j/demo-" + name + " | bash",
		Notes: []string{"Invite for " + name + ", valid for 15 minutes, single use."},
	}, nil
}

func (b *Backend) Remove(ctx context.Context, name string, _ []string) error {
	if !mesh.ValidName(name) {
		return mesh.ErrInvalid
	}
	b.wait(ctx, 2)
	b.mu.Lock()
	defer b.mu.Unlock()
	if name == b.self.Name {
		return refuse("this is the device you are on: remove it from a terminal (dm rm)")
	}
	for i, d := range b.devices {
		if d.Name == name {
			b.devices = append(b.devices[:i], b.devices[i+1:]...)
			delete(b.machines, name)
			delete(b.doors, name)
			return nil
		}
	}
	return refuse("no device '" + name + "'")
}

func (b *Backend) Notify(_ context.Context, action string) (string, error) {
	if !mesh.ValidNotifyAction(action) {
		return "", mesh.ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if action != "status" {
		b.notify = action
	}
	return b.notify, nil
}

func (b *Backend) Refresh(ctx context.Context) error {
	b.wait(ctx, 1)
	return nil
}

func (b *Backend) UpdateInfo(ctx context.Context) (mesh.Update, error) {
	b.wait(ctx, 1)
	return mesh.Update{Current: "0.16.0", Available: "0.16.0", Mode: mesh.UpdateAuto}, nil
}

func (b *Backend) StartUpdate(context.Context) error { return refuse("the demo has nothing to update") }

func (b *Backend) SendFiles(ctx context.Context, host string, paths []string) (string, error) {
	b.wait(ctx, 3)
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.machines[host]
	if m == nil {
		return "", refuse("no device '" + host + "'")
	}
	if m.path == mesh.PathOffline {
		return "", refuse(host + " is unreachable")
	}
	return "/home/dev/devmesh-inbox", nil
}
