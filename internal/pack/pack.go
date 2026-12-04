// Package pack models a local content pack: pages, images and attachments
// on disk, plus extraction of the links between them.
package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Kind classifies pack items.
type Kind string

const (
	KindPage       Kind = "page"       // .html / .md
	KindImage      Kind = "image"      // png/jpg/gif/webp/svg
	KindAttachment Kind = "attachment" // everything else (pdf, zip, ...)
)

// Item is a single file in the pack.
type Item struct {
	Path string `json:"path"` // slash-separated path relative to pack root
	Kind Kind   `json:"kind"`
}

// Pack is a read-only view of a content pack directory.
type Pack struct {
	Root  string `json:"root"`
	Items []Item `json:"items"`
}

// Load scans root and classifies every regular file. It never follows
// network references; only the local filesystem is read.
func Load(root string) (*Pack, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("pack: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("pack: %s is not a directory", root)
	}
	p := &Pack{Root: root}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		p.Items = append(p.Items, Item{Path: filepath.ToSlash(rel), Kind: classify(rel)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(p.Items, func(i, j int) bool { return p.Items[i].Path < p.Items[j].Path })
	return p, nil
}

func classify(rel string) Kind {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".html", ".htm", ".md", ".markdown":
		return KindPage
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico":
		return KindImage
	default:
		return KindAttachment
	}
}

// Read returns the content of a pack item.
func (p *Pack) Read(rel string) ([]byte, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if strings.HasPrefix(clean, "..") {
		return nil, fmt.Errorf("pack: path %q escapes root", rel)
	}
	return os.ReadFile(filepath.Join(p.Root, clean))
}

// Pages returns only the page items.
func (p *Pack) Pages() []Item {
	var out []Item
	for _, it := range p.Items {
		if it.Kind == KindPage {
			out = append(out, it)
		}
	}
	return out
}

// Exists reports whether rel is present in the pack.
func (p *Pack) Exists(rel string) bool {
	for _, it := range p.Items {
		if strings.EqualFold(it.Path, rel) {
			return true
		}
	}
	return false
}
