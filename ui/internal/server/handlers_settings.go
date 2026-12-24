package server

import (
	"context"
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/internal/updater"
)

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "settings")
	v, _ := s.settingsView(r, p, false)
	s.renderPage(w, http.StatusOK, "settings", "base", v)
}

func (s *Server) settingsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "settings")
	v, refreshing := s.settingsView(r, p, true)
	markRefreshing(w, refreshing)
	s.renderFragment(w, "fragment-settings", v)
}

func (s *Server) settingsView(r *http.Request, p Page, wait bool) (settingsView, bool) {
	v := settingsView{Page: p}
	firewall := recalled(r.Context(), s, keyFirewall, firewallTTL, wait, s.backend.Firewall)
	notify := recalled(r.Context(), s, keyNotify, notifyTTL, wait, func(ctx context.Context) (string, error) {
		return s.backend.Notify(ctx, "status")
	})
	update := s.update(r, false)
	refreshing := firewall.Refreshing || notify.Refreshing || update.Refreshing
	if !wait && (!firewall.Known || !notify.Known) {
		return v, refreshing
	}
	v.Update = s.updateView(p, update)
	fleetNow := s.fleet.View(r.Context())
	v.Loaded = true
	v.Hub, v.HubVer = s.fleetView(p, fleetNow).Hub, fleetNow.Hub.Version
	v.Firewall = firewall.Value
	v.Notify = notify.Value
	if v.Notify == "" || notify.Err != nil {
		v.Notify = mesh.NotifyUnavailable
	}
	all, current := s.sessions.List(sessionID(r))
	for i, sess := range all {
		v.Sessions = append(v.Sessions, sessionRow{
			Agent: sess.Agent, Created: stamp(sess.Created), LastSeen: stamp(sess.LastSeen), Current: i == current,
		})
	}
	return v, refreshing
}

func (s *Server) update(r *http.Request, wait bool) known[mesh.Update] {
	return recalled(r.Context(), s, keyUpdate, updateTTL, wait, s.backend.UpdateInfo)
}

// updateView never holds the page back: the hub is asked in the background, and until it has
// answered the section shows the version this device runs.
func (s *Server) updateView(p Page, u known[mesh.Update]) updateView {
	v := updateView{Current: p.Self.Version}
	if u.Known && u.Err == nil {
		v.Known = true
		v.Current, v.Available, v.Newer, v.Mode = u.Value.Current, u.Value.Available, u.Value.Newer, u.Value.Mode
		v.CanStart = v.Newer && v.Mode != mesh.UpdateSystem && !s.demo
		v.CanAuto = v.Mode == mesh.UpdateAuto
		v.AutoOn = v.CanAuto && updater.Auto(s.stateDir)
	}
	if last, ok := updater.Last(s.stateDir); ok && last.To == v.Current {
		v.Last = p.T("update.last", last.From, last.To, stamp(last.At))
	}
	return v
}

// apiUpdate installs the hub's client now. The installer restarts the panel when it is done.
func (s *Server) apiUpdate(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	u := s.update(r, true)
	if u.Err != nil {
		return result{}, u.Err
	}
	res := result{Target: u.Value.Available}
	if u.Value.Mode == mesh.UpdateSystem {
		return res, refuse("update.system_only")
	}
	if !u.Value.Newer {
		s.recall.Forget(keyUpdate)
		return res, refuse("update.nothing")
	}
	if err := s.backend.StartUpdate(r.Context()); err != nil {
		return res, err
	}
	res.Message = p.T("update.started", u.Value.Available)
	return res, nil
}

// apiUpdateCheck asks the hub now which version it offers.
func (s *Server) apiUpdateCheck(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	u, err := s.backend.UpdateInfo(r.Context())
	if err != nil {
		return result{}, err
	}
	s.recall.Set(keyUpdate, u)
	res := result{Target: u.Available}
	switch {
	case u.Available == "":
		return res, refuse("update.unknown")
	case u.Newer:
		res.Message = p.T("update.found", u.Available)
	default:
		res.Message = p.T("update.none", u.Current)
	}
	return res, nil
}

// apiUpdateAuto turns installing by itself on or off for this device.
func (s *Server) apiUpdateAuto(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		On bool `json:"on"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: map[bool]string{true: "on", false: "off"}[in.On]}
	if err := updater.SetAuto(s.stateDir, in.On); err != nil {
		s.log.Printf("update preference: %v", err)
		return res, refuse("error.internal")
	}
	res.Message = p.T("update.auto." + res.Target)
	return res, nil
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
	state, err := s.backend.Notify(r.Context(), in.State)
	if err != nil {
		return res, err
	}
	s.recall.Set(keyNotify, state)
	res.Message = p.T("notify.done." + in.State)
	return res, nil
}
