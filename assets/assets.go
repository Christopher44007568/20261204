// Package assets embeds the browser-facing gallery application.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed web
var embedded embed.FS

// Web returns the web asset tree rooted at the site root.
func Web() fs.FS {
	sub, err := fs.Sub(embedded, "web")
	if err != nil {
		panic("assets: prepare embedded web tree: " + err.Error())
	}
	return sub
}
