package server

import (
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func (s *Server) fleetPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "fleet")
	s.renderPage(w, http.StatusOK, "fleet", "base", s.fleetView(p, s.fleet.View(r.Context())))
}

func (s *Server) fleetPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "fleet")
	s.renderFragment(w, "fragment-fleet", s.fleetView(p, s.fleet.View(r.Context())))
}

// apiPower wakes, suspends or powers off a machine. Powering off cannot be undone from here
// (the machine needs its power button), so the request must repeat the machine's name.
func (s *Server) apiPower(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Host    string `json:"host"`
		Action  string `json:"action"`
		Confirm string `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Host + " " + in.Action}
	if !mesh.ValidName(in.Host) || !mesh.ValidPowerAction(in.Action) {
		return result{}, refuse("error.invalid")
	}
	m, ok := s.fleet.View(r.Context()).Member(in.Host)
	if !ok || m.Kind != mesh.KindMachine {
		return res, refuse("error.no_device", in.Host)
	}
	if in.Action == mesh.PowerOff && in.Confirm != in.Host {
		return res, refuse("power.confirm_mismatch", in.Host)
	}
	if err := s.backend.Power(r.Context(), in.Host, in.Action); err != nil {
		return res, err
	}
	s.fleet.Forget(in.Host)
	res.Message = p.T("power.done."+in.Action, in.Host)
	return res, nil
}

// apiRefresh pulls the device list from the hub again.
func (s *Server) apiRefresh(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	if err := s.backend.Refresh(r.Context()); err != nil {
		return result{}, err
	}
	s.fleet.Reload(r.Context())
	s.recall.Forget("")
	return result{Message: p.T("refresh.done")}, nil
}
