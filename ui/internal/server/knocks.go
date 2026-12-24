package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// How the panel learns that a machine knocks. While someone is looking at the panel, one
// question stays open with the hub, which answers the moment the list of knocks changes: the
// knock shows up at once, and nothing is asked over and over. When nobody has looked for a
// while the question is not asked again, so a panel in the background costs nothing.
const (
	knockLooking = 90 * time.Second // someone looked this recently: keep listening
	knockRetry   = 8 * time.Second  // after the hub did not answer
	knockAsk     = 80 * time.Second
)

type knockWatch struct {
	mu        sync.Mutex
	list      []mesh.Knock
	known     bool
	listening bool
	lastLook  time.Time
}

// knocksNow returns the knocks known right now and keeps the listener alive.
func (s *Server) knocksNow() ([]mesh.Knock, bool) {
	w := &s.knocks
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastLook = s.now()
	if !w.listening {
		w.listening = true
		go s.listenForKnocks()
	}
	return append([]mesh.Knock(nil), w.list...), w.known
}

func (s *Server) listenForKnocks() {
	w := &s.knocks
	token := ""
	for {
		w.mu.Lock()
		if s.now().Sub(w.lastLook) > knockLooking {
			w.listening = false
			w.mu.Unlock()
			return
		}
		w.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), knockAsk)
		list, next, err := s.backend.Knocks(ctx, token)
		cancel()
		if err != nil || next == "" || next == "0" {
			// The hub did not answer (or this device has no door): ask plainly again later.
			token = ""
			time.Sleep(knockRetry)
			continue
		}
		token = next
		w.mu.Lock()
		w.list, w.known = list, true
		w.mu.Unlock()
	}
}

// forgetKnock drops an answered knock at once (the listener confirms it a moment later) and
// returns it, when it was known.
func (s *Server) forgetKnock(from string) (mesh.Knock, bool) {
	w := &s.knocks
	w.mu.Lock()
	defer w.mu.Unlock()
	var found mesh.Knock
	ok := false
	kept := make([]mesh.Knock, 0, len(w.list))
	for _, k := range w.list {
		if k.From == from {
			found, ok = k, true
			continue
		}
		kept = append(kept, k)
	}
	w.list = kept
	return found, ok
}

// knockLetIn records that this device's door now lets a machine in, so the page shows it at
// once; the door is asked about again right after.
func (s *Server) knockLetIn(r *http.Request, self string, k mesh.Knock) {
	d := s.doors(r, false)
	if d.Known && d.Err == nil {
		until := s.now().Add(time.Duration(mesh.DurationSeconds(k.Duration)) * time.Second)
		next := mesh.Doors{Role: d.Value.Role, CanOpen: d.Value.CanOpen, Why: d.Value.Why}
		for _, door := range d.Value.Doors {
			if door.Device == self {
				if door.State != mesh.DoorOpen {
					door.State, door.Guests, door.ClosesAt = mesh.DoorOpen, nil, until
				} else if until.After(door.ClosesAt) {
					door.ClosesAt = until
				}
				door.Guests = append(append([]string(nil), door.Guests...), k.From)
			}
			next.Doors = append(next.Doors, door)
		}
		s.recall.Set(keyDoors, next)
	}
	s.recall.Forget(keyDoors)
}

type knockRow struct {
	From     string
	Colour   string
	Duration string
	Reason   string
}

type knocksView struct {
	Page
	Knocks []knockRow
}

func (s *Server) knocksView(r *http.Request, p Page) knocksView {
	v := knocksView{Page: p}
	if p.Self.Kind != mesh.KindPhone {
		return v
	}
	list, _ := s.knocksNow()
	fleetNow := s.fleet.View(r.Context())
	for _, k := range list {
		row := knockRow{From: k.From, Duration: k.Duration, Reason: k.Reason}
		if m, ok := fleetNow.Member(k.From); ok {
			row.Colour = colour(m.Color)
		}
		v.Knocks = append(v.Knocks, row)
	}
	return v
}

func (s *Server) knocksPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "")
	s.renderFragment(w, "fragment-knocks", s.knocksView(r, p))
}

// apiKnockAnswer lets a knocking machine in, or turns it away. "Yes" opens this device's door
// for that machine alone and for the time it asked; devmesh checks the knock's signature again
// before it opens anything.
func (s *Server) apiKnockAnswer(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		From   string `json:"from"`
		Accept bool   `json:"accept"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	answer := "no"
	if in.Accept {
		answer = "yes"
	}
	res := result{Target: in.From + " " + answer}
	if !mesh.ValidName(in.From) {
		return result{}, refuse("error.invalid")
	}
	if err := s.backend.AnswerKnock(r.Context(), in.From, in.Accept); err != nil {
		return res, err
	}
	k, known := s.forgetKnock(in.From)
	if in.Accept && known {
		s.knockLetIn(r, p.Self.Name, k)
	} else {
		s.recall.Forget(keyDoors)
	}
	if in.Accept {
		res.Message = p.T("knock.accepted", in.From)
	} else {
		res.Message = p.T("knock.declined", in.From)
	}
	return res, nil
}

// apiKnock asks a phone or tablet to let this machine in.
func (s *Server) apiKnock(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Device   string `json:"device"`
		Duration string `json:"duration"`
		Reason   string `json:"reason"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Device + " " + in.Duration}
	if !mesh.ValidName(in.Device) || !mesh.ValidDuration(in.Duration) {
		return result{}, refuse("error.invalid")
	}
	if !mesh.ValidReason(in.Reason) {
		return res, refuse("knock.bad_reason")
	}
	if m, ok := s.fleet.View(r.Context()).Member(in.Device); !ok || m.Kind != mesh.KindPhone {
		return res, refuse("error.no_device", in.Device)
	}
	if err := s.backend.SendKnock(r.Context(), in.Device, in.Duration, in.Reason); err != nil {
		return res, err
	}
	s.recall.Forget(keyDoors)
	res.Message = p.T("knock.sent", in.Device)
	return res, nil
}
