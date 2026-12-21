package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"strings"

	"citytop/internal/domain"
)

// Engine holds parsed templates and fingerprinted static asset URLs.
type Engine struct {
	tpl      *template.Template
	assets   map[string]string
	staticFS fs.FS
}

// New parses every template under web/templates and fingerprints web/static.
func New(assetsFS fs.FS) (*Engine, error) {
	staticFS, err := fs.Sub(assetsFS, "web/static")
	if err != nil {
		return nil, err
	}
	e := &Engine{assets: map[string]string{}, staticFS: staticFS}
	err = fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(staticFS, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		e.assets[p] = "/static/" + p + "?v=" + hex.EncodeToString(sum[:])[:10]
		return nil
	})
	if err != nil {
		return nil, err
	}

	funcs := template.FuncMap{
		"icon":    Icon,
		"idr":     domain.FormatIDR,
		"json":    func(v any) template.JS { b, _ := json.Marshal(v); return template.JS(b) },
		"jsonStr": func(v any) string { b, _ := json.Marshal(v); return string(b) },
		"add":     func(a, b int) int { return a + b },
		"sub":     func(a, b int) int { return a - b },
		"seq": func(from, to int) []int {
			if to < from {
				return nil
			}
			out := make([]int, 0, to-from+1)
			for i := from; i <= to; i++ {
				out = append(out, i)
			}
			return out
		},
		"asset": e.Asset,
		"default": func(def, v string) string {
			if strings.TrimSpace(v) == "" {
				return def
			}
			return v
		},
		"percent": func(part, total int64) float64 {
			if total == 0 {
				return 0
			}
			return float64(part) * 100 / float64(total)
		},
		"printf": fmt.Sprintf,
	}

	tpl := template.New("").Funcs(funcs)
	err = fs.WalkDir(assetsFS, "web/templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := fs.ReadFile(assetsFS, p)
		if err != nil {
			return err
		}
		if _, err := tpl.New(p).Parse(string(b)); err != nil {
			return fmt.Errorf("parse %s: %w", p, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	e.tpl = tpl
	return e, nil
}

// Asset returns the fingerprinted URL of a static file (e.g. "css/site.css").
func (e *Engine) Asset(p string) string {
	if u, ok := e.assets[p]; ok {
		return u
	}
	return "/static/" + p
}

// StaticFS exposes the embedded static filesystem for the /static handler.
func (e *Engine) StaticFS() fs.FS { return e.staticFS }

// Render executes a named template into a buffer first so partial writes never leak.
func (e *Engine) Render(w io.Writer, name string, data any) error {
	b, err := e.Bytes(name, data)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// Bytes renders a named template and returns the bytes (or an error).
func (e *Engine) Bytes(name string, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := e.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", name, err)
	}
	return buf.Bytes(), nil
}

// Has reports whether a named template exists.
func (e *Engine) Has(name string) bool { return e.tpl.Lookup(name) != nil }
