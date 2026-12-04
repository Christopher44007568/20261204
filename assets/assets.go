// Package assets embeds the local test bench web application so the Go
// server binary can be started from any working directory.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:web
var webFS embed.FS

// WebFS returns the embedded web/ subtree rooted at the assets/web directory.
func WebFS() fs.FS {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	return sub
}
