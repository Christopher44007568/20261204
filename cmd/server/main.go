// Command server runs the local plugin host backend:
//   - :8080 serves the host UI and the API simulator (host origin)
//   - :8081 serves plugin bundles (separate plugin origin, so the host
//     can strictly validate event.origin per plugin)
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"pluginhost/internal/sim"
	"pluginhost/internal/trace"
)

type server struct {
	sim   *sim.Simulator
	trace *trace.Store
	root  string
}

func main() {
	hostAddr := flag.String("host-addr", ":18090", "host UI + API listen address")
	pluginAddr := flag.String("plugin-addr", ":18092", "plugin origin listen address")
	seed := flag.Int64("seed", 20261204, "deterministic simulator seed")
	version := flag.String("sim-version", "sim/1.0.0", "simulator version tag")
	flag.Parse()

	root, err := os.Getwd()
	if err != nil {
		log.Fatal(err)
	}
	s := &server{
		sim:   sim.New(*seed, *version),
		trace: trace.NewStore(4096),
		root:  root,
	}

	hostMux := http.NewServeMux()
	hostMux.HandleFunc("GET /api/mode", s.handleGetMode)
	hostMux.HandleFunc("POST /api/mode", s.handleSetMode)
	hostMux.HandleFunc("GET /api/data", s.handleData)
	hostMux.HandleFunc("GET /api/replay", s.handleReplay)
	hostMux.HandleFunc("GET /api/plugins", s.handlePlugins)
	hostMux.HandleFunc("POST /api/trace", s.handleTraceAppend)
	hostMux.HandleFunc("GET /api/trace", s.handleTraceList)
	hostMux.Handle("/", http.FileServer(http.Dir(filepath.Join(root, "web"))))

	pluginMux := http.NewServeMux()
	pluginMux.Handle("/", http.FileServer(http.Dir(filepath.Join(root, "plugins"))))

	go func() {
		log.Printf("plugin origin listening on %s", *pluginAddr)
		if err := http.ListenAndServe(*pluginAddr, pluginMux); err != nil {
			log.Fatal(err)
		}
	}()
	log.Printf("host UI + API listening on %s", *hostAddr)
	log.Fatal(http.ListenAndServe(*hostAddr, hostMux))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) handleGetMode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"mode": s.sim.Mode()})
}

func (s *server) handleSetMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode sim.Mode `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	switch body.Mode {
	case sim.ModeHealthy, sim.ModeFailing:
		s.sim.SetMode(body.Mode)
		writeJSON(w, 200, map[string]any{"mode": s.sim.Mode()})
	default:
		writeJSON(w, 400, map[string]string{"error": "mode must be healthy|failing"})
	}
}

func (s *server) handleData(w http.ResponseWriter, r *http.Request) {
	req := sim.Request{
		Object:     r.URL.Query().Get("object"),
		Conditions: r.URL.Query().Get("conditions"),
	}
	status, body := s.sim.Query(req)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// Manifest declares what a plugin is allowed to do. The host enforces it.
type Manifest struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Version        string   `json:"version"`
	Entry          string   `json:"entry"`
	AllowedMessage []string `json:"allowedMessages"`
	Resources      []string `json:"resources"`
	Lifecycle      struct {
		LoadTimeoutMs       int `json:"loadTimeoutMs"`
		HeartbeatIntervalMs int `json:"heartbeatIntervalMs"`
		HeartbeatTimeoutMs  int `json:"heartbeatTimeoutMs"`
	} `json:"lifecycle"`
}

func (s *server) handlePlugins(w http.ResponseWriter, r *http.Request) {
	base := filepath.Join(s.root, "plugins")
	entries, err := os.ReadDir(base)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	var manifests []Manifest
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(base, e.Name(), "plugin.json"))
		if err != nil {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			log.Printf("skip bad manifest %s: %v", e.Name(), err)
			continue
		}
		m.ID = e.Name()
		manifests = append(manifests, m)
	}
	writeJSON(w, 200, map[string]any{"plugins": manifests})
}

func (s *server) handleTraceAppend(w http.ResponseWriter, r *http.Request) {
	var e trace.Event
	if err := json.NewDecoder(r.Body).Decode(&e); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return
	}
	writeJSON(w, 200, s.trace.Append(e))
}

func (s *server) handleTraceList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	instance := r.URL.Query().Get("instance")
	if instance != "" {
		e, ok := s.trace.LastFor(instance)
		if !ok {
			writeJSON(w, 404, map[string]string{"error": "no events for instance"})
			return
		}
		writeJSON(w, 200, e)
		return
	}
	writeJSON(w, 200, map[string]any{"events": s.trace.List(limit)})
}

func (s *server) handleReplay(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.Atoi(r.URL.Query().Get("seq"))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "seq must be an integer"})
		return
	}
	status, body, ok := s.sim.Replay(seq)
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "unknown seq"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
