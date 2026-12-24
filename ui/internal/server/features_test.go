package server

import (
	"bytes"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

// --- speed --------------------------------------------------------------------------------

func TestPagesNameFilesABrowserKeepsForGood(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	page := p.get("/").Body.String()
	asset := regexp.MustCompile(`/static/v/[0-9a-f]{16}/js/app\.js`).FindString(page)
	if asset == "" {
		t.Fatalf("the page does not name its script under a fingerprint:\n%.400s", page)
	}
	if strings.Contains(page, `"/static/css/`) || strings.Contains(page, `"/static/js/`) {
		t.Error("the page still names files that are re-checked on every load")
	}
	if cc := p.get(asset).Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("fingerprinted file: Cache-Control %q", cc)
	}
	if cc := p.get("/static/js/app.js").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("plain file: Cache-Control %q, want no-cache", cc)
	}
	if w := p.get("/static/v/0000000000000000/js/app.js"); w.Code == http.StatusOK {
		t.Error("a file was served under another fingerprint")
	}
}

func TestAPageIsDrawnFromWhatIsAlreadyKnown(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	// The first page asks, without waiting, for what the others show.
	p.get("/")
	p.srv.recall.Wait()
	body := p.get("/doors").Body.String()
	if strings.Contains(body, "skeleton--block") || !strings.Contains(body, `data-action="/api/door/open"`) {
		t.Errorf("a page whose answer is known shows a placeholder instead of it:\n%s", body)
	}
	for _, page := range []string{"/settings", "/devices", "/ports"} {
		if body := p.get(page).Body.String(); strings.Contains(body, "skeleton--block") {
			t.Errorf("%s still shows a placeholder", page)
		}
	}
}

func TestAnActionShowsAtOnceAndIsAskedAboutAgain(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	p.get("/partials/doors")
	if code, out := p.post("/api/door/open", `{"duration":"30m"}`); code != http.StatusOK {
		t.Fatalf("open: %d %+v", code, out)
	}
	w := p.get("/partials/doors")
	if !strings.Contains(w.Body.String(), `data-action="/api/door/close"`) {
		t.Error("the door just opened is not shown as open")
	}
	if w.Header().Get(refreshingHeader) == "" {
		t.Error("the page is not told to look again while the door is asked about")
	}
	if w.Header().Get(versionHeader) != "test" {
		t.Errorf("fragment without the panel's version: %q", w.Header().Get(versionHeader))
	}
}

// --- knocks -------------------------------------------------------------------------------

func (p *panel) knocks() string {
	p.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		body := p.get("/partials/knocks").Body.String()
		if strings.Contains(body, "knock__title") || time.Now().After(deadline) {
			return body
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAKnockIsAnsweredWithOneTap(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	if body := p.get("/").Body.String(); !strings.Contains(body, `data-partial="/partials/knocks"`) {
		t.Fatal("a phone's pages do not watch for knocks")
	}
	body := p.knocks()
	if !strings.Contains(body, "workstation") || !strings.Contains(body, `data-action="/api/knock/answer"`) {
		t.Fatalf("the knock is not shown:\n%s", body)
	}
	if code, _ := p.post("/api/knock/answer", `{"from":"../x","accept":true}`); code != http.StatusBadRequest {
		t.Errorf("bad name: %d", code)
	}
	if code, out := p.post("/api/knock/answer", `{"from":"workstation","accept":true}`); code != http.StatusOK || !out.OK {
		t.Fatalf("accept: %d %+v", code, out)
	}
	if body := p.get("/partials/knocks").Body.String(); strings.Contains(body, "knock__title") {
		t.Error("an answered knock is still shown")
	}
	doors := p.get("/partials/doors").Body.String()
	if !strings.Contains(doors, `data-action="/api/door/close"`) || !strings.Contains(doors, "workstation") {
		t.Errorf("the door is not open for the machine that knocked:\n%s", doors)
	}
	if strings.Contains(doors, "notebook") {
		t.Error("the door lets in a machine that did not knock")
	}
	if code, _ := p.post("/api/knock/answer", `{"from":"workstation","accept":true}`); code == http.StatusOK {
		t.Error("a knock was answered twice")
	}
	if log := p.auditLog(); !strings.Contains(log, "knock-answer") || !strings.Contains(log, "workstation yes") {
		t.Errorf("the answer is not in the audit log:\n%s", log)
	}
}

func TestAKnockCanBeTurnedAway(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	p.knocks()
	if code, _ := p.post("/api/knock/answer", `{"from":"workstation","accept":false}`); code != http.StatusOK {
		t.Fatalf("decline: %d", code)
	}
	if doors := p.get("/partials/doors").Body.String(); strings.Contains(doors, `data-action="/api/door/close"`) {
		t.Error("declining opened the door")
	}
}

func TestAMachineKnocksOnlyOnPhones(t *testing.T) {
	p := newPanel(t, mesh.KindMachine)
	if body := p.get("/").Body.String(); strings.Contains(body, `data-partial="/partials/knocks"`) {
		t.Error("a machine has no door: its pages should not watch for knocks")
	}
	if body := p.get("/partials/doors").Body.String(); !strings.Contains(body, `data-open-dialog="dialog-knock"`) {
		t.Errorf("a closed door offers no way to knock:\n%s", body)
	}
	if code, out := p.post("/api/knock", `{"device":"tablet","duration":"20m","reason":"need the photos"}`); code != http.StatusOK || !out.OK {
		t.Fatalf("knock: %d %+v", code, out)
	}
	for _, body := range []string{
		`{"device":"workstation","duration":"20m","reason":""}`,
		`{"device":"tablet","duration":"9h","reason":""}`,
		`{"device":"tablet","duration":"20m","reason":"a\nb"}`,
		`{"device":"tablet","duration":"20m","reason":"` + strings.Repeat("x", 141) + `"}`,
	} {
		if code, _ := p.post("/api/knock", body); code == http.StatusOK {
			t.Errorf("accepted: %s", body)
		}
	}
}

// --- sending files ------------------------------------------------------------------------

type upload struct {
	site, origin string
	cookie       bool
	key          string
	files        map[string]string
	text         string
}

func (p *panel) share(u upload) *httptest.ResponseRecorder {
	p.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if u.key != "" {
		_ = form.WriteField("key", u.key)
	}
	if u.text != "" {
		_ = form.WriteField("url", u.text)
	}
	for name, content := range u.files {
		part, _ := form.CreateFormFile("files", name)
		_, _ = part.Write([]byte(content))
	}
	form.Close()
	r := httptest.NewRequest("POST", "/share", &body)
	r.Host = testHost
	r.Header.Set("Content-Type", form.FormDataContentType())
	if u.site != "" {
		r.Header.Set("Sec-Fetch-Site", u.site)
	}
	if u.origin != "" {
		r.Header.Set("Origin", u.origin)
	}
	if u.cookie {
		r.AddCookie(p.cookie)
	}
	return p.do(r)
}

func (p *panel) outboxFiles() []string {
	found, _ := filepath.Glob(filepath.Join(p.dir, "outbox", "*", "*"))
	return found
}

func TestSharedFilesWaitAndGoToTheChosenMachine(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	// From the system's share sheet: the browser's own navigation, no token to carry.
	w := p.share(upload{site: "none", cookie: true, files: map[string]string{"../../etc/photo one.jpg": "JPEG"}})
	next := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !regexp.MustCompile(`^/send\?id=[0-9a-f]{16}$`).MatchString(next) {
		t.Fatalf("share: %d, Location %q, %s", w.Code, next, w.Body.String())
	}
	files := p.outboxFiles()
	if len(files) != 1 || filepath.Base(files[0]) != "photo_one.jpg" {
		t.Fatalf("staged: %v", files)
	}
	page := p.get(next).Body.String()
	if !strings.Contains(page, "photo_one.jpg") || !strings.Contains(page, `data-action="/api/send"`) || !strings.Contains(page, `data-f-host="workstation"`) {
		t.Fatalf("the send page does not offer the file and the machines:\n%s", page)
	}
	id := strings.TrimPrefix(next, "/send?id=")
	if code, _ := p.post("/api/send", `{"id":"`+id+`","host":"phone"}`); code == http.StatusOK {
		t.Error("files were sent to something that is not a machine")
	}
	if code, _ := p.post("/api/send", `{"id":"`+id+`","host":"mini"}`); code == http.StatusOK {
		t.Error("files were sent to a machine that is off")
	}
	if len(p.outboxFiles()) != 1 {
		t.Fatal("a failed send lost the files")
	}
	code, out := p.post("/api/send", `{"id":"`+id+`","host":"workstation"}`)
	if code != http.StatusOK || !out.OK {
		t.Fatalf("send: %d %+v", code, out)
	}
	if data, _ := out.Data.(map[string]any); !strings.HasPrefix(data["redirect"].(string), "/send?done=workstation") {
		t.Errorf("after sending: %+v", out.Data)
	}
	if left := p.outboxFiles(); len(left) != 0 {
		t.Errorf("sent files were kept: %v", left)
	}
	if code, _ := p.post("/api/send", `{"id":"`+id+`","host":"workstation"}`); code == http.StatusOK {
		t.Error("the same files were sent twice")
	}
}

func TestSharedTextTravelsAsAFile(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	w := p.share(upload{site: "none", cookie: true, text: "https://example.test/article"})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("share: %d", w.Code)
	}
	files := p.outboxFiles()
	if len(files) != 1 || !strings.HasSuffix(files[0], ".txt") {
		t.Fatalf("staged: %v", files)
	}
	if data, _ := os.ReadFile(files[0]); strings.TrimSpace(string(data)) != "https://example.test/article" {
		t.Errorf("content: %q", data)
	}
}

func TestOnlyThePanelAndTheShareSheetCanStageFiles(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	file := map[string]string{"a.txt": "x"}
	refused := []upload{
		{site: "cross-site", origin: "http://evil.test", cookie: true, files: file},
		{site: "same-site", origin: "http://devmesh.localhost:9999", cookie: true, files: file},
		{site: "same-origin", origin: testOrigin, cookie: true, files: file},               // the panel's form, without the token
		{site: "same-origin", origin: testOrigin, cookie: true, key: "wrong", files: file}, // a wrong token
		{site: "same-origin", origin: "http://evil.test", cookie: true, key: p.key, files: file},
		{origin: testOrigin, cookie: true, files: file}, // a client that says nothing about itself, without the token
	}
	for i, u := range refused {
		if w := p.share(u); w.Code != http.StatusForbidden {
			t.Errorf("upload %d: %d, want 403", i, w.Code)
		}
	}
	if w := p.share(upload{site: "none", files: file}); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/signin" {
		t.Errorf("without a session: %d %q", w.Code, w.Header().Get("Location"))
	}
	if left := p.outboxFiles(); len(left) != 0 {
		t.Fatalf("a refused upload left files: %v", left)
	}
	// The panel's own form, as browsers send it: with the origin, or with "null" (the pages'
	// no-referrer policy hides it), always with the token.
	for _, origin := range []string{testOrigin, "null"} {
		if w := p.share(upload{site: "same-origin", origin: origin, cookie: true, key: p.key, files: file}); w.Code != http.StatusSeeOther {
			t.Errorf("the panel's own form (Origin %s): %d", origin, w.Code)
		}
	}
	if w := p.share(upload{origin: "null", cookie: true, key: p.key, files: file}); w.Code != http.StatusForbidden {
		t.Errorf("no word from the browser and no origin: %d, want 403", w.Code)
	}
}

func TestASignInLinkLeadsOnlyToTheSendPage(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	for next, want := range map[string]string{
		"/send?id=0123456789abcdef":      "/send?id=0123456789abcdef",
		"//evil.test":                    "/",
		"https://evil.test":              "/",
		"/send?id=0123456789abcdef&x=1":  "/",
		"/settings":                      "/",
		"/send?id=../../0123456789abcde": "/",
	} {
		token, _ := p.secret.NewLinkToken(time.Now())
		r := p.request("GET", "/auth?t="+token, "")
		q := r.URL.Query()
		q.Set("next", next)
		r.URL.RawQuery = q.Encode()
		if body := p.do(r).Body.String(); !strings.Contains(body, `<meta name="dm-next" content="`+html.EscapeString(want)+`">`) {
			t.Errorf("next=%q does not lead to %s", next, want)
		}
	}
}

// --- updates ------------------------------------------------------------------------------

func TestSettingsShowTheVersionAndNothingToInstall(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	p.get("/partials/settings")
	p.srv.recall.Wait()
	body := p.get("/partials/settings").Body.String()
	if !strings.Contains(body, "devmesh 0.16.0") || strings.Contains(body, `data-action="/api/update"`) {
		t.Errorf("settings of an up-to-date device:\n%s", body)
	}
	if code, _ := p.post("/api/update", `{}`); code == http.StatusOK {
		t.Error("an update was started with nothing newer to install")
	}
}

func (p *panel) auditLog() string {
	data, _ := os.ReadFile(filepath.Join(p.dir, "audit.log"))
	return string(data)
}

func TestUpdatesFromSettings(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	if code, out := p.post("/api/update/check", `{}`); code != http.StatusOK || !strings.Contains(out.Message, "0.16.0") {
		t.Fatalf("check: %d %+v", code, out)
	}
	body := p.get("/partials/settings").Body.String()
	if !strings.Contains(body, `data-action="/api/update/check"`) || !strings.Contains(body, `role="switch" aria-checked="true"`) {
		t.Fatalf("settings offer no check or no switch that is on:\n%s", body)
	}
	if code, _ := p.post("/api/update/auto", `{"on":false}`); code != http.StatusOK {
		t.Fatalf("turn off: %d", code)
	}
	if body := p.get("/partials/settings").Body.String(); !strings.Contains(body, `aria-checked="false"`) || !strings.Contains(body, `data-b-on="1"`) {
		t.Errorf("the switch does not show that automatic updates are off:\n%s", body)
	}
	if code, _ := p.post("/api/update/auto", `{"on":true}`); code != http.StatusOK {
		t.Fatalf("turn on: %d", code)
	}
	if body := p.get("/partials/settings").Body.String(); !strings.Contains(body, `aria-checked="true"`) {
		t.Error("the switch does not come back on")
	}
}

// --- a session is the cookie AND the key -----------------------------------------------------

// Browsers send a cookie to every port of its host, so a program listening on another loopback
// port can get the browser to hand it over. With the cookie alone it must get nothing useful.
func TestACookieAloneIsNotASession(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	for _, path := range []string{"/partials/fleet", "/partials/doors", "/partials/ports", "/partials/devices",
		"/partials/approvals", "/partials/settings", "/partials/knocks"} {
		if w := p.getWithCookieOnly(path); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with the cookie alone: %d, want 401", path, w.Code)
		}
	}
	for _, path := range []string{"/api/forward", "/api/power", "/api/send", "/api/invite", "/api/approve",
		"/api/remove", "/api/door/open", "/api/knock/answer", "/api/update", "/api/update/auto", "/api/lock-all"} {
		r := p.action(path, `{}`)
		r.Header.Del(keyHeader)
		if w := p.do(r); w.Code != http.StatusUnauthorized {
			t.Errorf("%s without the key: %d, want 401", path, w.Code)
		}
	}
	if log := p.auditLog(); log != "" {
		t.Errorf("a change without the key got as far as the audit log:\n%s", log)
	}
}

func TestTheKeyIsNeverWrittenIntoAPage(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	p.srv.recall.Wait()
	for _, path := range []string{"/", "/doors", "/ports", "/devices", "/settings", "/send",
		"/partials/fleet", "/partials/settings", "/partials/devices", "/partials/approvals"} {
		if body := p.get(path).Body.String(); strings.Contains(body, p.key) || strings.Contains(body, "dm-csrf") {
			t.Errorf("%s carries the session's key", path)
		}
	}
	// Each session has its own key, and one session's key does not open another.
	first := p.key
	p.signIn()
	if p.key == first {
		t.Fatal("two sessions share a key")
	}
	r := p.request("GET", "/partials/fleet", "")
	r.AddCookie(p.cookie)
	r.Header.Set(keyHeader, first)
	if w := p.do(r); w.Code != http.StatusUnauthorized {
		t.Errorf("another session's key: %d, want 401", w.Code)
	}
}

func TestOnlyTheShareSheetStagesWithoutTheKey(t *testing.T) {
	p := newPanel(t, mesh.KindPhone)
	file := map[string]string{"a.txt": "x"}
	// A program with the cookie posting as the panel's own form, without the key.
	if w := p.share(upload{site: "same-origin", origin: testOrigin, cookie: true, files: file}); w.Code != http.StatusForbidden {
		t.Errorf("the panel's form without the key: %d, want 403", w.Code)
	}
	// What the share sheet stages is only kept: sending it needs the key.
	w := p.share(upload{site: "none", cookie: true, files: file})
	id := strings.TrimPrefix(w.Header().Get("Location"), "/send?id=")
	r := p.action("/api/send", `{"id":"`+id+`","host":"workstation"}`)
	r.Header.Del(keyHeader)
	if w := p.do(r); w.Code != http.StatusUnauthorized {
		t.Errorf("sending without the key: %d, want 401", w.Code)
	}
	if len(p.outboxFiles()) != 1 {
		t.Error("the staged file is gone")
	}
}
