package server

import (
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func (s *Server) doorsPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "doors")
	// The doors are asked over the network: the page comes first, its content right after.
	s.renderPage(w, http.StatusOK, "doors", "base", doorsView{Page: p})
}

func (s *Server) doorsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "doors")
	d, err := s.backend.Doors(r.Context())
	s.renderFragment(w, "fragment-doors", s.doorsView(p, d, err))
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
	res.Message = p.T("doors.opened", in.Duration)
	return res, nil
}

func (s *Server) apiDoorClose(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	if err := s.backend.CloseDoor(r.Context()); err != nil {
		return result{}, err
	}
	return result{Message: p.T("doors.closed")}, nil
}
