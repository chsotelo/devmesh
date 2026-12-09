package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/fleet"
	"github.com/chsotelo/devmesh/ui/internal/i18n"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const langCookie = "dmui_lang"

// Page is what every template gets: who is looking, in which language, and the words.
type Page struct {
	Lang      string
	Languages []string
	Active    string // the page's name: which navigation entry is lit
	Title     string
	CSRF      string
	Version   string
	Demo      bool
	Self      mesh.Self
	words     *i18n.Bundle
}

// T is the sentence for key in the reader's language.
func (p Page) T(key string, args ...any) string { return p.words.T(p.Lang, key, args...) }

// langOf picks the language of a request: what the user chose in the panel, else what the
// browser prefers, else the language of the device.
func (s *Server) langOf(r *http.Request) string {
	if c, err := r.Cookie(langCookie); err == nil && s.words.Has(c.Value) {
		return c.Value
	}
	if al := r.Header.Get("Accept-Language"); al != "" {
		return s.words.Pick(al, s.lang)
	}
	return s.lang
}

func (s *Server) newPage(r *http.Request, active string) Page {
	p := Page{
		Lang:      s.langOf(r),
		Languages: s.words.Languages(),
		Active:    active,
		Version:   s.version,
		Demo:      s.demo,
		words:     s.words,
	}
	if active != "" {
		p.Title = p.T("nav." + active)
	}
	if id := sessionID(r); id != "" {
		p.CSRF = s.sessions.CSRFToken(id)
		p.Self, _ = s.fleet.Self(r.Context())
	}
	return p
}

// --- colours ------------------------------------------------------------------------------

var (
	ansi16    = [16]string{"#1c1c1c", "#c23a3a", "#3a9a4a", "#b58900", "#3b6fd4", "#a04fc0", "#2a9d9d", "#c8c8c8", "#6b6b6b", "#ef5350", "#57c26a", "#e0b93a", "#5c8dee", "#c678dd", "#4fc3c3", "#f2f2f2"}
	cubeSteps = [6]int{0, 95, 135, 175, 215, 255}
)

// colour turns a device's xterm colour index into a CSS colour ("" when it has none).
func colour(index int) string {
	switch {
	case index < 0 || index > 255:
		return ""
	case index < 16:
		return ansi16[index]
	case index < 232:
		n := index - 16
		return fmt.Sprintf("#%02x%02x%02x", cubeSteps[n/36], cubeSteps[n/6%6], cubeSteps[n%6])
	default:
		v := 8 + 10*(index-232)
		return fmt.Sprintf("#%02x%02x%02x", v, v, v)
	}
}

// --- fleet --------------------------------------------------------------------------------

// Reachability, as a card shows it.
const (
	stateOn       = "on"
	stateOff      = "off"
	stateChecking = "checking"
	stateUnknown  = "unknown"
)

type machineCard struct {
	Name       string
	Colour     string
	User       string
	IP         string
	LAN        string
	IsSelf     bool
	State      string
	StateLabel string
	PathLabel  string
	CanWake    bool
	CanSuspend bool
	CanOff     bool
	Note       string
}

type phoneCard struct {
	Name   string
	IP     string
	IsSelf bool
}

type hubChip struct {
	State string // stateOn, stateOff or stateChecking
	Label string
}

type fleetView struct {
	Page
	Machines []machineCard
	Phones   []phoneCard
	Hub      hubChip
	Err      string
}

func memberState(m fleet.Member) string {
	switch {
	case m.Known && m.Status.Online():
		return stateOn
	case m.Known:
		return stateOff
	case m.Failed:
		return stateUnknown
	}
	return stateChecking
}

func (s *Server) fleetView(p Page, v fleet.View) fleetView {
	out := fleetView{Page: p}
	if v.Err != nil {
		out.Err = s.message(p, v.Err)
	}
	switch {
	case !v.HubKnown:
		out.Hub = hubChip{State: stateChecking, Label: p.T("hub.checking")}
	case v.Hub.Reachable:
		out.Hub = hubChip{State: stateOn, Label: p.T("hub.on")}
	default:
		out.Hub = hubChip{State: stateOff, Label: p.T("hub.off")}
	}
	for _, m := range v.Members {
		if m.Kind != mesh.KindMachine {
			out.Phones = append(out.Phones, phoneCard{Name: m.Name, IP: m.IP, IsSelf: m.IsSelf})
			continue
		}
		c := machineCard{Name: m.Name, Colour: colour(m.Color), User: m.User, IP: m.IP, LAN: m.LAN, IsSelf: m.IsSelf}
		c.State = memberState(m)
		c.StateLabel = p.T("state." + c.State)
		if m.Known {
			if m.Status.Online() {
				c.PathLabel = p.T("path." + m.Status.Path)
			}
			c.CanWake, c.CanSuspend, c.CanOff = m.Status.CanWake, m.Status.CanSuspend, m.Status.CanOff
			if !c.CanWake && !c.CanSuspend && !c.CanOff && m.Status.Why != "ok" && m.Status.Why != "self" {
				c.Note = m.Status.WhyText
			}
		}
		out.Machines = append(out.Machines, c)
	}
	return out
}

// --- doors --------------------------------------------------------------------------------

type doorRow struct {
	Device     string
	State      string
	StateLabel string
	ClosesAt   int64 // unix seconds, 0 when unknown
	Command    string
	Guests     string // who an open door lets in, as a sentence part: "laptop, mac"
}

type doorsView struct {
	Page
	Loaded    bool
	IsHost    bool
	CanOpen   bool
	Why       string
	Own       doorRow
	Doors     []doorRow
	Durations []string
	Err       string
}

var doorDurations = []string{"15m", "30m", "1h", "2h", "4h"}

func (s *Server) doorsView(p Page, d mesh.Doors, err error) doorsView {
	out := doorsView{Page: p, Loaded: true, Durations: doorDurations}
	if err != nil {
		out.Err = s.message(p, err)
		return out
	}
	out.IsHost = d.Role == mesh.DoorHost
	out.CanOpen = d.CanOpen
	if d.Why != "" {
		out.Why = p.T("doors.why." + d.Why)
	}
	for _, door := range d.Doors {
		row := doorRow{Device: door.Device, State: door.State, StateLabel: p.T("doors.state." + door.State), Command: "ssh " + door.Device + "-door"}
		if !door.ClosesAt.IsZero() {
			row.ClosesAt = door.ClosesAt.Unix()
		}
		row.Guests = strings.Join(door.Guests, ", ")
		if out.IsHost && door.Device == p.Self.Name {
			out.Own = row
			continue
		}
		out.Doors = append(out.Doors, row)
	}
	if out.IsHost && out.Own.Device == "" {
		out.Own = doorRow{Device: p.Self.Name, State: mesh.DoorClosed, StateLabel: p.T("doors.state.closed")}
	}
	return out
}

// --- ports --------------------------------------------------------------------------------

type machineChip struct {
	Name     string
	Colour   string
	State    string
	Selected bool
}

type portRow struct {
	Number    int
	Process   string
	LocalPort int // > 0 when it is already forwarded to this device
	URL       string
}

type forwardRow struct {
	LocalPort  int
	RemotePort int
	Host       string
	URL        string
}

type portsView struct {
	Page
	Machines []machineChip
	Host     string
	Loaded   bool
	Ports    []portRow
	Forwards []forwardRow
	Err      string
}

func localURL(port int) string { return fmt.Sprintf("http://localhost:%d", port) }

func (s *Server) machineChips(v fleet.View, selected string) []machineChip {
	var out []machineChip
	for _, m := range v.Machines() {
		out = append(out, machineChip{Name: m.Name, Colour: colour(m.Color), State: memberState(m), Selected: m.Name == selected})
	}
	return out
}

// --- devices ------------------------------------------------------------------------------

type deviceRow struct {
	Name      string
	Kind      string
	KindLabel string
	Colour    string
	IP        string
	LAN       string
	User      string
	IsSelf    bool
}

type devicesView struct {
	Page
	Devices   []deviceRow
	Approvals approvalsView
	Err       string
}

type pendingRow struct {
	Name        string
	KindLabel   string
	EnrolledAt  string
	Origin      string
	NeedsClient bool
	NeedsHost   bool
}

type fingerprint struct {
	Label string
	Head  string // everything but the tail
	Tail  string // the last 16 characters: what an approver types
}

type approvalsView struct {
	Page
	Loaded     bool
	Pending    []pendingRow
	Signed     bool
	IsApprover bool
	Mine       []fingerprint
	Approvers  []mesh.Approver
	Err        string
}

func splitFingerprint(label, fp string) fingerprint {
	if len(fp) <= 16 {
		return fingerprint{Label: label, Tail: fp}
	}
	return fingerprint{Label: label, Head: fp[:len(fp)-16], Tail: fp[len(fp)-16:]}
}

// --- settings -----------------------------------------------------------------------------

type sessionRow struct {
	Agent    string
	Created  string
	LastSeen string
	Current  bool
}

type updateView struct {
	Known     bool
	Current   string
	Available string
	Newer     bool
	Mode      string
	CanStart  bool
	CanAuto   bool   // this device may install by itself (signed keys, not a Linux machine)
	AutoOn    bool   // and the user has that turned on
	Last      string // the sentence about the last update this device made by itself
}

type settingsView struct {
	Page
	Loaded   bool
	Update   updateView
	Hub      hubChip
	HubVer   string
	Firewall mesh.Firewall
	Notify   string
	Sessions []sessionRow
}

func stamp(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }
