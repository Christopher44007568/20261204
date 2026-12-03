package gallery

import (
	"net/http"
	"strings"

	"isolated-gallery/assets"
)

func (a *App) staticRoutes() {
	files := http.FileServer(http.FS(assets.Web()))
	a.mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, ".html") || path == "/" {
			w.Header().Set("Cache-Control", "no-store")
		}
		if !strings.HasPrefix(path, "/plugins/") && !strings.HasPrefix(path, "/sdk/") {
			w.Header().Set("Content-Security-Policy",
				"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
					"img-src 'self' data:; connect-src 'self'; frame-src 'self'")
		}
		files.ServeHTTP(w, r)
	}))
}
