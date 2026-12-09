// Package i18n holds the panel's words. Every sentence a person reads comes from a catalog in
// locales/ (one JSON file per language); English is the reference and fills any gap.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed locales/*.json
var files embed.FS

// Fallback is the language every key exists in.
const Fallback = "en"

// Bundle is every catalog, by language.
type Bundle struct {
	catalogs map[string]map[string]string
}

// Load reads the embedded catalogs.
func Load() (*Bundle, error) {
	entries, err := files.ReadDir("locales")
	if err != nil {
		return nil, err
	}
	b := &Bundle{catalogs: map[string]map[string]string{}}
	for _, e := range entries {
		data, err := files.ReadFile("locales/" + e.Name())
		if err != nil {
			return nil, err
		}
		cat := map[string]string{}
		if err := json.Unmarshal(data, &cat); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		b.catalogs[strings.TrimSuffix(e.Name(), ".json")] = cat
	}
	if b.catalogs[Fallback] == nil {
		return nil, fmt.Errorf("the %s catalog is missing", Fallback)
	}
	return b, nil
}

// Languages lists the available languages, the fallback first.
func (b *Bundle) Languages() []string {
	out := []string{Fallback}
	var rest []string
	for l := range b.catalogs {
		if l != Fallback {
			rest = append(rest, l)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// Has reports whether lang has a catalog.
func (b *Bundle) Has(lang string) bool { return b.catalogs[lang] != nil }

// Keys returns the keys of one catalog (tests).
func (b *Bundle) Keys(lang string) []string {
	var out []string
	for k := range b.catalogs[lang] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Pick returns the first of the candidates that is an available language. A candidate may be a
// locale ("es_PE.UTF-8") or an Accept-Language header ("es-PE,es;q=0.9,en;q=0.8").
func (b *Bundle) Pick(candidates ...string) string {
	for _, c := range candidates {
		for _, part := range strings.Split(c, ",") {
			tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
			if len(tag) >= 2 && b.Has(tag[:2]) && (len(tag) == 2 || tag[2] == '-' || tag[2] == '_' || tag[2] == '.') {
				return tag[:2]
			}
		}
	}
	return Fallback
}

// T returns the sentence for key in lang, with args put in its %s places. An unknown key comes
// back as the key itself, so a missing sentence is visible instead of empty.
func (b *Bundle) T(lang, key string, args ...any) string {
	text, ok := b.catalogs[lang][key]
	if !ok {
		if text, ok = b.catalogs[Fallback][key]; !ok {
			return key
		}
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}
