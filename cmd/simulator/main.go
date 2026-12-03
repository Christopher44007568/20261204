package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DatasetVersion 是某个数据集在特定版本下的结构化数据。
type DatasetVersion struct {
	DatasetID   string   `json:"datasetId"`
	Version     int      `json:"version"`
	Source      string   `json:"source"`
	License     string   `json:"license"`
	Sensitivity string   `json:"sensitivity"`
	Citations   []string `json:"citations"`
	PackageURI  string   `json:"packageUri"`
	PublishedAt string   `json:"publishedAt"`
	Withdrawn   bool     `json:"withdrawn"`
}

// envelope 是模拟器统一响应结构，requestId 保留原请求身份。
type envelope struct {
	RequestID string      `json:"requestId"`
	OK        bool        `json:"ok"`
	Data      interface{} `json:"data,omitempty"`
	Error     string      `json:"error,omitempty"`
}

// store 按 数据集 -> 版本号 保存数据。
type store struct {
	mu   sync.RWMutex
	data map[string]map[int]DatasetVersion
}

func newStore() *store {
	s := &store{data: map[string]map[int]DatasetVersion{}}
	seed := []DatasetVersion{
		{DatasetID: "ds-001", Version: 1, Source: "国家气象观测站", License: "CC-BY-4.0", Sensitivity: "public", Citations: []string{"doi:10.1000/meteo-2020"}, PackageURI: "pkg://ds-001/v1", PublishedAt: "2025-01-15T08:00:00Z"},
		{DatasetID: "ds-001", Version: 2, Source: "国家气象观测站", License: "CC-BY-4.0", Sensitivity: "internal", Citations: []string{"doi:10.1000/meteo-2020", "doi:10.1000/meteo-2021"}, PackageURI: "pkg://ds-001/v2", PublishedAt: "2025-06-01T08:00:00Z"},
		{DatasetID: "ds-002", Version: 1, Source: "城市交通卡口", License: "ODbL-1.0", Sensitivity: "restricted", Citations: []string{"doi:10.2000/traffic-1"}, PackageURI: "pkg://ds-002/v1", PublishedAt: "2025-03-10T08:00:00Z"},
	}
	for _, dv := range seed {
		if s.data[dv.DatasetID] == nil {
			s.data[dv.DatasetID] = map[int]DatasetVersion{}
		}
		s.data[dv.DatasetID][dv.Version] = dv
	}
	return s
}

func (s *store) get(id string, version int) (DatasetVersion, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions, ok := s.data[id]
	if !ok {
		return DatasetVersion{}, false
	}
	dv, ok := versions[version]
	return dv, ok
}

func (s *store) list(id string) ([]DatasetVersion, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions, ok := s.data[id]
	if !ok {
		return nil, false
	}
	out := make([]DatasetVersion, 0, len(versions))
	for _, dv := range versions {
		out = append(out, dv)
	}
	return out, true
}

// requestID 保留原请求身份：优先回显 X-Request-Id，缺失时生成一个。
func requestID(r *http.Request) string {
	if id := strings.TrimSpace(r.Header.Get("X-Request-Id")); id != "" {
		return id
	}
	return "srv-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

func writeJSON(w http.ResponseWriter, status int, env envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-Id", env.RequestID)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

// apiHandler 返回数据集版本查询的 HTTP 处理函数。
func apiHandler(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rid := requestID(r)
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/datasets/"), "/")
		if len(parts) < 2 || parts[1] != "versions" {
			writeJSON(w, http.StatusNotFound, envelope{RequestID: rid, Error: "unknown route"})
			return
		}
		id := parts[0]
		if len(parts) == 2 {
			versions, ok := st.list(id)
			if !ok {
				writeJSON(w, http.StatusNotFound, envelope{RequestID: rid, Error: "dataset not found: " + id})
				return
			}
			writeJSON(w, http.StatusOK, envelope{RequestID: rid, OK: true, Data: versions})
			return
		}
		v, err := strconv.Atoi(parts[2])
		if err != nil {
			writeJSON(w, http.StatusBadRequest, envelope{RequestID: rid, Error: "invalid version: " + parts[2]})
			return
		}
		dv, ok := st.get(id, v)
		if !ok {
			writeJSON(w, http.StatusNotFound, envelope{RequestID: rid, Error: "version not found"})
			return
		}
		writeJSON(w, http.StatusOK, envelope{RequestID: rid, OK: true, Data: dv})
	}
}

func main() {
	st := newStore()
	mux := http.NewServeMux()
	// GET /api/datasets/{id}/versions     版本列表
	// GET /api/datasets/{id}/versions/{v} 按版本号取结构化数据
	mux.Handle("/api/datasets/", apiHandler(st))
	mux.Handle("/", http.FileServer(http.Dir("web")))

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8090"
	}
	log.Printf("数据模拟器 listening on %s (静态目录 ./web)", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
