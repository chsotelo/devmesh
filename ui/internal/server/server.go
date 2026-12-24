// Package server is the panel's HTTP side: pages, the fragments they refresh, and the actions
// behind every button. It talks to the mesh only through mesh.Backend.
package server

import (
	"log"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/audit"
	"github.com/chsotelo/devmesh/ui/internal/auth"
	"github.com/chsotelo/devmesh/ui/internal/config"
	"github.com/chsotelo/devmesh/ui/internal/fleet"
	"github.com/chsotelo/devmesh/ui/internal/i18n"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/internal/outbox"
	"github.com/chsotelo/devmesh/ui/internal/recall"
)

// Options is what a Server is built from.
type Options struct {
	Backend  mesh.Backend
	Secret   auth.Secret
	Sessions *auth.Sessions
	Audit    *audit.Log
	Port     int
	Demo     bool
	Version  string
	StateDir string // where the panel keeps its own files (the record of its last update)
	Lang     string // language of the device (its locale), used until the browser says otherwise
	Now      func() time.Time
	Log      *log.Logger
}

// Server holds everything a request needs.
type Server struct {
	backend  mesh.Backend
	fleet    *fleet.Service
	recall   *recall.Cache
	knocks   knockWatch
	outbox   *outbox.Box
	sessions *auth.Sessions
	links    *auth.Links
	audit    *audit.Log
	words    *i18n.Bundle
	tmpl     *templates
	static   *staticFiles

	signIns *auth.Limiter // attempts to use a link
	changes *auth.Limiter // actions

	origins  map[string]bool // the only Host headers answered
	cookie   string
	demo     bool
	version  string
	stateDir string
	lang     string
	current  atomic.Value // language of the last signed-in request, for dm's own sentences
	now      func() time.Time
	log      *log.Logger
}

// New builds a Server.
func New(o Options) (*Server, error) {
	words, err := i18n.Load()
	if err != nil {
		return nil, err
	}
	static, err := loadStatic()
	if err != nil {
		return nil, err
	}
	tmpl, err := loadTemplates(static.asset)
	if err != nil {
		return nil, err
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = log.Default()
	}
	box, err := outbox.Open(o.StateDir)
	if err != nil {
		return nil, err
	}
	port := strconv.Itoa(o.Port)
	s := &Server{
		backend:  o.Backend,
		fleet:    fleet.New(o.Backend),
		recall:   recall.New(),
		outbox:   box,
		sessions: o.Sessions,
		links:    auth.NewLinks(o.Secret),
		audit:    o.Audit,
		words:    words,
		tmpl:     tmpl,
		static:   static,
		signIns:  auth.NewLimiter(10, time.Minute),
		changes:  auth.NewLimiter(90, time.Minute),
		// Loopback by number, by its plain name and by the friendly one. Anything else in Host
		// is another site pointing its own name at this device.
		origins: map[string]bool{
			"127.0.0.1:" + port: true, "[::1]:" + port: true,
			"localhost:" + port: true, config.FriendlyHost + ":" + port: true,
		},
		// Cookies ignore the port: the name keeps two panels on one device apart.
		cookie:   "dmui_" + port,
		demo:     o.Demo,
		version:  o.Version,
		stateDir: o.StateDir,
		lang:     words.Pick(o.Lang),
		now:      o.Now,
		log:      o.Log,
	}
	s.current.Store(s.lang)
	return s, nil
}

// Language is the language the user reads the panel in right now.
func (s *Server) Language() string { return s.current.Load().(string) }

// Fleet exposes the device cache (tests).
func (s *Server) Fleet() *fleet.Service { return s.fleet }

// Handler returns the panel's routes behind its protections.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /static/", http.StripPrefix("/static/", s.static))
	mux.HandleFunc("GET /manifest.webmanifest", s.static.file("manifest.webmanifest"))
	mux.HandleFunc("GET /sw.js", s.static.file("js/sw.js"))

	mux.HandleFunc("GET /signin", s.signInPage)
	mux.HandleFunc("GET /auth", s.signIn)

	mux.Handle("GET /{$}", s.page(s.fleetPage))
	mux.Handle("GET /doors", s.page(s.doorsPage))
	mux.Handle("GET /ports", s.page(s.portsPage))
	mux.Handle("GET /devices", s.page(s.devicesPage))
	mux.Handle("GET /settings", s.page(s.settingsPage))
	mux.Handle("GET /send", s.page(s.sendPage))
	mux.HandleFunc("POST /share", s.share)

	mux.Handle("GET /partials/fleet", s.partial(s.fleetPartial))
	mux.Handle("GET /partials/doors", s.partial(s.doorsPartial))
	mux.Handle("GET /partials/ports", s.partial(s.portsPartial))
	mux.Handle("GET /partials/devices", s.partial(s.devicesPartial))
	mux.Handle("GET /partials/approvals", s.partial(s.approvalsPartial))
	mux.Handle("GET /partials/settings", s.partial(s.settingsPartial))
	mux.Handle("GET /partials/knocks", s.partial(s.knocksPartial))

	mux.Handle("POST /api/power", s.action("power", s.apiPower))
	mux.Handle("POST /api/door/open", s.action("door-open", s.apiDoorOpen))
	mux.Handle("POST /api/door/close", s.action("door-close", s.apiDoorClose))
	mux.Handle("POST /api/knock", s.action("knock", s.apiKnock))
	mux.Handle("POST /api/knock/answer", s.action("knock-answer", s.apiKnockAnswer))
	mux.Handle("POST /api/forward", s.action("forward", s.apiForward))
	mux.Handle("POST /api/forward/stop", s.action("forward-stop", s.apiForwardStop))
	mux.Handle("POST /api/invite", s.action("invite", s.apiInvite))
	mux.Handle("POST /api/approve", s.action("approve", s.apiApprove))
	mux.Handle("POST /api/remove", s.action("remove", s.apiRemove))
	mux.Handle("POST /api/refresh", s.action("refresh", s.apiRefresh))
	mux.Handle("POST /api/notify", s.action("notify", s.apiNotify))
	mux.Handle("POST /api/update", s.action("update", s.apiUpdate))
	mux.Handle("POST /api/update/check", s.action("update-check", s.apiUpdateCheck))
	mux.Handle("POST /api/update/auto", s.action("update-auto", s.apiUpdateAuto))
	mux.Handle("POST /api/send", s.action("send", s.apiSend))
	mux.Handle("POST /api/send/drop", s.action("send-drop", s.apiSendDrop))
	mux.Handle("POST /api/language", s.action("language", s.apiLanguage))
	mux.Handle("POST /api/lock", s.action("lock", s.apiLock))
	mux.Handle("POST /api/lock-all", s.action("lock-all", s.apiLockAll))

	return s.recovered(s.protected(mux))
}
