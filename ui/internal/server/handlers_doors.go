package server

import (
	"net/http"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func (s *Server) doorsPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "doors")
	// The doors are asked over the network: the page is drawn from the last answer, and only
	// a door never asked about shows a placeholder first.
	d := s.doors(r, false)
	if !d.Known {
		s.renderPage(w, http.StatusOK, "doors", "base", doorsView{Page: p, Durations: doorDurations})
		return
	}
	s.renderPage(w, http.StatusOK, "doors", "base", s.doorsView(p, d.Value, d.Err))
}

func (s *Server) doors(r *http.Request, wait bool) known[mesh.Doors] {
	return recalled(r.Context(), s, keyDoors, doorsTTL, wait, s.backend.Doors)
}

// doorChanged records what an action just did to this device's door, so the page shows it at
// once; the door is asked about again right after, in case something else changed too.
func (s *Server) doorChanged(r *http.Request, name, state string, closesAt time.Time) {
	d := s.doors(r, false)
	if d.Known && d.Err == nil {
		next := mesh.Doors{Role: d.Value.Role, CanOpen: d.Value.CanOpen, Why: d.Value.Why}
		found := false
		for _, door := range d.Value.Doors {
			if door.Device == name {
				door.State, door.ClosesAt, found = state, closesAt, true
			}
			next.Doors = append(next.Doors, door)
		}
		if found {
			s.recall.Set(keyDoors, next)
		}
	}
	s.recall.Forget(keyDoors)
}

func (s *Server) doorsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "doors")
	d := s.doors(r, true)
	markRefreshing(w, d.Refreshing)
	s.renderFragment(w, "fragment-doors", s.doorsView(p, d.Value, d.Err))
}

func (s *Server) apiDoorOpen(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Duration string `json:"duration"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Duration}
	if !mesh.ValidDuration(in.Duration) {
		return result{}, refuse("error.invalid")
	}
	if err := s.backend.OpenDoor(r.Context(), in.Duration); err != nil {
		return res, err
	}
	s.doorChanged(r, p.Self.Name, mesh.DoorOpen, s.now().Add(time.Duration(mesh.DurationSeconds(in.Duration))*time.Second))
	res.Message = p.T("doors.opened", in.Duration)
	return res, nil
}

func (s *Server) apiDoorClose(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	if err := s.backend.CloseDoor(r.Context()); err != nil {
		return result{}, err
	}
	s.doorChanged(r, p.Self.Name, mesh.DoorClosed, time.Time{})
	return result{Message: p.T("doors.closed")}, nil
}
