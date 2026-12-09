package server

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/chsotelo/devmesh/ui/web"
)

type staticFile struct {
	data  []byte
	ctype string
	etag  string
}

// staticFiles serves the embedded files. They are read once. Pages name them under a path that
// holds a fingerprint of all of them ("/static/v/<version>/css/base.css"), so a browser keeps
// them for good and never asks again until a new panel changes the fingerprint. The plain path
// still answers, with an ETag that is re-checked on every load.
type staticFiles struct {
	files   map[string]staticFile
	version string
}

const versionedPrefix = "v/"

var contentTypes = map[string]string{
	".css":         "text/css; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".webmanifest": "application/manifest+json",
	".json":        "application/json",
}

func loadStatic() (*staticFiles, error) {
	root, err := fs.Sub(web.FS, "static")
	if err != nil {
		return nil, err
	}
	s := &staticFiles{files: map[string]staticFile{}}
	all := sha256.New()
	err = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		ctype := contentTypes[path.Ext(p)]
		if ctype == "" {
			ctype = mime.TypeByExtension(path.Ext(p))
		}
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		sum := sha256.Sum256(data)
		s.files[p] = staticFile{data: data, ctype: ctype, etag: `"` + hex.EncodeToString(sum[:12]) + `"`}
		// WalkDir visits in lexical order, so the fingerprint does not depend on the run.
		all.Write([]byte(p))
		all.Write(sum[:])
		return nil
	})
	s.version = hex.EncodeToString(all.Sum(nil)[:8])
	return s, err
}

// asset is the address of a static file that a browser may keep for good.
func (s *staticFiles) asset(name string) string {
	return "/static/" + versionedPrefix + s.version + "/" + name
}

func (s *staticFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if rest, ok := strings.CutPrefix(name, versionedPrefix+s.version+"/"); ok {
		s.serve(w, r, rest, true)
		return
	}
	s.serve(w, r, name, false)
}

// file serves one named file at a path of its own (the manifest, the service worker).
func (s *staticFiles) file(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, name, false) }
}

// serve writes one file. keep says its address changes whenever any file does, so the browser
// may hold on to it; otherwise the browser re-checks it on every load.
func (s *staticFiles) serve(w http.ResponseWriter, r *http.Request, name string, keep bool) {
	f, ok := s.files[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.ctype)
	h.Set("ETag", f.etag)
	if keep {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == f.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(f.data)
}
