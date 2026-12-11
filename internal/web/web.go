// Package web serves the pages and files of alexa.muslimsalat.com besides the two skill endpoints: a home page,
// the privacy policy and terms the skill stores link to, the adhan clips and the skill icons.
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed static pages
var files embed.FS

var pages = template.Must(template.ParseFS(files, "pages/*.html"))

// Handler serves /, /privacy, /terms and /static/… (including /audio/… for the adhan).
func Handler() http.Handler {
	static, _ := fs.Sub(files, "static")
	fileServer := http.FileServer(http.FS(static))
	mux := http.NewServeMux()
	mux.Handle("/static/", http.StripPrefix("/static/", cache(fileServer)))
	mux.Handle("/audio/", http.StripPrefix("/", cache(fileServer))) // the adhan clips the skill plays in speech
	for path, page := range map[string]string{"/": "home.html", "/privacy": "privacy.html", "/terms": "terms.html"} {
		page := page
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if path == "/" && r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=3600")
			_ = pages.ExecuteTemplate(w, page, nil)
		})
	}
	return mux
}

func cache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".mp3") {
			w.Header().Set("Content-Type", "audio/mpeg")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		h.ServeHTTP(w, r)
	})
}
