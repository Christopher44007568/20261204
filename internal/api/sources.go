package api

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

type Source struct {
	ID       string   `json:"id"`
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Versions []string `json:"versions"`
}

// SourceHandler 提供来源页面文件，并把 ?version=vx 解析到对应版本文件：
//
//	/sources/handbook/alpha/index.html?version=v2
//	  -> web/pages/handbook/alpha/v2.html
//	/sources/handbook/alpha/index.html（无版本）
//	  -> web/pages/handbook/alpha/index.html
//
// 版本白名单来自 manifest，防止路径穿越；两个同名页面的物理目录
// 不同（alpha/beta），锚点与摘录按来源身份天然隔离。
func (s *Server) SourceHandler(pageFS http.FileSystem) http.HandlerFunc {
	var sources []Source
	_ = json.Unmarshal(s.ManifestBytes, &sources)
	allowed := make(map[string]map[string]string)
	for _, src := range sources {
		dir := strings.TrimSuffix(src.Path, "/index.html")
		physicalDir := strings.TrimPrefix(dir, "/sources")
		versions := map[string]string{}
		for _, v := range src.Versions {
			if v == "v1" {
				versions[v] = path.Clean(physicalDir + "/index.html")
			} else {
				versions[v] = path.Clean(physicalDir + "/" + v + ".html")
			}
		}
		allowed[src.Path] = versions
	}

	return func(w http.ResponseWriter, r *http.Request) {
		// 外层 http.StripPrefix 已去掉 /sources，这里补回逻辑路径用于白名单匹配。
		reqPath := path.Join("/sources", r.URL.Path)
		versions, ok := allowed[reqPath]
		if !ok {
			http.NotFound(w, r)
			return
		}
		version := r.URL.Query().Get("version")
		if version == "" {
			version = "v1"
		}
		target, ok := versions[version]
		if !ok {
			http.Error(w, "未知版本: "+version, http.StatusNotFound)
			return
		}
		serveFile(w, r, pageFS, target)
	}
}

// serveFile 直接从受限文件系统读取并写出文件，
// 不经过 FileServer，避免 index.html 被自动 301 到目录路径。
func serveFile(w http.ResponseWriter, r *http.Request, pageFS http.FileSystem, target string) {
	file, err := pageFS.Open(target)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil || stat.IsDir() {
		http.NotFound(w, r)
		return
	}
	if contentType := mime.TypeByExtension(filepath.Ext(target)); contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, file)
}
