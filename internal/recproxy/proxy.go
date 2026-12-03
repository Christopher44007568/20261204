package recproxy

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"
)

// ReplayHeader marks proxied requests that originate from a replay.
const ReplayHeader = "X-Fund-Replay"

// SourceInfo captures where a request came from for later replay.
type SourceInfo struct {
	ClientIP     string            `json:"client_ip"`
	UserAgent    string            `json:"user_agent"`
	Referer      string            `json:"referer"`
	Origin       string            `json:"origin"`
	Headers      map[string]string `json:"headers"`
	ReceivedAt   time.Time         `json:"received_at"`
	ReplayedFrom string            `json:"replayed_from,omitempty"`
}

// RecordedRequest is one proxied request stored for replay.
type RecordedRequest struct {
	ID            string            `json:"id"`
	Method        string            `json:"method"`
	UpstreamPath  string            `json:"upstream_path"`
	Query         string            `json:"query"`
	Headers       map[string]string `json:"headers"`
	BodyHash      string            `json:"body_hash"`
	Body          []byte            `json:"body"`
	Source        SourceInfo        `json:"source"`
	UpstreamURL   string            `json:"upstream_url"`
	ResponseCode  int               `json:"response_code,omitempty"`
	ResponseError string            `json:"response_error,omitempty"`
	RecordedAt    time.Time         `json:"recorded_at"`
}

// ReplayEvent records one replay attempt.
type ReplayEvent struct {
	RecordID     string    `json:"record_id"`
	ReplayedAt   time.Time `json:"replayed_at"`
	ResponseCode int       `json:"response_code"`
	Error        string    `json:"error,omitempty"`
}

// Recorder stores request records and replay events.
type Recorder struct {
	mu      sync.Mutex
	records map[string]RecordedRequest
	order   []string
	replays []ReplayEvent
	sink    *JSONLSink
}

// NewRecorder constructs an in-memory recorder, optionally backed by a sink.
func NewRecorder(sink *JSONLSink) *Recorder {
	return &Recorder{
		records: map[string]RecordedRequest{},
		sink:    sink,
	}
}

// Save stores a recorded request and appends it to the JSONL sink.
func (r *Recorder) Save(rec RecordedRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.records[rec.ID]; !exists {
		r.order = append(r.order, rec.ID)
	}
	r.records[rec.ID] = rec
	if r.sink != nil {
		return r.sink.Append("request", rec)
	}
	return nil
}

// Get returns one recorded request.
func (r *Recorder) Get(id string) (RecordedRequest, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[id]
	return rec, ok
}

// List returns recorded requests in arrival order.
func (r *Recorder) List() []RecordedRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecordedRequest, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.records[id])
	}
	return out
}

// LogReplay stores a replay event in memory and in the sink.
func (r *Recorder) LogReplay(ev ReplayEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.replays = append(r.replays, ev)
	if r.sink != nil {
		return r.sink.Append("replay", ev)
	}
	return nil
}

// Replays returns all replay events.
func (r *Recorder) Replays() []ReplayEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ReplayEvent, len(r.replays))
	copy(out, r.replays)
	return out
}

// Proxy forwards requests to an upstream while recording request sources.
type Proxy struct {
	upstream *url.URL
	recorder *Recorder
	client   *http.Client
	now      func() time.Time
}

// NewProxy constructs a recording reverse proxy.
func NewProxy(upstream *url.URL, recorder *Recorder) *Proxy {
	return &Proxy{
		upstream: upstream,
		recorder: recorder,
		client:   &http.Client{Timeout: 10 * time.Second},
		now:      time.Now,
	}
}

// ServeHTTP records the request source, forwards it, and returns upstream's
// response body verbatim.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	now := p.now().UTC()
	rec := RecordedRequest{
		ID:           newID(now, body, r.RequestURI),
		Method:       r.Method,
		UpstreamPath: r.URL.Path,
		Query:        r.URL.RawQuery,
		Headers:      flattenHeaders(r.Header),
		Body:         body,
		BodyHash:     hashBytes(body),
		Source: SourceInfo{
			ClientIP:   r.RemoteAddr,
			UserAgent:  r.UserAgent(),
			Referer:    r.Referer(),
			Origin:     r.Header.Get("Origin"),
			Headers:    flattenHeaders(r.Header),
			ReceivedAt: now,
		},
		UpstreamURL: p.upstream.String(),
		RecordedAt:  now,
	}

	upReq, err := http.NewRequestWithContext(r.Context(), r.Method,
		p.upstream.ResolveReference(&url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery}).String(),
		bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	copyHeaders(upReq.Header, r.Header)

	resp, callErr := p.client.Do(upReq)
	if callErr != nil {
		rec.ResponseError = callErr.Error()
		_ = p.recorder.Save(rec)
		http.Error(w, "upstream unavailable: "+callErr.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)
	rec.ResponseCode = resp.StatusCode
	_ = p.recorder.Save(rec)

	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(respBody)
}

// Replay resends a stored request to the upstream and logs the replay.
func (p *Proxy) Replay(recordID string) (ReplayEvent, error) {
	rec, ok := p.recorder.Get(recordID)
	if !ok {
		return ReplayEvent{}, fmt.Errorf("record %s not found", recordID)
	}
	target, err := url.Parse(rec.UpstreamURL)
	if err != nil {
		return ReplayEvent{}, err
	}
	target.Path = rec.UpstreamPath
	target.RawQuery = rec.Query

	req, err := http.NewRequest(rec.Method, target.String(), bytes.NewReader(rec.Body))
	if err != nil {
		return ReplayEvent{}, err
	}
	for k, v := range rec.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set(ReplayHeader, "true")

	ev := ReplayEvent{RecordID: recordID, ReplayedAt: p.now().UTC()}
	resp, callErr := p.client.Do(req)
	if callErr != nil {
		ev.Error = callErr.Error()
	} else {
		ev.ResponseCode = resp.StatusCode
		_ = resp.Body.Close()
	}
	err = p.recorder.LogReplay(ev)
	return ev, err
}

// Recorder exposes the recorder for handlers and tests.
func (p *Proxy) Recorder() *Recorder { return p.recorder }

func flattenHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = h.Get(k)
	}
	return out
}

func copyHeaders(dst, src http.Header) {
	for k, values := range src {
		for _, v := range values {
			dst.Add(k, v)
		}
	}
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newID(now time.Time, body []byte, uri string) string {
	payload, _ := json.Marshal(struct {
		T   time.Time `json:"t"`
		B   string    `json:"b"`
		URI string    `json:"uri"`
	}{now, hashBytes(body), uri})
	sum := sha256.Sum256(payload)
	return "req-" + hex.EncodeToString(sum[:16])
}
