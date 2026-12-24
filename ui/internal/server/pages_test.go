package server

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/chsotelo/devmesh/ui/internal/i18n"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
	"github.com/chsotelo/devmesh/ui/web"
)

var allPaths = []string{
	"/", "/doors", "/ports", "/ports?host=workstation", "/devices", "/settings",
	"/partials/fleet", "/partials/doors", "/partials/ports", "/partials/ports?host=workstation",
	"/partials/devices", "/partials/approvals", "/partials/settings",
}

// A sentence that is missing from the catalog shows up as its key: "fleet.title".
var rawKey = regexp.MustCompile(`>\s*[a-z]+(\.[a-z_0-9-]+)+\s*<`)

func TestEveryPageRendersOnEveryKindOfDeviceInEveryLanguage(t *testing.T) {
	for _, kind := range []string{mesh.KindMachine, mesh.KindPhone} {
		p := newPanel(t, kind)
		p.get("/") // start asking the mesh
		p.srv.Fleet().Wait()
		for _, lang := range []string{"en", "es"} {
			for _, path := range allPaths {
				r := p.request("GET", path, "")
				r.AddCookie(p.cookie)
				r.Header.Set(keyHeader, p.key)
				r.Header.Set("Accept-Language", lang)
				w := p.do(r)
				body := w.Body.String()
				if w.Code != http.StatusOK {
					t.Errorf("%s %s %s: %d %s", kind, lang, path, w.Code, body)
					continue
				}
				// Host names and addresses legitimately look like keys; sentences do not.
				for _, m := range rawKey.FindAllString(body, -1) {
					word := strings.Trim(m, "<> \n\t")
					if !strings.Contains(word, "example") && !regexp.MustCompile(`^[0-9.]+$`).MatchString(word) {
						t.Errorf("%s %s %s: untranslated %q", kind, lang, path, word)
					}
				}
			}
		}
	}
}

func templateFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(web.FS, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(web.FS, path)
		out[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The Content-Security-Policy forbids inline code and styles; the templates must not rely on
// them, or the page would break silently in the browser.
func TestTemplatesHoldNoInlineCodeOrStyle(t *testing.T) {
	inline := []*regexp.Regexp{
		regexp.MustCompile(`(?i)<script(\s[^>]*)?>\s*[^<\s]`), // a script with a body
		regexp.MustCompile(`(?i)<style[\s>]`),
		regexp.MustCompile(`(?i)\sstyle\s*=`),
		regexp.MustCompile(`(?i)\son[a-z]+\s*=`), // onclick= and friends
		regexp.MustCompile(`(?i)javascript:`),
		regexp.MustCompile(`(?i)(src|href)\s*=\s*"https?://`), // nothing is loaded from elsewhere
	}
	for path, text := range templateFiles(t) {
		for _, re := range inline {
			if m := re.FindString(text); m != "" {
				t.Errorf("%s: %q is not allowed in a template", path, m)
			}
		}
	}
}

var usedKey = regexp.MustCompile(`\.T "([a-z0-9_.-]+)"`)

func TestEverySentenceExistsInEveryLanguage(t *testing.T) {
	words, err := i18n.Load()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, k := range words.Keys("en") {
		have[k] = true
	}
	for path, text := range templateFiles(t) {
		for _, m := range usedKey.FindAllStringSubmatch(text, -1) {
			if !have[m[1]] {
				t.Errorf("%s uses %q, which the English catalog lacks", path, m[1])
			}
		}
	}
	for _, lang := range words.Languages() {
		keys := map[string]bool{}
		for _, k := range words.Keys(lang) {
			keys[k] = true
			if !have[k] {
				t.Errorf("%s has %q, which English lacks", lang, k)
			}
		}
		for k := range have {
			if !keys[k] {
				t.Errorf("%s lacks %q", lang, k)
			}
			if strings.Count(words.T("en", k), "%") != strings.Count(words.T(lang, k), "%") {
				t.Errorf("%s: %q has different placeholders than English", lang, k)
			}
		}
	}
}

func TestColours(t *testing.T) {
	for index, want := range map[int]string{-1: "", 256: "", 16: "#000000", 24: "#005f87", 231: "#ffffff", 232: "#080808", 255: "#eeeeee"} {
		if got := colour(index); got != want {
			t.Errorf("colour(%d) = %q, want %q", index, got, want)
		}
	}
}
