package server

import (
	"bytes"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/chsotelo/devmesh/ui/web"
)

// templates holds one parsed set per page (the shared pieces plus that page), and the shared
// set alone for fragments.
type templates struct {
	shared *template.Template
	pages  map[string]*template.Template
}

func loadTemplates(asset func(string) string) (*templates, error) {
	root, err := fs.Sub(web.FS, "templates")
	if err != nil {
		return nil, err
	}
	shared, err := template.New("shared").Funcs(template.FuncMap{"asset": asset}).ParseFS(root, "layouts/*.html", "partials/*.html", "fragments/*.html", "dialogs/*.html")
	if err != nil {
		return nil, err
	}
	t := &templates{shared: shared, pages: map[string]*template.Template{}}
	pages, err := fs.Glob(root, "pages/*.html")
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		clone, err := shared.Clone()
		if err != nil {
			return nil, err
		}
		if _, err := clone.ParseFS(root, p); err != nil {
			return nil, err
		}
		t.pages[strings.TrimSuffix(path.Base(p), ".html")] = clone
	}
	return t, nil
}

// render writes a template to w, or a 500 when it fails half way (nothing partial is sent).
func (s *Server) render(w http.ResponseWriter, status int, t *template.Template, name string, data any) {
	var buf bytes.Buffer
	if t == nil {
		s.log.Printf("render %s: no such page", name)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		s.log.Printf("render %s: %v", name, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// renderPage writes a full page: the layout named in the page's file around its content.
func (s *Server) renderPage(w http.ResponseWriter, status int, page, layout string, data any) {
	s.render(w, status, s.tmpl.pages[page], layout, data)
}

// renderFragment writes one refreshable part of a page.
func (s *Server) renderFragment(w http.ResponseWriter, name string, data any) {
	// A page left open across an update sees the version change and loads itself again.
	w.Header().Set(versionHeader, s.version)
	s.render(w, http.StatusOK, s.tmpl.shared, name, data)
}
