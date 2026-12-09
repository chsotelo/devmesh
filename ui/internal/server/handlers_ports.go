package server

import (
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
	host := s.selectedHost(r)
	s.renderPage(w, http.StatusOK, "ports", "base", portsView{
		Page: p, Host: host, Machines: s.machineChips(s.fleet.View(r.Context()), host),
	})
}

func (s *Server) portsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "ports")
	v := portsView{Page: p, Host: s.selectedHost(r), Loaded: true}
	forwards, err := s.backend.Forwards(r.Context())
	if err != nil {
		v.Err = s.message(p, err)
	}
	local := map[string]int{}
	for _, f := range forwards {
		v.Forwards = append(v.Forwards, forwardRow{LocalPort: f.LocalPort, RemotePort: f.RemotePort, Host: f.Host, URL: localURL(f.LocalPort)})
		local[f.Host+":"+strconv.Itoa(f.RemotePort)] = f.LocalPort
	}
	if v.Host != "" {
		ports, err := s.backend.Ports(r.Context(), v.Host)
		if err != nil {
			v.Err = s.message(p, err)
		}
		for _, port := range ports {
			row := portRow{Number: port.Number, Process: port.Process}
			if lp := local[v.Host+":"+strconv.Itoa(port.Number)]; lp > 0 {
				row.LocalPort, row.URL = lp, localURL(lp)
			}
			v.Ports = append(v.Ports, row)
		}
	}
	s.renderFragment(w, "fragment-ports", v)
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
	res.Message = p.T("ports.stopped", in.Port)
	return res, nil
}
