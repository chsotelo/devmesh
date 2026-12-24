package dmcli

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// Timeouts, by how far a command has to reach.
const (
	local    = 10 * time.Second // files on this device
	hub      = 20 * time.Second // one question to the hub
	probe    = 45 * time.Second // reaching a machine, with every fallback
	changes  = 60 * time.Second // an action on a machine or on the hub
	held     = 75 * time.Second // a question the hub holds until its answer changes
	transfer = 20 * time.Minute // copying files to a machine
)

var (
	ipRE     = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){3}$`)
	macRE    = regexp.MustCompile(`^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)
	userRE   = regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`)
	versRE   = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+|dev)$`)
	fpRE     = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{20,64}$`)
	ruleRE   = regexp.MustCompile(`^(icmp|(tcp|udp)/[0-9]{1,5}(-[0-9]{1,5})?)$`)
	cidrRE   = regexp.MustCompile(`^[0-9.]{7,15}/[0-9]{1,2}$`)
	whyRE    = regexp.MustCompile(`^[a-z-]{1,24}$`)
	hostRE   = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)
	folderRE = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]{1,200}$`)
	needRE   = regexp.MustCompile(`^(client|host|client\+host)$`)
	svgStart = []byte("<")
)

// Backend implements mesh.Backend on top of a Runner.
type Backend struct {
	r *Runner
	// UpdateLog is where an update writes what it does. Without it, updates cannot be started.
	UpdateLog string
}

// New returns the backend that drives the dm client at path.
func New(path string, lang func() string) *Backend {
	return &Backend{r: NewRunner(path, lang)}
}

var _ mesh.Backend = (*Backend)(nil)

// rowsOf returns the rows that start with tag and have at least n fields after it.
func rowsOf(rows [][]string, tag string, n int) [][]string {
	var out [][]string
	for _, row := range rows {
		if len(row) >= n+1 && row[0] == tag {
			out = append(out, row[1:])
		}
	}
	return out
}

func first(rows [][]string, tag string, n int) ([]string, bool) {
	if m := rowsOf(rows, tag, n); len(m) > 0 {
		return m[0], true
	}
	return nil, false
}

var errAnswer = &mesh.CommandError{Message: "devmesh gave an answer the panel does not understand (is dm up to date?)"}

func (b *Backend) Self(ctx context.Context) (mesh.Self, error) {
	rows, err := b.r.run(ctx, call{timeout: local, args: []string{"self"}})
	if err != nil {
		return mesh.Self{}, err
	}
	f, ok := first(rows, "self", 9)
	if !ok || !mesh.ValidName(f[0]) {
		return mesh.Self{}, errAnswer
	}
	s := mesh.Self{Name: f[0], Kind: kind(f[1]), Platform: word(f[3]), Approver: f[6] == "1", Lang: word(f[8])}
	if ipRE.MatchString(f[2]) {
		s.IP = f[2]
	}
	if versRE.MatchString(f[4]) {
		s.Version = f[4]
	}
	s.Trust = "open"
	if f[5] == "signed" {
		s.Trust = "signed"
	}
	if hostRE.MatchString(f[7]) {
		s.Hub = f[7]
	}
	return s, nil
}

func (b *Backend) Hub(ctx context.Context) (mesh.Hub, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"hub"}})
	if err != nil {
		return mesh.Hub{}, err
	}
	f, ok := first(rows, "hub", 2)
	if !ok {
		return mesh.Hub{}, errAnswer
	}
	h := mesh.Hub{Reachable: f[0] == "1"}
	if versRE.MatchString(f[1]) {
		h.Version = f[1]
	}
	return h, nil
}

func (b *Backend) Devices(ctx context.Context) ([]mesh.Device, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"devices"}})
	if err != nil {
		return nil, err
	}
	var out []mesh.Device
	for _, f := range rowsOf(rows, "device", 7) {
		if !mesh.ValidName(f[0]) {
			continue
		}
		d := mesh.Device{Name: f[0], Kind: kind(f[1]), Color: -1}
		if ipRE.MatchString(f[2]) {
			d.IP = f[2]
		}
		if n, err := strconv.Atoi(f[3]); err == nil && n >= 0 && n <= 255 {
			d.Color = n
		}
		if userRE.MatchString(f[4]) {
			d.User = f[4]
		}
		if mesh.ValidLAN(f[5]) {
			d.LAN = f[5]
		}
		if macRE.MatchString(f[6]) {
			d.MAC = f[6]
		}
		out = append(out, d)
	}
	return out, nil
}

func (b *Backend) Status(ctx context.Context, host string) (mesh.Status, error) {
	if !mesh.ValidName(host) {
		return mesh.Status{}, mesh.ErrInvalid
	}
	rows, err := b.r.run(ctx, call{timeout: probe, args: []string{"status", host}})
	if err != nil {
		return mesh.Status{}, err
	}
	f, ok := first(rows, "status", 7)
	if !ok || f[0] != host {
		return mesh.Status{}, errAnswer
	}
	s := mesh.Status{Host: host, Path: mesh.PathOffline, CanSuspend: f[2] == "1", CanOff: f[3] == "1", CanWake: f[4] == "1"}
	switch f[1] {
	case mesh.PathSelf, mesh.PathLAN, mesh.PathMesh, mesh.PathTunnel, mesh.PathNone:
		s.Path = f[1]
	}
	if whyRE.MatchString(f[5]) {
		s.Why = f[5]
	}
	s.WhyText = f[6]
	return s, nil
}

func (b *Backend) Power(ctx context.Context, host, action string) error {
	if !mesh.ValidName(host) || !mesh.ValidPowerAction(action) {
		return mesh.ErrInvalid
	}
	_, err := b.r.run(ctx, call{timeout: changes, change: true, args: []string{"power", host, action}})
	return err
}

func (b *Backend) Doors(ctx context.Context) (mesh.Doors, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"doors"}})
	if err != nil {
		return mesh.Doors{}, err
	}
	head, ok := first(rows, "doors", 3)
	if !ok {
		return mesh.Doors{}, errAnswer
	}
	d := mesh.Doors{Role: mesh.DoorVisitor, CanOpen: head[1] == "1"}
	if head[0] == mesh.DoorHost {
		d.Role = mesh.DoorHost
	}
	if whyRE.MatchString(head[2]) {
		d.Why = head[2]
	}
	for _, f := range rowsOf(rows, "door", 3) {
		if !mesh.ValidName(f[0]) {
			continue
		}
		door := mesh.Door{Device: f[0], State: mesh.DoorClosed}
		switch f[1] {
		case mesh.DoorOpen, mesh.DoorUnavailable:
			door.State = f[1]
		}
		if n, err := strconv.ParseInt(f[2], 10, 64); err == nil && n > 0 {
			door.ClosesAt = time.Unix(n, 0)
		}
		if len(f) > 3 {
			for _, g := range strings.Split(f[3], ",") {
				if mesh.ValidName(g) {
					door.Guests = append(door.Guests, g)
				}
			}
		}
		d.Doors = append(d.Doors, door)
	}
	return d, nil
}

func (b *Backend) OpenDoor(ctx context.Context, duration string) error {
	if !mesh.ValidDuration(duration) {
		return mesh.ErrInvalid
	}
	_, err := b.r.run(ctx, call{timeout: changes, change: true, args: []string{"door-open", duration}})
	return err
}

func (b *Backend) CloseDoor(ctx context.Context) error {
	_, err := b.r.run(ctx, call{timeout: hub, change: true, args: []string{"door-close"}})
	return err
}

func (b *Backend) Knocks(ctx context.Context, token string) ([]mesh.Knock, string, error) {
	c := call{timeout: hub, args: []string{"knocks"}}
	if token != "" {
		if !mesh.ValidToken(token) {
			return nil, "", mesh.ErrInvalid
		}
		c = call{timeout: held, args: []string{"knocks", "wait", token}}
	}
	rows, err := b.r.run(ctx, c)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if f, ok := first(rows, "token", 1); ok && mesh.ValidToken(f[0]) {
		next = f[0]
	}
	var out []mesh.Knock
	for _, f := range rowsOf(rows, "knock", 4) {
		at, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil || !mesh.ValidName(f[0]) || !mesh.ValidDuration(f[1]) || !mesh.ValidReason(f[3]) {
			continue
		}
		out = append(out, mesh.Knock{From: f[0], Duration: f[1], At: time.Unix(at, 0), Reason: f[3]})
	}
	return out, next, nil
}

func (b *Backend) AnswerKnock(ctx context.Context, from string, accept bool) error {
	if !mesh.ValidName(from) {
		return mesh.ErrInvalid
	}
	answer := "no"
	if accept {
		answer = "yes"
	}
	_, err := b.r.run(ctx, call{timeout: changes, change: true, args: []string{"knock-answer", from, answer}})
	return err
}

func (b *Backend) SendKnock(ctx context.Context, device, duration, reason string) error {
	if !mesh.ValidName(device) || !mesh.ValidDuration(duration) || !mesh.ValidReason(reason) {
		return mesh.ErrInvalid
	}
	args := []string{"knock", device, duration}
	if reason != "" {
		// One argument, never a shell: dm joins and cleans it again.
		args = append(args, reason)
	}
	_, err := b.r.run(ctx, call{timeout: hub, change: true, args: args})
	return err
}

func (b *Backend) Ports(ctx context.Context, host string) ([]mesh.Port, error) {
	if !mesh.ValidName(host) {
		return nil, mesh.ErrInvalid
	}
	rows, err := b.r.run(ctx, call{timeout: probe, args: []string{"ports", host}})
	if err != nil {
		return nil, err
	}
	var out []mesh.Port
	for _, f := range rowsOf(rows, "port", 2) {
		if n, err := strconv.Atoi(f[0]); err == nil && mesh.ValidPort(n) {
			out = append(out, mesh.Port{Number: n, Process: f[1]})
		}
	}
	return out, nil
}

func forwardOf(f []string) (mesh.Forward, bool) {
	l, err1 := strconv.Atoi(f[0])
	r, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil || !mesh.ValidPort(l) || !mesh.ValidPort(r) || !mesh.ValidName(f[2]) {
		return mesh.Forward{}, false
	}
	return mesh.Forward{LocalPort: l, RemotePort: r, Host: f[2]}, true
}

func (b *Backend) Forwards(ctx context.Context) ([]mesh.Forward, error) {
	rows, err := b.r.run(ctx, call{timeout: local, args: []string{"forwards"}})
	if err != nil {
		return nil, err
	}
	var out []mesh.Forward
	for _, f := range rowsOf(rows, "forward", 3) {
		if fw, ok := forwardOf(f); ok {
			out = append(out, fw)
		}
	}
	return out, nil
}

func (b *Backend) StartForward(ctx context.Context, host string, port int) (mesh.Forward, error) {
	if !mesh.ValidName(host) || !mesh.ValidPort(port) {
		return mesh.Forward{}, mesh.ErrInvalid
	}
	rows, err := b.r.run(ctx, call{timeout: probe, change: true, args: []string{"forward", host, strconv.Itoa(port)}})
	if err != nil {
		return mesh.Forward{}, err
	}
	if f, ok := first(rows, "forward", 3); ok {
		if fw, ok := forwardOf(f); ok {
			return fw, nil
		}
	}
	return mesh.Forward{}, errAnswer
}

func (b *Backend) StopForward(ctx context.Context, localPort int) error {
	if !mesh.ValidPort(localPort) {
		return mesh.ErrInvalid
	}
	_, err := b.r.run(ctx, call{timeout: local, change: true, args: []string{"forward-stop", strconv.Itoa(localPort)}})
	return err
}

func (b *Backend) Firewall(ctx context.Context) (mesh.Firewall, error) {
	rows, err := b.r.run(ctx, call{timeout: local, args: []string{"mesh"}})
	if err != nil {
		return mesh.Firewall{}, err
	}
	head, ok := first(rows, "mesh", 1)
	if !ok {
		return mesh.Firewall{}, errAnswer
	}
	fw := mesh.Firewall{Supported: head[0] == "1", Active: len(head) > 1 && head[1] == "on"}
	for _, f := range rowsOf(rows, "open", 2) {
		if ruleRE.MatchString(f[0]) {
			fw.Open = append(fw.Open, mesh.FirewallRule{Rule: f[0], Label: word(f[1])})
		}
	}
	for _, f := range rowsOf(rows, "lan", 2) {
		if cidrRE.MatchString(f[0]) && macRE.MatchString(f[1]) {
			fw.LANs = append(fw.LANs, mesh.TrustedLAN{CIDR: f[0], Router: f[1]})
		}
	}
	return fw, nil
}

func (b *Backend) Pending(ctx context.Context) ([]mesh.Pending, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"pending"}})
	if err != nil {
		return nil, err
	}
	var out []mesh.Pending
	for _, f := range rowsOf(rows, "pending", 5) {
		if !mesh.ValidName(f[0]) || !needRE.MatchString(f[4]) {
			continue
		}
		out = append(out, mesh.Pending{Name: f[0], Kind: kind(f[1]), EnrolledAt: f[2], Origin: f[3], Need: f[4]})
	}
	return out, nil
}

// codeLines is what dm reads on stdin: one fingerprint tail per line.
func codeLines(codes []string) (string, bool) {
	var sb strings.Builder
	for _, c := range codes {
		if !mesh.ValidCode(c) {
			return "", false
		}
		sb.WriteString(c)
		sb.WriteByte('\n')
	}
	return sb.String(), true
}

func (b *Backend) Approve(ctx context.Context, name string, asSigner bool, codes []string) error {
	stdin, ok := codeLines(codes)
	if !mesh.ValidName(name) || !ok || len(codes) == 0 || len(codes) > 2 {
		return mesh.ErrInvalid
	}
	args := []string{"approve", name}
	if asSigner {
		args = append(args, "signer")
	}
	_, err := b.r.run(ctx, call{timeout: changes, change: true, stdin: stdin, args: args})
	return err
}

func (b *Backend) Trust(ctx context.Context) (mesh.Trust, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"trust"}})
	if err != nil {
		return mesh.Trust{}, err
	}
	t := mesh.Trust{Mode: "open"}
	if f, ok := first(rows, "mode", 1); ok && f[0] == "signed" {
		t.Mode = "signed"
	}
	for _, f := range rowsOf(rows, "fp", 2) {
		if !fpRE.MatchString(f[1]) {
			continue
		}
		switch f[0] {
		case "client":
			t.ClientFP = f[1]
		case "host":
			t.HostFP = f[1]
		}
	}
	for _, f := range rowsOf(rows, "approver", 2) {
		if mesh.ValidName(f[0]) && fpRE.MatchString(f[1]) {
			t.Approvers = append(t.Approvers, mesh.Approver{Name: f[0], Fingerprint: f[1]})
		}
	}
	if f, ok := first(rows, "me", 1); ok {
		t.IsApprover = f[0] == "1"
	}
	if f, ok := first(rows, "waiting", 1); ok {
		if n, err := strconv.Atoi(f[0]); err == nil && n >= 0 {
			t.Waiting = n
		}
	}
	return t, nil
}

func (b *Backend) Invite(ctx context.Context, name, lan string, watchHub bool) (mesh.Invite, error) {
	if !mesh.ValidNewName(name) || (lan != "" && !mesh.ValidLAN(lan)) {
		return mesh.Invite{}, mesh.ErrInvalid
	}
	args := []string{"invite", name, "-"}
	if lan != "" {
		args[2] = lan
	}
	if watchHub {
		args = append(args, "watch")
	}
	rows, err := b.r.run(ctx, call{timeout: hub, change: true, args: args})
	if err != nil {
		return mesh.Invite{}, err
	}
	f, ok := first(rows, "join", 1)
	if !ok || f[0] == "" {
		return mesh.Invite{}, errAnswer
	}
	inv := mesh.Invite{Join: f[0]}
	for _, n := range rowsOf(rows, "note", 1) {
		if n[0] != "" {
			inv.Notes = append(inv.Notes, n[0])
		}
	}
	if q, ok := first(rows, "qr", 1); ok {
		if svg, err := base64.StdEncoding.DecodeString(q[0]); err == nil && len(svg) < 256<<10 &&
			len(svg) > 0 && svg[0] == svgStart[0] {
			inv.QRSVG = svg
		}
	}
	return inv, nil
}

func (b *Backend) Remove(ctx context.Context, name string, codes []string) error {
	stdin, ok := codeLines(codes)
	if !mesh.ValidName(name) || !ok || len(codes) > 1 {
		return mesh.ErrInvalid
	}
	_, err := b.r.run(ctx, call{timeout: changes, change: true, stdin: stdin, args: []string{"remove", name}})
	return err
}

func (b *Backend) Notify(ctx context.Context, action string) (string, error) {
	if !mesh.ValidNotifyAction(action) {
		return "", mesh.ErrInvalid
	}
	rows, err := b.r.run(ctx, call{timeout: local, change: action != "status", args: []string{"notify", action}})
	if err != nil {
		return "", err
	}
	if f, ok := first(rows, "notify", 1); ok {
		switch f[0] {
		case mesh.NotifyOn, mesh.NotifyOff, mesh.NotifyUnavailable:
			return f[0], nil
		}
	}
	return "", errAnswer
}

func (b *Backend) Refresh(ctx context.Context) error {
	_, err := b.r.run(ctx, call{timeout: hub, change: true, args: []string{"refresh"}})
	return err
}

// kind keeps the three kinds the hub knows; anything else is shown as a plain client.
func kind(s string) string {
	switch s {
	case mesh.KindMachine, mesh.KindPhone:
		return s
	}
	return mesh.KindClient
}

var wordRE = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)

// word keeps short lowercase identifiers (platform, language, rule label) and drops the rest.
func word(s string) string {
	if wordRE.MatchString(s) {
		return s
	}
	return ""
}

func (b *Backend) SendFiles(ctx context.Context, host string, paths []string) (string, error) {
	if !mesh.ValidName(host) || len(paths) == 0 || len(paths) > 50 {
		return "", mesh.ErrInvalid
	}
	for _, p := range paths {
		if !filepath.IsAbs(p) || strings.ContainsAny(p, "\t\n\r") {
			return "", mesh.ErrInvalid
		}
	}
	rows, err := b.r.run(ctx, call{timeout: transfer, change: true, args: append([]string{"send", host}, paths...)})
	if err != nil {
		return "", err
	}
	f, ok := first(rows, "sent", 3)
	if !ok || !folderRE.MatchString(f[1]) {
		return "", errAnswer
	}
	return f[1], nil
}

func (b *Backend) UpdateInfo(ctx context.Context) (mesh.Update, error) {
	rows, err := b.r.run(ctx, call{timeout: hub, args: []string{"update-check"}})
	if err != nil {
		return mesh.Update{}, err
	}
	f, ok := first(rows, "update", 4)
	if !ok || !versRE.MatchString(f[0]) {
		return mesh.Update{}, errAnswer
	}
	u := mesh.Update{Current: f[0], Mode: mesh.UpdateManual}
	if versRE.MatchString(f[1]) {
		u.Available = f[1]
		u.Newer = f[2] == "1"
	}
	switch f[3] {
	case mesh.UpdateAuto, mesh.UpdateSystem:
		u.Mode = f[3]
	}
	return u, nil
}

func (b *Backend) StartUpdate(context.Context) error {
	if b.UpdateLog == "" {
		return &mesh.CommandError{Message: "updates cannot be started from this panel"}
	}
	if err := b.r.detached(b.UpdateLog, "update"); err != nil {
		return &mesh.CommandError{Message: "the panel could not run dm: " + userMessage(err.Error())}
	}
	return nil
}
