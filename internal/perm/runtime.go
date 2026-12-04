package perm

import (
	"fmt"
	"strings"
	"time"
)

// RuntimeResult is the opaque successful output of a capability call.
type RuntimeResult map[string]any

// ExecuteSideEffect performs the real (server-side simulated) capability
// operation for an allowed invoke. It is only reachable after the policy
// check has passed.
func (s *Store) ExecuteSideEffect(pluginID, buildID string, cap Capability, req InvokeRequest) (RuntimeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	switch cap {
	case CapClipboard:
		text, _ := req.Payload["text"].(string)
		if text == "" {
			text = fmt.Sprintf("clipboard from %s @%s", pluginID, now.Format(time.RFC3339))
		}
		s.clipboards[pluginID] = text
		return RuntimeResult{"copied": true, "chars": len([]rune(text)), "preview": truncate(text, 80)}, nil

	case CapStorage:
		if s.kv[pluginID] == nil {
			s.kv[pluginID] = map[string]string{}
		}
		action, _ := req.Payload["action"].(string)
		if action == "" {
			action = "set"
		}
		key, _ := req.Payload["key"].(string)
		if key == "" {
			key = "default"
		}
		switch action {
		case "get":
			value := s.kv[pluginID][key]
			return RuntimeResult{"action": "get", "key": key, "value": value, "found": value != ""}, nil
		case "delete":
			delete(s.kv[pluginID], key)
			return RuntimeResult{"action": "delete", "key": key, "deleted": true}, nil
		default:
			value := fmt.Sprintf("%v", req.Payload["value"])
			if v, ok := req.Payload["value"].(string); ok {
				value = v
			}
			s.kv[pluginID][key] = value
			return RuntimeResult{"action": "set", "key": key, "bytes": len(value)}, nil
		}

	case CapMessage:
		s.idSeq++
		entry := MessageLogEntry{
			Seq:      s.idSeq,
			PluginID: pluginID,
			BuildID:  buildID,
			Data:     req.Payload,
			At:       now,
		}
		s.messages = append(s.messages, entry)
		return RuntimeResult{"delivered": true, "seq": entry.Seq, "channel": "postMessage"}, nil

	case CapDownload:
		filename, _ := req.Payload["filename"].(string)
		if filename == "" {
			filename = fmt.Sprintf("%s-export-%s.txt", pluginID, now.Format("20060102-150405"))
		}
		content, _ := req.Payload["content"].(string)
		if content == "" {
			content = fmt.Sprintf("Export bundle for plugin %s (build %s)\ngenerated at %s\n", pluginID, buildID, now.Format(time.RFC3339))
		}
		s.idSeq++
		rec := DownloadRecord{
			ID:         fmt.Sprintf("dl-%d-%d", s.idSeq, now.UnixNano()%1_000_000),
			PluginID:   pluginID,
			BuildID:    buildID,
			Capability: cap,
			Filename:   sanitizeFilename(filename),
			Content:    content,
			Bytes:      len([]byte(content)),
			CreatedAt:  now,
		}
		s.downloads[rec.ID] = rec
		return RuntimeResult{
			"downloadId":  rec.ID,
			"filename":    rec.Filename,
			"bytes":       rec.Bytes,
			"downloadUrl": "/api/runtime/downloads/" + rec.ID,
		}, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrInvalidCapability, cap)
}

// GetDownload returns a download ticket for the file endpoint.
func (s *Store) GetDownload(id string) (DownloadRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.downloads[id]
	return rec, ok
}

// Messages returns the recent plugin message log.
func (s *Store) Messages(limit int) []MessageLogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.messages) {
		limit = len(s.messages)
	}
	out := append([]MessageLogEntry(nil), s.messages[len(s.messages)-limit:]...)
	return out
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	if name == "" {
		return "download.txt"
	}
	return name
}
