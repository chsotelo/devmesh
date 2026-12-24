package server

import (
	"context"
	"net/http"
	"strconv"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// selectedHost is the machine named in the address, if the mesh has it.
func (s *Server) selectedHost(r *http.Request) string {
	host := r.URL.Query().Get("host")
	if !mesh.ValidName(host) {
		return ""
	}
	if m, ok := s.fleet.View(r.Context()).Member(host); !ok || m.Kind != mesh.KindMachine {
		return ""
	}
	return host
}

func (s *Server) portsPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "ports")
	v, _ := s.portsView(r, p, false)
	s.renderPage(w, http.StatusOK, "ports", "base", v)
}

func (s *Server) portsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "ports")
	v, refreshing := s.portsView(r, p, true)
	markRefreshing(w, refreshing)
	s.renderFragment(w, "fragment-ports", v)
}

func (s *Server) forwards(r *http.Request, wait bool) known[[]mesh.Forward] {
	return recalled(r.Context(), s, keyForwards, forwardsTTL, wait, s.backend.Forwards)
}

// portsView is the ports of the selected machine and what is forwarded to this device. Without
// wait, whatever was never asked leaves the view not Loaded (the page shows a placeholder).
func (s *Server) portsView(r *http.Request, p Page, wait bool) (portsView, bool) {
	host := s.selectedHost(r)
	v := portsView{Page: p, Host: host, Machines: s.machineChips(s.fleet.View(r.Context()), host)}
	forwards := s.forwards(r, wait)
	refreshing := forwards.Refreshing
	var ports known[[]mesh.Port]
	if host != "" {
		ports = recalled(r.Context(), s, keyPorts+host, portsTTL, wait, func(ctx context.Context) ([]mesh.Port, error) {
			return s.backend.Ports(ctx, host)
		})
		refreshing = refreshing || ports.Refreshing
	}
	if !wait && (!forwards.Known || host != "" && !ports.Known) {
		return v, refreshing
	}
	v.Loaded = true
	if forwards.Err != nil {
		v.Err = s.message(p, forwards.Err)
	}
	local := map[string]int{}
	for _, f := range forwards.Value {
		v.Forwards = append(v.Forwards, forwardRow{LocalPort: f.LocalPort, RemotePort: f.RemotePort, Host: f.Host, URL: localURL(f.LocalPort)})
		local[f.Host+":"+strconv.Itoa(f.RemotePort)] = f.LocalPort
	}
	if ports.Err != nil {
		v.Err = s.message(p, ports.Err)
	}
	for _, port := range ports.Value {
		row := portRow{Number: port.Number, Process: port.Process}
		if lp := local[host+":"+strconv.Itoa(port.Number)]; lp > 0 {
			row.LocalPort, row.URL = lp, localURL(lp)
		}
		v.Ports = append(v.Ports, row)
	}
	return v, refreshing
}

// forwardsChanged records what an action just did to the forwards, and asks for them again.
func (s *Server) forwardsChanged(r *http.Request, change func([]mesh.Forward) []mesh.Forward) {
	if f := s.forwards(r, false); f.Known && f.Err == nil {
		s.recall.Set(keyForwards, change(append([]mesh.Forward(nil), f.Value...)))
	}
	s.recall.Forget(keyForwards)
}

func (s *Server) apiForward(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Host + ":" + strconv.Itoa(in.Port)}
	if !mesh.ValidName(in.Host) || !mesh.ValidPort(in.Port) {
		return result{}, refuse("error.invalid")
	}
	fw, err := s.backend.StartForward(r.Context(), in.Host, in.Port)
	if err != nil {
		return res, err
	}
	s.forwardsChanged(r, func(all []mesh.Forward) []mesh.Forward { return append(all, fw) })
	res.Message = p.T("ports.forwarded", in.Host, in.Port, fw.LocalPort)
	res.Data = map[string]string{"url": localURL(fw.LocalPort)}
	return res, nil
}

func (s *Server) apiForwardStop(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Port int `json:"port"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: strconv.Itoa(in.Port)}
	if !mesh.ValidPort(in.Port) {
		return result{}, refuse("error.invalid")
	}
	if err := s.backend.StopForward(r.Context(), in.Port); err != nil {
		return res, err
	}
	s.forwardsChanged(r, func(all []mesh.Forward) []mesh.Forward {
		kept := all[:0]
		for _, f := range all {
			if f.LocalPort != in.Port {
				kept = append(kept, f)
			}
		}
		return kept
	})
	res.Message = p.T("ports.stopped", in.Port)
	return res, nil
}
