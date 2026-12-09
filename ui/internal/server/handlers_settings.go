package server

import (
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "settings")
	s.renderPage(w, http.StatusOK, "settings", "base", settingsView{Page: p})
}

func (s *Server) settingsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "settings")
	fv := s.fleetView(p, s.fleet.View(r.Context()))
	v := settingsView{Page: p, Loaded: true, Hub: fv.Hub, HubVer: s.fleet.View(r.Context()).Hub.Version}
	v.Firewall, _ = s.backend.Firewall(r.Context())
	v.Notify, _ = s.backend.Notify(r.Context(), "status")
	if v.Notify == "" {
		v.Notify = mesh.NotifyUnavailable
	}
	all, current := s.sessions.List(sessionID(r))
	for i, sess := range all {
		v.Sessions = append(v.Sessions, sessionRow{
			Agent: sess.Agent, Created: stamp(sess.Created), LastSeen: stamp(sess.LastSeen), Current: i == current,
		})
	}
	s.renderFragment(w, "fragment-settings", v)
}

// apiNotify turns the push notifications of this device on or off.
func (s *Server) apiNotify(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		State string `json:"state"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.State}
	if in.State != mesh.NotifyOn && in.State != mesh.NotifyOff {
		return result{}, refuse("error.invalid")
	}
	if _, err := s.backend.Notify(r.Context(), in.State); err != nil {
		return res, err
	}
	res.Message = p.T("notify.done." + in.State)
	return res, nil
}
