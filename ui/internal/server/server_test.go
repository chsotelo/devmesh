package server

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/audit"
	"github.com/chsotelo/devmesh/ui/internal/auth"
	"github.com/chsotelo/devmesh/ui/internal/demo"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

const (
	testHost   = "127.0.0.1:7373"
	testOrigin = "http://" + testHost
)

// panel is a server over the demo mesh with one signed-in browser.
type panel struct {
	t       *testing.T
	srv     *Server
	handler http.Handler
	secret  auth.Secret
	dir     string
	cookie  *http.Cookie
	key     string
}

func newPanel(t *testing.T, kind string) *panel {
	t.Helper()
	dir := t.TempDir()
	secret, err := auth.LoadSecret(dir)
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := auth.OpenSessions(dir, secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(Options{
		Backend: demo.New(kind).Instant(), Secret: secret, Sessions: sessions, Audit: audit.Open(dir),
		Port: 7373, Demo: true, Version: "test", StateDir: dir, Lang: "en", Log: log.New(io.Discard, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	p := &panel{t: t, srv: srv, handler: srv.Handler(), secret: secret, dir: dir}
	p.signIn()
	return p
}

func (p *panel) signIn() {
	p.t.Helper()
	token, err := p.secret.NewLinkToken(time.Now())
	if err != nil {
		p.t.Fatal(err)
	}
	res := p.do(p.request("GET", "/auth?t="+token, ""))
	if !signedIn(res) {
		p.t.Fatalf("sign in: %d\n%s", res.Code, res.Body.String())
	}
	for _, c := range res.Result().Cookies() {
		if c.Name == "dmui_7373" {
			p.cookie = c
		}
	}
	if p.cookie == nil {
		p.t.Fatal("no session cookie")
	}
	if !p.cookie.HttpOnly || p.cookie.SameSite != http.SameSiteLaxMode {
		p.t.Errorf("session cookie is not HttpOnly + SameSite=Lax: %+v", p.cookie)
	}
	p.key = keyOf(res)
}

// signedIn reports whether w is the answer to an accepted sign-in link: a page of its own (not
// a redirect, so the cookie is in place before the panel is asked for) that hands the browser
// the session's key and goes on to "/".
func signedIn(w *httptest.ResponseRecorder) bool {
	body := w.Body.String()
	return w.Code == http.StatusOK && keyOf(w) != "" && strings.Contains(body, `<meta name="dm-next" content="/">`) &&
		strings.Contains(body, "/js/key.js") && strings.Contains(body, `href="/"`)
}

var keyRE = regexp.MustCompile(`<meta name="dm-key" content="([^"]+)">`)

// keyOf is the session's key a sign-in page hands to the browser ("" when there is none).
func keyOf(w *httptest.ResponseRecorder) string {
	if m := keyRE.FindStringSubmatch(w.Body.String()); m != nil {
		return m[1]
	}
	return ""
}

func (p *panel) request(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = testHost
	return r
}

func (p *panel) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	return w
}

// get asks as the panel's own pages do: the cookie, and the session's key from the browser's
// storage (the scripts send it with every fragment).
func (p *panel) get(path string) *httptest.ResponseRecorder {
	r := p.request("GET", path, "")
	if p.cookie != nil {
		r.AddCookie(p.cookie)
	}
	if p.key != "" {
		r.Header.Set(keyHeader, p.key)
	}
	return p.do(r)
}

// getWithCookieOnly asks as a program that got hold of the cookie and nothing else would.
func (p *panel) getWithCookieOnly(path string) *httptest.ResponseRecorder {
	r := p.request("GET", path, "")
	r.AddCookie(p.cookie)
	return p.do(r)
}

// action builds a change exactly as the panel's own page sends it.
func (p *panel) action(path, body string) *http.Request {
	r := p.request("POST", path, body)
	r.AddCookie(p.cookie)
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set(keyHeader, p.key)
	return r
}

func (p *panel) post(path, body string) (int, reply) {
	p.t.Helper()
	return p.answer(p.do(p.action(path, body)))
}

func (p *panel) answer(w *httptest.ResponseRecorder) (int, reply) {
	p.t.Helper()
	var out reply
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		p.t.Fatalf("answer is not JSON (%d): %s", w.Code, w.Body.String())
	}
	return w.Code, out
}

// --- who gets in --------------------------------------------------------------------------

func TestOnlyThisDevicesAddressIsServed(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	for _, host := range []string{"evil.example", "127.0.0.1", "127.0.0.1:9999", "10.73.0.2:7373", "localhost.evil.example:7373",
		"devmesh.localhost", "devmesh.localhost.evil.example:7373", "x.devmesh.localhost:7373", "devmesh.local:7373"} {
		r := p.request("GET", "/", "")
		r.Host = host
		r.AddCookie(p.cookie)
		if w := p.do(r); w.Code != http.StatusMisdirectedRequest {
			t.Errorf("Host %q: %d, want 421", host, w.Code)
		}
	}
	for _, host := range []string{"localhost:7373", "devmesh.localhost:7373", "[::1]:7373"} {
		r := p.request("GET", "/", "")
		r.Host = host
		r.AddCookie(p.cookie)
		if w := p.do(r); w.Code != http.StatusOK {
			t.Errorf("Host %q: %d, want 200", host, w.Code)
		}
	}
}

func TestNothingWithoutSigningIn(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	cookie := p.cookie
	p.cookie = nil
	for _, path := range []string{"/", "/doors", "/ports", "/devices", "/settings"} {
		if w := p.get(path); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/signin" {
			t.Errorf("%s: %d -> %q, want a redirect to /signin", path, w.Code, w.Header().Get("Location"))
		}
	}
	for _, path := range []string{"/partials/fleet", "/partials/doors", "/partials/ports", "/partials/devices", "/partials/approvals", "/partials/settings"} {
		if w := p.get(path); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 401", path, w.Code)
		}
	}
	r := p.request("POST", "/api/power", `{"host":"mini","action":"wake"}`)
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Content-Type", "application/json")
	if w := p.do(r); w.Code != http.StatusUnauthorized {
		t.Errorf("action without a session: %d, want 401", w.Code)
	}
	forged := *cookie
	forged.Value = "not-a-session"
	r = p.request("GET", "/", "")
	r.AddCookie(&forged)
	if w := p.do(r); w.Code != http.StatusSeeOther {
		t.Errorf("forged cookie: %d, want a redirect", w.Code)
	}
	if w := p.get("/signin"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "dm ui") {
		t.Errorf("sign-in page: %d", w.Code)
	}
}

func TestLinksWorkOnceAndBadOnesAreCounted(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	token, _ := p.secret.NewLinkToken(time.Now())
	if w := p.do(p.request("GET", "/auth?t="+token, "")); !signedIn(w) {
		t.Fatalf("first use: %d", w.Code)
	}
	if w := p.do(p.request("GET", "/auth?t="+token, "")); w.Header().Get("Location") != "/signin?failed" {
		t.Errorf("second use: -> %q", w.Header().Get("Location"))
	}
	// The whole link pasted into the form works too.
	token, _ = p.secret.NewLinkToken(time.Now())
	if w := p.do(p.request("GET", "/auth?t="+"http%3A%2F%2F127.0.0.1%3A7373%2Fauth%3Ft%3D"+token, "")); !signedIn(w) {
		t.Errorf("pasted link: %d", w.Code)
	}
	last := 0
	for i := 0; i < 12; i++ {
		last = p.do(p.request("GET", "/auth?t=guess", "")).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("after many bad links: %d, want 429", last)
	}
}

// A link opened from another app is, to the browser, a visit that another site started.
func TestALinkOpenedFromAnotherAppSignsIn(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	token, _ := p.secret.NewLinkToken(time.Now())
	r := p.request("GET", "/auth?t="+token, "")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Sec-Fetch-Dest", "document")
	w := p.do(r)
	if !signedIn(w) {
		t.Fatalf("sign in from another app: %d", w.Code)
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "dmui_7373" {
			cookie = c
		}
	}
	if cookie == nil || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cookie)
	}
	// The visit that follows, and any later one that starts outside the panel, is signed in.
	r = p.request("GET", "/", "")
	r.AddCookie(cookie)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Sec-Fetch-Dest", "document")
	if w := p.do(r); w.Code != http.StatusOK {
		t.Errorf("the panel after signing in: %d", w.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	for _, path := range []string{"/", "/signin", "/static/css/tokens.css", "/partials/fleet", "/nothing-here"} {
		h := p.get(path).Header()
		csp := h.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "form-action 'self'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP lacks %q: %s", path, want, csp)
			}
		}
		if strings.Contains(csp, "unsafe") {
			t.Errorf("%s: CSP allows something unsafe: %s", path, csp)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers = %v", path, h)
		}
	}
	if cc := p.get("/").Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("pages are cacheable: %q", cc)
	}
}

// --- changes only from the panel's own pages ------------------------------------------------

func TestChangesNeedOriginTokenAndJSON(t *testing.T) {
	const body = `{"host":"mini","action":"wake"}`
	breakIt := map[string]func(r *http.Request){
		"no origin":             func(r *http.Request) { r.Header.Del("Origin") },
		"another site":          func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"another local port":    func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:3000") },
		"another local name":    func(r *http.Request) { r.Header.Set("Origin", "http://devmesh.localhost:7373") },
		"same-site, not origin": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"cross-site fetch":      func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"no session key":        func(r *http.Request) { r.Header.Del(keyHeader) },
		"wrong session key":     func(r *http.Request) { r.Header.Set(keyHeader, "AAAA") },
		"a form, not JSON":      func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") },
		"plain text":            func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	}
	for name, change := range breakIt {
		p := newPanel(t, mesh.KindMachine)
		r := p.action("/api/power", body)
		change(r)
		if w := p.do(r); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, want 403 or 401", name, w.Code)
		}
		if st, _ := p.srv.backend.Status(r.Context(), "mini"); st.Online() {
			t.Errorf("%s: the machine was woken anyway", name)
		}
	}
	p := newPanel(t, mesh.KindMachine)
	if code, out := p.post("/api/power", body); code != http.StatusOK || !out.OK {
		t.Errorf("the panel's own request: %d %+v", code, out)
	}
	if w := p.do(p.request("GET", "/api/power", "")); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET on an action: %d, want 405", w.Code)
	}
}

func TestACSRFTokenBelongsToItsSession(t *testing.T) {
	a := newPanel(t, mesh.KindMachine)
	first := a.key
	a.signIn() // a second browser
	r := a.action("/api/power", `{"host":"mini","action":"wake"}`)
	r.Header.Set(keyHeader, first)
	if w := a.do(r); w.Code != http.StatusUnauthorized {
		t.Errorf("another session's key: %d, want 401", w.Code)
	}
}

func TestOtherSitesCannotLoadFragmentsOrEmbedPages(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	r := p.request("GET", "/partials/devices", "")
	r.AddCookie(p.cookie)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := p.do(r); w.Code != http.StatusForbidden {
		t.Errorf("cross-site fragment: %d, want 403", w.Code)
	}
	r = p.request("GET", "/devices", "")
	r.AddCookie(p.cookie)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	r.Header.Set("Sec-Fetch-Mode", "no-cors")
	r.Header.Set("Sec-Fetch-Dest", "iframe")
	if w := p.do(r); w.Code != http.StatusForbidden {
		t.Errorf("cross-site embed: %d, want 403", w.Code)
	}
	for _, dest := range []string{"iframe", "frame", "embed", "object", "script", "image", "style"} {
		r = p.request("GET", "/devices", "")
		r.AddCookie(p.cookie)
		r.Header.Set("Sec-Fetch-Site", "same-site")
		r.Header.Set("Sec-Fetch-Dest", dest)
		if w := p.do(r); w.Code != http.StatusForbidden {
			t.Errorf("loaded by another site as %s: %d, want 403", dest, w.Code)
		}
	}
	// Every way a browser opens the panel from outside it is let in: a link from the terminal or
	// a chat, a home-screen icon, an installed app, a service worker passing the visit on.
	for _, h := range [][3]string{
		{"cross-site", "navigate", "document"},
		{"same-site", "navigate", "document"},
		{"cross-site", "same-origin", "document"},
		{"cross-site", "navigate", "empty"},
		{"cross-site", "", ""},
	} {
		r = p.request("GET", "/devices", "")
		r.AddCookie(p.cookie)
		r.Header.Set("Sec-Fetch-Site", h[0])
		if h[1] != "" {
			r.Header.Set("Sec-Fetch-Mode", h[1])
		}
		if h[2] != "" {
			r.Header.Set("Sec-Fetch-Dest", h[2])
		}
		if w := p.do(r); w.Code != http.StatusOK {
			t.Errorf("visit with site=%q mode=%q dest=%q: %d, want 200", h[0], h[1], h[2], w.Code)
		}
	}
}

func TestBodiesAreStrict(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	for _, body := range []string{``, `not json`, `{"host":"mini","action":"wake","extra":1}`, `{"host":"mini","action":"wake"}{"again":1}`,
		`{"host":"mini; rm -rf /","action":"wake"}`, `{"host":"mini","action":"reboot"}`, `{"host":"` + strings.Repeat("a", 9000) + `"}`} {
		if code, out := p.post("/api/power", body); code != http.StatusBadRequest || out.OK {
			t.Errorf("body %.40q: %d %+v, want 400", body, code, out)
		}
	}
}

// --- the dangerous ones ask twice ------------------------------------------------------------

func TestPowerOffNeedsTheName(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	for _, body := range []string{`{"host":"workstation","action":"off"}`, `{"host":"workstation","action":"off","confirm":"server"}`} {
		if code, out := p.post("/api/power", body); code != http.StatusBadRequest || out.OK {
			t.Errorf("%s: %d %+v, want 400", body, code, out)
		}
	}
	if code, out := p.post("/api/power", `{"host":"workstation","action":"off","confirm":"workstation"}`); code != http.StatusOK || !out.OK {
		t.Fatalf("confirmed power off: %d %+v", code, out)
	}
	if code, _ := p.post("/api/power", `{"host":"phone","action":"suspend"}`); code != http.StatusBadRequest {
		t.Errorf("power on a phone: %d, want 400", code)
	}
}

func TestRemoveNeedsTheNameAndSparesThisDevice(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	if code, _ := p.post("/api/remove", `{"name":"tablet","confirm":"tablets"}`); code != http.StatusBadRequest {
		t.Errorf("wrong confirmation: %d, want 400", code)
	}
	if code, _ := p.post("/api/remove", `{"name":"notebook","confirm":"notebook"}`); code != http.StatusBadRequest {
		t.Errorf("removing this device: %d, want 400", code)
	}
	if code, out := p.post("/api/remove", `{"name":"tablet","confirm":"tablet"}`); code != http.StatusOK || !out.OK {
		t.Fatalf("confirmed removal: %d %+v", code, out)
	}
	if strings.Contains(p.get("/partials/devices").Body.String(), `data-fill-name="tablet"`) {
		t.Error("the removed device is still listed")
	}
}

func TestApproveNeedsTheFingerprints(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	if !strings.Contains(p.get("/partials/approvals").Body.String(), "desk") {
		t.Fatal("the waiting device is not shown")
	}
	if code, _ := p.post("/api/approve", `{"name":"desk","client_code":"short","host_code":"`+demo.Code+`"}`); code != http.StatusBadRequest {
		t.Errorf("malformed code: %d, want 400", code)
	}
	if code, _ := p.post("/api/approve", `{"name":"desk","client_code":"`+demo.Code+`"}`); code != http.StatusBadRequest {
		t.Errorf("missing host code: %d, want 400", code)
	}
	if code, out := p.post("/api/approve", `{"name":"desk","client_code":"AAAAAAAAAAAAAAAA","host_code":"`+demo.Code+`"}`); code != http.StatusUnprocessableEntity || out.OK {
		t.Errorf("wrong fingerprint: %d %+v, want 422", code, out)
	}
	if code, out := p.post("/api/approve", `{"name":"desk","client_code":"`+demo.Code+`","host_code":"`+demo.Code+`"}`); code != http.StatusOK || !out.OK {
		t.Fatalf("matching fingerprints: %d %+v", code, out)
	}
	if code, _ := p.post("/api/approve", `{"name":"desk","client_code":"`+demo.Code+`","host_code":"`+demo.Code+`"}`); code != http.StatusBadRequest {
		t.Errorf("approving twice: %d, want 400", code)
	}
}

// --- the rest of the actions -----------------------------------------------------------------

func TestDoorsOnAPhone(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	if body := p.get("/partials/doors").Body.String(); !strings.Contains(body, `data-action="/api/door/open"`) {
		t.Fatalf("a phone does not get the control of its door:\n%s", body)
	}
	if code, _ := p.post("/api/door/open", `{"duration":"9h"}`); code != http.StatusBadRequest {
		t.Errorf("too long: %d, want 400", code)
	}
	if code, out := p.post("/api/door/open", `{"duration":"30m"}`); code != http.StatusOK || !out.OK {
		t.Fatalf("open: %d %+v", code, out)
	}
	body := p.get("/partials/doors").Body.String()
	if !strings.Contains(body, "data-closes-at=") || !strings.Contains(body, `data-action="/api/door/close"`) {
		t.Errorf("an open door shows no countdown or no way to close it:\n%s", body)
	}
	if code, out := p.post("/api/door/close", `{}`); code != http.StatusOK || !out.OK {
		t.Errorf("close: %d %+v", code, out)
	}
}

func TestPortsAndForwards(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	if body := p.get("/partials/ports?host=workstation").Body.String(); !strings.Contains(body, "5173") {
		t.Fatalf("ports of the machine are missing:\n%s", body)
	}
	code, out := p.post("/api/forward", `{"host":"workstation","port":5173}`)
	if code != http.StatusOK || !out.OK {
		t.Fatalf("forward: %d %+v", code, out)
	}
	if url := out.Data.(map[string]any)["url"]; url != "http://localhost:5173" {
		t.Errorf("url = %v", url)
	}
	if body := p.get("/partials/ports?host=workstation").Body.String(); !strings.Contains(body, `href="http://localhost:5173"`) {
		t.Errorf("the forward is not listed:\n%s", body)
	}
	if code, _ := p.post("/api/forward/stop", `{"port":5173}`); code != http.StatusOK {
		t.Errorf("stop: %d", code)
	}
	if code, _ := p.post("/api/forward", `{"host":"workstation","port":"5173"}`); code != http.StatusBadRequest {
		t.Errorf("a port sent as text: %d, want 400", code)
	}
	// A machine that is not in the mesh is never asked about.
	if body := p.get("/partials/ports?host=ghost").Body.String(); strings.Contains(body, "ghost") {
		t.Errorf("an unknown machine was echoed back:\n%s", body)
	}
}

func TestInviteReturnsTheJoinLine(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	for _, body := range []string{`{"name":"Bad Name"}`, `{"name":"hub-2"}`, `{"name":"desk-b"}`, `{"name":"studio","lan":"my lan"}`} {
		if code, _ := p.post("/api/invite", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, code)
		}
	}
	code, out := p.post("/api/invite", `{"name":"studio","lan":"home","watch":false}`)
	if code != http.StatusOK || !out.OK {
		t.Fatalf("invite: %d %+v", code, out)
	}
	if join, _ := out.Data.(map[string]any)["join"].(string); !strings.Contains(join, "studio") {
		t.Errorf("join line = %q", join)
	}
}

func TestLockSignsTheBrowserOut(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	code, out := p.post("/api/lock", `{}`)
	if code != http.StatusOK || out.Data.(map[string]any)["redirect"] != "/signin" {
		t.Fatalf("lock: %d %+v", code, out)
	}
	if w := p.get("/"); w.Code != http.StatusSeeOther {
		t.Errorf("after locking: %d, want a redirect to sign in", w.Code)
	}
}

func TestEveryChangeIsRecorded(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	p.post("/api/power", `{"host":"mini","action":"wake"}`)
	p.post("/api/power", `{"host":"workstation","action":"off","confirm":"nope"}`)
	data, err := os.ReadFile(filepath.Join(p.dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("audit log has %d lines, want 2:\n%s", len(lines), data)
	}
	var ok, refused audit.Entry
	_ = json.Unmarshal([]byte(lines[0]), &ok)
	_ = json.Unmarshal([]byte(lines[1]), &refused)
	if !ok.OK || ok.Action != "power" || ok.Target != "mini wake" {
		t.Errorf("first entry = %+v", ok)
	}
	if refused.OK || refused.Error == "" || refused.Target != "workstation off" {
		t.Errorf("second entry = %+v", refused)
	}
	if info, _ := os.Stat(filepath.Join(p.dir, "audit.log")); info.Mode().Perm() != 0o600 {
		t.Errorf("audit log mode = %04o", info.Mode().Perm())
	}
}

func TestLanguageFollowsTheBrowserThenTheChoice(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	r := p.request("GET", "/", "")
	r.AddCookie(p.cookie)
	r.Header.Set("Accept-Language", "es-PE,es;q=0.9,en;q=0.8")
	if body := p.do(r).Body.String(); !strings.Contains(body, `<html lang="es">`) || !strings.Contains(body, "Flota") {
		t.Error("the page did not come in Spanish")
	}
	if code, _ := p.post("/api/language", `{"lang":"xx"}`); code != http.StatusBadRequest {
		t.Errorf("unknown language: %d, want 400", code)
	}
	w := p.do(p.action("/api/language", `{"lang":"en"}`))
	r = p.request("GET", "/", "")
	r.AddCookie(p.cookie)
	r.AddCookie(w.Result().Cookies()[0])
	r.Header.Set("Accept-Language", "es")
	if body := p.do(r).Body.String(); !strings.Contains(body, `<html lang="en">`) {
		t.Error("the chosen language did not win over the browser's")
	}
}

func TestStaticFiles(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	w := p.get("/static/js/app.js")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
		t.Fatalf("app.js: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	r := p.request("GET", "/static/js/app.js", "")
	r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	if again := p.do(r); again.Code != http.StatusNotModified {
		t.Errorf("unchanged file: %d, want 304", again.Code)
	}
	for _, path := range []string{"/static/", "/static/../templates/layouts/base.html", "/static/js/", "/static/nope.css"} {
		if w := p.get(path); w.Code == http.StatusOK {
			t.Errorf("%s was served", path)
		}
	}
	if w := p.get("/manifest.webmanifest"); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/manifest+json" {
		t.Errorf("manifest: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
}
