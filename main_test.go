package main

import (
	"io/fs"
	"testing"
)

func TestEmbeddedWebAssets(t *testing.T) {
	for _, name := range []string{"web/index.html", "web/app.js", "web/plugin.html", "web/plugin.js", "web/styles.css"} {
		f, err := webAssets.Open(name)
		if err != nil {
			t.Fatalf("embedded asset %s missing: %v", name, err)
		}
		info, err := f.Stat()
		if err != nil || info.Size() == 0 {
			t.Fatalf("asset %s empty or unreadable: %v", name, err)
		}
		_ = f.Close()
	}
	sub, err := fs.Sub(webAssets, "web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(sub, "plugin.html"); err != nil {
		t.Fatalf("web sub FS missing plugin.html: %v", err)
	}
}
