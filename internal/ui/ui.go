// Package ui serves the TYSON//OS page: static files embedded from app/.
// It is read-only; the CSP keeps the page from reaching any other host.
package ui

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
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

// Handler serves app/index.html at "/", app/** at "/static/" and the
// favicon. It also redirects the old page's links: /?loop=<id> and /?view=log
// go to the matching hash route, /os and /os/ to "/".
func Handler() http.Handler {
	sub, err := fs.Sub(appFS, "app")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		switch {
		case r.URL.Path == "/os" || r.URL.Path == "/os/":
			http.Redirect(w, r, "/", http.StatusFound)
			return
		case r.URL.Path == "/favicon.ico":
			r = r.Clone(r.Context())
			r.URL.Path = "/favicon.svg"
		case r.URL.Path == "/":
			q := r.URL.Query()
			if id := q.Get("loop"); id != "" {
				http.Redirect(w, r, "/#/loops/"+url.PathEscape(id), http.StatusFound)
				return
			}
			if q.Get("view") == "log" {
				http.Redirect(w, r, "/#/log", http.StatusFound)
				return
			}
			r = r.Clone(r.Context())
			r.URL.Path = "/index.html"
		case strings.HasPrefix(r.URL.Path, "/static/"):
			p := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/static/"))
			if strings.HasSuffix(p, ".test.mjs") {
				http.NotFound(w, r)
				return
			}
			if fi, err := fs.Stat(sub, strings.TrimPrefix(p, "/")); p == "/" || (err == nil && fi.IsDir()) {
				http.NotFound(w, r) // no directory listings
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
