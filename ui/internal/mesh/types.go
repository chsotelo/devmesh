// Package mesh holds the panel's view of a devmesh network: the data it shows and the
// Backend that reads and changes it. Nothing here knows about HTTP or about how "dm" is run.
package mesh

import (
	"context"
	"time"
)

// Device kinds, as the hub lists them.
const (
	KindMachine = "machine"
	KindPhone   = "phone"
	KindClient  = "client"
)

// How this device reaches a machine right now.
const (
	PathSelf    = "self"
	PathLAN     = "lan"
	PathMesh    = "mesh"
	PathTunnel  = "tunnel"
	PathOffline = "offline"
	PathNone    = "na"
)

// Self is the device the panel runs on.
type Self struct {
	Name     string
	Kind     string
	IP       string
	Platform string
	Version  string
	Trust    string // "signed" or "open"
	Approver bool
	Hub      string
	Lang     string
}

// Hub is what the hub answers right now.
type Hub struct {
	Reachable bool
	Version   string
}

// Device is one entry of the device list.
type Device struct {
	Name  string
	Kind  string
	IP    string
	Color int // xterm colour index, -1 when the device has none
	User  string
	LAN   string
	MAC   string
}

// Status is the reachability and power state of one device.
type Status struct {
	Host       string
	Path       string
	CanSuspend bool
	CanOff     bool
	CanWake    bool
	Why        string // key of the reason nothing can be done
	WhyText    string // the same reason, as a sentence
}

// Online reports whether the device answers.
func (s Status) Online() bool {
	return s.Path == PathSelf || s.Path == PathLAN || s.Path == PathMesh || s.Path == PathTunnel
}

// Door roles: a phone hosts its own door, a machine visits the doors of phones.
const (
	DoorHost    = "host"
	DoorVisitor = "visitor"
)

// Door states.
const (
	DoorOpen        = "open"
	DoorClosed      = "closed"
	DoorUnavailable = "unavailable"
)

// Doors is every door this device can see, and whether it can open its own.
type Doors struct {
	Role    string
	CanOpen bool
	Why     string
	Doors   []Door
}

// Door is the timed way into one phone or tablet.
type Door struct {
	Device   string
	State    string
	ClosesAt time.Time // zero when unknown
}

// Port is a listening TCP port on a machine.
type Port struct {
	Number  int
	Process string
}

// Forward is a machine's port made available on this device.
type Forward struct {
	LocalPort  int
	RemotePort int
	Host       string
}

// Firewall is what a Linux machine exposes on the mesh (read only).
type Firewall struct {
	Supported bool
	Open      []FirewallRule
	LANs      []TrustedLAN
}

// FirewallRule is one open rule, e.g. "tcp/22" labelled "ssh".
type FirewallRule struct {
	Rule  string
	Label string
}

// TrustedLAN is a network on which machines are reached directly.
type TrustedLAN struct {
	CIDR   string
	Router string
}

// Pending is a device that waits for an approver's signature.
type Pending struct {
	Name       string
	Kind       string
	EnrolledAt string
	Origin     string
	Need       string // "client", "host" or "client+host"
}

// NeedsClient and NeedsHost say which fingerprints the approver has to type.
func (p Pending) NeedsClient() bool { return p.Need == "client" || p.Need == "client+host" }
func (p Pending) NeedsHost() bool   { return p.Need == "host" || p.Need == "client+host" }

// Trust is the signed-keys state of this device.
type Trust struct {
	Mode       string
	ClientFP   string
	HostFP     string
	Approvers  []Approver
	IsApprover bool
	Waiting    int
}

// Approver is a device whose signature this device accepts.
type Approver struct {
	Name        string
	Fingerprint string
}

// Invite is the answer to "add a device".
type Invite struct {
	Join  string
	Notes []string
	QRSVG []byte // the join line as an SVG picture; empty when it could not be drawn
}

// Notification states.
const (
	NotifyOn          = "on"
	NotifyOff         = "off"
	NotifyUnavailable = "unavailable"
)

// Backend reads and changes the mesh. Every argument is validated by the caller with the
// Valid* functions of this package, and again by the implementation.
type Backend interface {
	Self(ctx context.Context) (Self, error)
	Hub(ctx context.Context) (Hub, error)
	Devices(ctx context.Context) ([]Device, error)
	Status(ctx context.Context, host string) (Status, error)
	Power(ctx context.Context, host, action string) error

	Doors(ctx context.Context) (Doors, error)
	OpenDoor(ctx context.Context, duration string) error
	CloseDoor(ctx context.Context) error

	Ports(ctx context.Context, host string) ([]Port, error)
	Forwards(ctx context.Context) ([]Forward, error)
	StartForward(ctx context.Context, host string, port int) (Forward, error)
	StopForward(ctx context.Context, localPort int) error
	Firewall(ctx context.Context) (Firewall, error)

	Pending(ctx context.Context) ([]Pending, error)
	Approve(ctx context.Context, name string, asSigner bool, codes []string) error
	Trust(ctx context.Context) (Trust, error)
	Invite(ctx context.Context, name, lan string, watchHub bool) (Invite, error)
	Remove(ctx context.Context, name string, codes []string) error

	Notify(ctx context.Context, action string) (string, error)
	Refresh(ctx context.Context) error
}
