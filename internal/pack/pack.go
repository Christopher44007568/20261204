// Package pack loads an offline HTML content package and resolves every
// logical resource name through the manifest mapping table.
package pack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Page is one manifest-declared document page.
type Page struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Logical string `json:"logical"`
	File    string `json:"file"`
	Order   int    `json:"order"`
	Fixture string `json:"fixture,omitempty"`
}

// ExternalLink is a declared out-of-package link (used by the host UI hints).
type ExternalLink struct {
	Page  string `json:"page"`
	Href  string `json:"href"`
	Label string `json:"label"`
}

// Manifest is the content package mapping descriptor.
type Manifest struct {
	Schema        string            `json:"schema"`
	ID            string            `json:"id"`
	Title         string            `json:"title"`
	Version       string            `json:"version"`
	Description   string            `json:"description"`
	StartPage     string            `json:"startPage"`
	Pages         []Page            `json:"pages"`
	Assets        map[string]string `json:"assets"`
	ExternalLinks []ExternalLink    `json:"externalLinks"`
}

// Target is a resolved mapped resource.
type Target struct {
	Logical string
	Disk    string
	Exists  bool
	IsHTML  bool
	PageID  string
}

// LocalResult is the host-side (manifest derived) reading result.
type LocalResult struct {
	Source     string `json:"source"`
	PageID     string `json:"pageId"`
	Status     string `json:"status"` // available | missing
	Logical    string `json:"logical"`
	MappedFile string `json:"mappedFile"`
	SHA256     string `json:"sha256,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	Reason     string `json:"reason"`
	CheckedAt  string `json:"checkedAt"`
}

// Pack is a loaded content package with lookup indexes.
type Pack struct {
	Dir      string
	Manifest Manifest

	pageByID      map[string]Page
	pageByLogical map[string]Page
	targets       map[string]Target
}

// Load reads pack.json from dir and builds the mapping indexes. A mapped
// target that does not exist on disk is kept (marked Exists=false) so the
// reader can exercise the missing-resource path deterministically.
func Load(dir string) (*Pack, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "pack.json"))
	if err != nil {
		return nil, fmt.Errorf("读取内容包清单 %s: %w", dir, err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("解析 pack.json: %w", err)
	}
	if len(m.Pages) == 0 {
		return nil, fmt.Errorf("pack.json 未声明任何页面")
	}

	p := &Pack{
		Dir:           dir,
		Manifest:      m,
		pageByID:      map[string]Page{},
		pageByLogical: map[string]Page{},
		targets:       map[string]Target{},
	}

	for _, pg := range m.Pages {
		if pg.ID == "" || pg.Logical == "" || pg.File == "" {
			return nil, fmt.Errorf("页面声明不完整: %+v", pg)
		}
		if _, dup := p.pageByID[pg.ID]; dup {
			return nil, fmt.Errorf("页面 ID 重复: %s", pg.ID)
		}
		logical := NormalizeLogical(pg.Logical)
		disk, err := p.safeDiskPath(pg.File)
		if err != nil {
			return nil, fmt.Errorf("页面 %s 映射非法: %w", pg.ID, err)
		}
		pg.Logical = logical
		p.pageByID[pg.ID] = pg
		p.pageByLogical[logical] = pg
		p.targets[logical] = Target{
			Logical: logical, Disk: disk, Exists: fileExists(disk),
			IsHTML: true, PageID: pg.ID,
		}
	}

	for logical, file := range m.Assets {
		key := NormalizeLogical(logical)
		disk, err := p.safeDiskPath(file)
		if err != nil {
			return nil, fmt.Errorf("资源 %s 映射非法: %w", logical, err)
		}
		if _, clash := p.targets[key]; clash {
			return nil, fmt.Errorf("逻辑资源键冲突: %s", key)
		}
		p.targets[key] = Target{
			Logical: key, Disk: disk, Exists: fileExists(disk),
			IsHTML: strings.HasSuffix(strings.ToLower(key), ".html"),
		}
	}

	sort.SliceStable(p.Manifest.Pages, func(i, j int) bool {
		if p.Manifest.Pages[i].Order != p.Manifest.Pages[j].Order {
			return p.Manifest.Pages[i].Order < p.Manifest.Pages[j].Order
		}
		return p.Manifest.Pages[i].ID < p.Manifest.Pages[j].ID
	})
	return p, nil
}

// NormalizeLogical cleans a slash-separated logical package path and rejects
// absolute or parent-traversal forms.
func NormalizeLogical(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Clean("/" + name)
	return strings.TrimPrefix(name, "/")
}

func (p *Pack) safeDiskPath(rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("不允许绝对路径 %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("映射目标越出内容包根目录 %q", rel)
	}
	joined := filepath.Join(p.Dir, clean)
	relToRoot, err := filepath.Rel(p.Dir, joined)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("映射目标越出内容包根目录 %q", rel)
	}
	return joined, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// Page returns a page by id.
func (p *Pack) Page(id string) (Page, bool) { pg, ok := p.pageByID[id]; return pg, ok }

// PageByLogical returns the page mapped to a logical path.
func (p *Pack) PageByLogical(logical string) (Page, bool) {
	pg, ok := p.pageByLogical[NormalizeLogical(logical)]
	return pg, ok
}

// Resolve looks up a logical resource in the mapping allowlist.
func (p *Pack) Resolve(logical string) (Target, bool) {
	t, ok := p.targets[NormalizeLogical(logical)]
	return t, ok
}

// OrderedPages returns pages in manifest order.
func (p *Pack) OrderedPages() []Page { return p.Manifest.Pages }

// LocalVerdict builds the deterministic first result derived from the mapping.
func (p *Pack) LocalVerdict(pageID string) (LocalResult, error) {
	pg, ok := p.Page(pageID)
	if !ok {
		return LocalResult{}, fmt.Errorf("未知页面 %q", pageID)
	}
	t := p.targets[pg.Logical]
	res := LocalResult{
		Source:     "local-mapping",
		PageID:     pageID,
		Logical:    pg.Logical,
		MappedFile: pg.File,
		CheckedAt:  time.Now().UTC().Format(rfc3339MilliLayout),
	}
	if !t.Exists {
		res.Status = "missing"
		res.Reason = fmt.Sprintf("映射命中逻辑资源 %s，但目标文件不存在：%s", pg.Logical, pg.File)
		return res, nil
	}
	raw, err := os.ReadFile(t.Disk)
	if err != nil {
		res.Status = "missing"
		res.Reason = fmt.Sprintf("映射目标读取失败：%v", err)
		return res, nil
	}
	sum := sha256.Sum256(raw)
	res.Status = "available"
	res.Bytes = int64(len(raw))
	res.SHA256 = hex.EncodeToString(sum[:])[:16] + "…"
	res.Reason = fmt.Sprintf("映射命中：%s → %s（%d 字节，sha256:%s）", pg.Logical, pg.File, len(raw), res.SHA256)
	return res, nil
}

// rfc3339MilliLayout is the millisecond-precision RFC3339 layout used for
// result timestamps (the stdlib only ships RFC3339 and RFC3339Nano).
const rfc3339MilliLayout = "2006-01-02T15:04:05.000Z07:00"

// PublicPage is the host-facing page descriptor.
type PublicPage struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Logical string `json:"logical"`
	Order   int    `json:"order"`
	Fixture string `json:"fixture,omitempty"`
}

// PublicManifest is the manifest subset shipped to the host UI.
type PublicManifest struct {
	Schema        string         `json:"schema"`
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Version       string         `json:"version"`
	Description   string         `json:"description"`
	StartPage     string         `json:"startPage"`
	Pages         []PublicPage   `json:"pages"`
	Assets        []string       `json:"assets"`
	ExternalLinks []ExternalLink `json:"externalLinks"`
}

// Public returns the host-safe manifest view.
func (p *Pack) Public() PublicManifest {
	out := PublicManifest{
		Schema: p.Manifest.Schema, ID: p.Manifest.ID, Title: p.Manifest.Title,
		Version: p.Manifest.Version, Description: p.Manifest.Description,
		StartPage: p.Manifest.StartPage, ExternalLinks: p.Manifest.ExternalLinks,
	}
	for _, pg := range p.OrderedPages() {
		out.Pages = append(out.Pages, PublicPage{ID: pg.ID, Title: pg.Title, Logical: pg.Logical, Order: pg.Order, Fixture: pg.Fixture})
	}
	for key := range p.Manifest.Assets {
		out.Assets = append(out.Assets, key)
	}
	sort.Strings(out.Assets)
	return out
}
