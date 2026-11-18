// Package ui serves the TYSON//OS page: static files embedded from app/.
// It is read-only; the CSP keeps the page from reaching any other host.
package ui

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed app
var appFS embed.FS

// The host's mime tables may lack these; the page needs them exact under nosniff.
func init() {
	mime.AddExtensionType(".woff2", "font/woff2")
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
}

const csp = "default-src 'self'; img-src 'self' data:; connect-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"script-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'"

// Handler serves app/index.html at prefix (with or without its trailing
// slash) and app/** at prefix+"static/". prefix is like "/os/".
func Handler(prefix string) http.Handler {
	base := strings.TrimSuffix(prefix, "/")
	static := base + "/static/"
	sub, err := fs.Sub(appFS, "app")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		switch {
		case r.URL.Path == "/favicon.ico":
			r = r.Clone(r.Context())
			r.URL.Path = "/favicon.svg"
		case r.URL.Path == base || r.URL.Path == base+"/":
			r = r.Clone(r.Context())
			r.URL.Path = "/index.html"
		case strings.HasPrefix(r.URL.Path, static):
			p := path.Clean("/" + strings.TrimPrefix(r.URL.Path, static))
			if strings.HasSuffix(p, ".test.mjs") {
				http.NotFound(w, r)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path = p
		default:
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-cache")
		if r.URL.Path == "/index.html" {
			// FileServer redirects /index.html to ./; serve the bytes directly.
			b, _ := fs.ReadFile(sub, "index.html")
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write(b)
			return
		}
		if r.URL.Path == "/favicon.svg" {
			b, _ := fs.ReadFile(sub, "favicon.svg")
			h.Set("Content-Type", "image/svg+xml")
			w.Write(b)
			return
		}
		files.ServeHTTP(w, r)
	})
}
