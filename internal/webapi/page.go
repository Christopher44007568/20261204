package webapi

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed web/index.html web/app.js
var pageFS embed.FS

// RegisterPage serves the single-page result UI and its static assets.
func (h *Handler) RegisterPage(mux *http.ServeMux) {
	webFS, err := fs.Sub(pageFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(webFS)))
	mux.HandleFunc("GET /ui/applications/{id}", h.serveApplicationPage)
}

func (h *Handler) serveApplicationPage(w http.ResponseWriter, r *http.Request) {
	webFS, err := fs.Sub(pageFS, "web")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.ServeFileFS(w, r, webFS, "index.html")
}
