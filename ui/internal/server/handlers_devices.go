package server

import (
	"encoding/base64"
	"net/http"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func (s *Server) devicesView(r *http.Request, p Page) devicesView {
	v := s.fleet.View(r.Context())
	out := devicesView{Page: p}
	if v.Err != nil {
		out.Err = s.message(p, v.Err)
	}
	for _, m := range v.Members {
		out.Devices = append(out.Devices, deviceRow{
			Name: m.Name, Kind: m.Kind, KindLabel: p.T("kind." + m.Kind), Colour: colour(m.Color),
			IP: m.IP, LAN: m.LAN, User: m.User, IsSelf: m.IsSelf,
		})
	}
	return out
}

func (s *Server) devicesPage(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "devices")
	s.renderPage(w, http.StatusOK, "devices", "base", s.devicesView(r, p))
}

func (s *Server) devicesPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "devices")
	s.renderFragment(w, "fragment-devices", s.devicesView(r, p))
}

// approvalsPartial shows who waits for a signature and how this device takes part in trust.
// Both come from the hub, so they load after the page.
func (s *Server) approvalsPartial(w http.ResponseWriter, r *http.Request) {
	p := s.newPage(r, "devices")
	v := approvalsView{Page: p, Loaded: true}
	trust, err := s.backend.Trust(r.Context())
	if err != nil {
		v.Err = s.message(p, err)
		s.renderFragment(w, "fragment-approvals", v)
		return
	}
	v.Signed = trust.Mode == "signed"
	v.IsApprover = trust.IsApprover
	v.Approvers = trust.Approvers
	if trust.ClientFP != "" {
		v.Mine = append(v.Mine, splitFingerprint(p.T("trust.client_key"), trust.ClientFP))
	}
	if trust.HostFP != "" {
		v.Mine = append(v.Mine, splitFingerprint(p.T("trust.host_key"), trust.HostFP))
	}
	pending, err := s.backend.Pending(r.Context())
	if err != nil {
		v.Err = s.message(p, err)
	}
	for _, d := range pending {
		v.Pending = append(v.Pending, pendingRow{
			Name: d.Name, KindLabel: p.T("kind." + d.Kind), EnrolledAt: d.EnrolledAt, Origin: d.Origin,
			NeedsClient: d.NeedsClient(), NeedsHost: d.NeedsHost() && d.Kind == mesh.KindMachine,
		})
	}
	s.renderFragment(w, "fragment-approvals", v)
}

// apiInvite asks the hub for a join line for a new device.
func (s *Server) apiInvite(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Name  string `json:"name"`
		LAN   string `json:"lan"`
		Watch bool   `json:"watch"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Name}
	if !mesh.ValidNewName(in.Name) {
		return result{}, refuse("devices.bad_name")
	}
	if in.LAN != "" && !mesh.ValidLAN(in.LAN) {
		return res, refuse("devices.bad_lan")
	}
	inv, err := s.backend.Invite(r.Context(), in.Name, in.LAN, in.Watch)
	if err != nil {
		return res, err
	}
	data := map[string]any{"name": in.Name, "join": inv.Join, "notes": inv.Notes}
	if len(inv.QRSVG) > 0 {
		// Shown through <img>: an SVG there cannot run scripts or load anything.
		data["qr"] = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(inv.QRSVG)
	}
	res.Message, res.Data = p.T("devices.invited", in.Name), data
	return res, nil
}

// apiApprove signs a waiting device. The fingerprint tails are read by the user on the new
// device and typed here; devmesh compares them with the keys the hub lists, and signs nothing
// when one differs. The panel never sees the expected values.
func (s *Server) apiApprove(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Name       string `json:"name"`
		Signer     bool   `json:"signer"`
		ClientCode string `json:"client_code"`
		HostCode   string `json:"host_code"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Name}
	if !mesh.ValidName(in.Name) {
		return result{}, refuse("error.invalid")
	}
	pending, err := s.backend.Pending(r.Context())
	if err != nil {
		return res, err
	}
	var row *mesh.Pending
	for i := range pending {
		if pending[i].Name == in.Name {
			row = &pending[i]
		}
	}
	if row == nil {
		return res, refuse("approve.nothing", in.Name)
	}
	// The same order "dm approve" asks in: the client key, then the host key.
	var codes []string
	if row.NeedsClient() || in.Signer {
		codes = append(codes, in.ClientCode)
	}
	if row.NeedsHost() && row.Kind == mesh.KindMachine {
		codes = append(codes, in.HostCode)
	}
	for _, c := range codes {
		if !mesh.ValidCode(c) {
			return res, refuse("approve.bad_code")
		}
	}
	if err := s.backend.Approve(r.Context(), in.Name, in.Signer, codes); err != nil {
		return res, err
	}
	s.fleet.Reload(r.Context())
	res.Message = p.T("approve.done", in.Name)
	return res, nil
}

// apiRemove takes a device out of the mesh. The request must repeat its name.
func (s *Server) apiRemove(w http.ResponseWriter, r *http.Request, p Page) (result, error) {
	var in struct {
		Name    string `json:"name"`
		Confirm string `json:"confirm"`
		Code    string `json:"code"`
	}
	if err := decode(r, &in); err != nil {
		return result{}, err
	}
	res := result{Target: in.Name}
	if !mesh.ValidName(in.Name) {
		return result{}, refuse("error.invalid")
	}
	if in.Confirm != in.Name {
		return res, refuse("remove.confirm_mismatch", in.Name)
	}
	if in.Name == p.Self.Name {
		return res, refuse("remove.self")
	}
	var codes []string
	if in.Code != "" {
		if !mesh.ValidCode(in.Code) {
			return res, refuse("approve.bad_code")
		}
		codes = []string{in.Code}
	}
	if err := s.backend.Remove(r.Context(), in.Name, codes); err != nil {
		return res, err
	}
	s.fleet.Reload(r.Context())
	res.Message = p.T("remove.done", in.Name)
	return res, nil
}
