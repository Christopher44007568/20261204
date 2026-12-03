package gallery

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type ValidationError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *ValidationError) Error() string { return e.Message }

type GateError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *GateError) Error() string { return e.Message }

type Store struct {
	mu          sync.RWMutex
	plugins     map[string]Plugin
	instances   map[string]*Instance
	evidence    []Evidence
	maxEvidence int
}

func newStore(seed bool) *Store {
	catalog := buildCatalog()
	s := &Store{
		plugins:     make(map[string]Plugin, len(catalog)),
		instances:   make(map[string]*Instance),
		evidence:    make([]Evidence, 0, 256),
		maxEvidence: 500,
	}
	for _, p := range catalog {
		s.plugins[p.ID] = p
	}
	if seed {
		s.seedDemo()
	}
	return s
}

func (s *Store) seedDemo() {
	configs := []struct {
		plugin, label string
		permissions   []string
		allowed       []string
	}{
		{"counter", "Alpha Counter", []string{PermState}, []string{"counter:increment", "counter:changed", "plugin:ready", "plugin:error"}},
		{"theme", "Cyan Studio", []string{PermTheme}, []string{"theme:set", "theme:changed", "plugin:ready", "plugin:error"}},
		{"pulse", "Pulse A", []string{PermTimer}, []string{"pulse:start", "pulse:stop", "pulse:tick", "pulse:status", "plugin:ready", "plugin:error"}},
		{"notes", "Restricted Notes", []string{PermState, PermClipboard}, []string{"note:add", "note:added", "plugin:ready", "plugin:error"}},
		{"chaos", "Chaos Cell", []string{PermDemo, PermTimer}, []string{"chaos:throw", "chaos:normal", "chaos:state", "plugin:ready", "plugin:error"}},
	}
	for _, cfg := range configs {
		instance, err := s.buildInstance(CreateInput{
			PluginID:        cfg.plugin,
			Label:           cfg.label,
			Permissions:     &cfg.permissions,
			AllowedMessages: &cfg.allowed,
		}, "")
		if err == nil {
			s.instances[instance.ID] = instance
		}
	}
}

type CreateInput struct {
	PluginID        string    `json:"pluginId"`
	Label           string    `json:"label"`
	Permissions     *[]string `json:"permissions"`
	AllowedMessages *[]string `json:"allowedMessages"`
}

func (s *Store) Plugins() []Plugin {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Plugin, 0, len(s.plugins))
	for _, p := range s.plugins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) Plugin(id string) (Plugin, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.plugins[id]
	return p, ok
}

func (s *Store) Create(in CreateInput) (*Instance, error) {
	instance, err := s.buildInstance(in, "")
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.instances[instance.ID] = instance
	return cloneInstance(instance), nil
}

func (s *Store) buildInstance(in CreateInput, rebuiltFrom string) (*Instance, error) {
	s.mu.RLock()
	plugin, ok := s.plugins[in.PluginID]
	s.mu.RUnlock()
	if !ok {
		return nil, &ValidationError{Code: "unknown_plugin", Message: "pluginId is not registered", Fields: map[string]string{"pluginId": in.PluginID}}
	}

	perms := plugin.DefaultPermissions
	if in.Permissions != nil {
		perms = *in.Permissions
	}
	allowed := plugin.DefaultAllowedMessages
	if in.AllowedMessages != nil {
		allowed = *in.AllowedMessages
	}

	perms = canonicalStrings(perms)
	allowed = canonicalStrings(allowed)
	fields := map[string]string{}
	for _, p := range perms {
		if _, ok := permissionCatalog[p]; !ok {
			fields["permissions"] = "unknown permission: " + p
		}
		found := false
		for _, declared := range plugin.Permissions {
			if declared.ID == p {
				found = true
				break
			}
		}
		if !found {
			fields["permissions"] = "plugin does not declare permission: " + p
		}
	}
	declared := make(map[string]MessageSpec, len(plugin.Messages))
	for _, m := range plugin.Messages {
		declared[m.Type] = m
	}
	for _, typ := range allowed {
		spec, ok := declared[typ]
		if !ok {
			fields["allowedMessages"] = "plugin does not declare message: " + typ
			continue
		}
		if spec.Direction == DirectionIn && spec.Permission != "" && !contains(perms, spec.Permission) {
			fields["allowedMessages"] = fmt.Sprintf("message %s requires permission %s", typ, spec.Permission)
		}
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Code: "invalid_configuration", Message: "instance configuration rejected", Fields: fields}
	}
	if len(allowed) == 0 {
		return nil, &ValidationError{Code: "empty_allowlist", Message: "at least one message type must be allowed"}
	}

	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = plugin.Name
	}
	if len(label) > 80 {
		label = label[:80]
	}
	now := time.Now().UTC()
	generation := 1
	if rebuiltFrom != "" {
		generation = 2
	}
	return &Instance{
		ID: newID("ins_"), PluginID: plugin.ID, Label: label,
		Permissions: perms, AllowedMessages: allowed,
		Status: StatusActive, Generation: generation, Identity: newIdentity(),
		RebuiltFrom: rebuiltFrom, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (s *Store) List() []Instance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Instance, 0, len(s.instances))
	for _, instance := range s.instances {
		cp := cloneInstance(instance)
		out = append(out, *cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (s *Store) Get(id string) (*Instance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, false
	}
	return cloneInstance(instance), true
}

func (s *Store) Pause(id string) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	if instance.Status == StatusPaused {
		return cloneInstance(instance), nil
	}
	instance.Status = StatusPaused
	instance.UpdatedAt = time.Now().UTC()
	return cloneInstance(instance), nil
}

func (s *Store) Resume(id string) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	instance.Status = StatusActive
	instance.UpdatedAt = time.Now().UTC()
	return cloneInstance(instance), nil
}

func (s *Store) Close(id string) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	closed := cloneInstance(instance)
	closed.Status = StatusClosed
	closed.UpdatedAt = time.Now().UTC()
	delete(s.instances, id)
	return closed, nil
}

func (s *Store) Rebuild(id string) (*Instance, *Instance, error) {
	s.mu.Lock()
	old, ok := s.instances[id]
	if !ok {
		s.mu.Unlock()
		return nil, nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	in := CreateInput{
		PluginID:        old.PluginID,
		Label:           old.Label,
		Permissions:     &old.Permissions,
		AllowedMessages: &old.AllowedMessages,
	}
	generation := old.Generation + 1
	s.mu.Unlock()

	fresh, err := s.buildInstance(in, id)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.instances[id]
	if !ok {
		return nil, nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	fresh.Generation = generation
	fresh.CreatedAt = time.Now().UTC()
	fresh.UpdatedAt = fresh.CreatedAt
	previous := cloneInstance(current)
	previous.Status = StatusClosed
	delete(s.instances, id)
	s.instances[fresh.ID] = fresh
	return cloneInstance(fresh), previous, nil
}

func (s *Store) GateMessage(id, typ string) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	if instance.Status == StatusPaused {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "instance_paused", Message: "paused instance keeps configuration but accepts no messages", Status: 409}
	}
	spec, declared, whitelisted := s.resolveMessage(instance, typ, DirectionIn)
	if !declared {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "message_not_declared", Message: "message type is not declared by " + instance.PluginID, Status: 422}
	}
	if !whitelisted {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "message_not_whitelisted", Message: "message type is outside this instance allowlist", Status: 403}
	}
	if spec.Permission != "" && !contains(instance.Permissions, spec.Permission) {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "permission_denied", Message: "permission " + spec.Permission + " is not granted to this instance", Status: 403}
	}
	instance.Stats.Accepted++
	instance.UpdatedAt = time.Now().UTC()
	return cloneInstance(instance), nil
}

func (s *Store) GateEvent(id, typ string) (*Instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	instance, ok := s.instances[id]
	if !ok {
		return nil, &GateError{Code: "instance_not_found", Message: "instance no longer exists", Status: 404}
	}
	if instance.Status == StatusPaused {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "instance_paused", Message: "paused instance ignores inbound and outbound messages", Status: 409}
	}
	_, declared, whitelisted := s.resolveMessage(instance, typ, DirectionOut)
	if !declared || !whitelisted {
		instance.Stats.Rejected++
		return nil, &GateError{Code: "event_not_whitelisted", Message: "outbound event is outside this instance allowlist", Status: 403}
	}
	instance.Stats.Events++
	instance.UpdatedAt = time.Now().UTC()
	return cloneInstance(instance), nil
}

func (s *Store) resolveMessage(instance *Instance, typ, direction string) (MessageSpec, bool, bool) {
	plugin, ok := s.plugins[instance.PluginID]
	if !ok {
		return MessageSpec{}, false, false
	}
	for _, spec := range plugin.Messages {
		if spec.Type != typ || spec.Direction != direction {
			continue
		}
		return spec, true, contains(instance.AllowedMessages, typ)
	}
	return MessageSpec{}, false, false
}

func (s *Store) AddIgnoredReply(id, requestID, reason string) Evidence {
	s.mu.Lock()
	defer s.mu.Unlock()
	if instance, ok := s.instances[id]; ok {
		instance.Stats.IgnoredReplies++
	}
	ev := Evidence{
		RequestID: requestID, Time: time.Now().UTC(), Kind: "stale_reply_ignored",
		InstanceID: id, Code: "ignored_after_close", Detail: reason,
	}
	s.appendEvidenceLocked(ev)
	return ev
}

func (s *Store) AddFaultStat(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if instance, ok := s.instances[id]; ok {
		instance.Stats.Faults++
	}
}

func (s *Store) AddEvidence(ev Evidence) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendEvidenceLocked(ev)
}

func (s *Store) appendEvidenceLocked(ev Evidence) {
	if ev.Time.IsZero() {
		ev.Time = time.Now().UTC()
	}
	s.evidence = append(s.evidence, ev)
	if len(s.evidence) > s.maxEvidence {
		s.evidence = append([]Evidence(nil), s.evidence[len(s.evidence)-s.maxEvidence:]...)
	}
}

func (s *Store) Evidence(instanceID string, limit int) []Evidence {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]Evidence, 0, len(s.evidence))
	for _, ev := range s.evidence {
		if instanceID == "" || ev.InstanceID == instanceID {
			items = append(items, ev)
		}
	}
	if limit <= 0 || limit > len(items) {
		limit = len(items)
	}
	out := append([]Evidence(nil), items[len(items)-limit:]...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func cloneInstance(in *Instance) *Instance {
	out := *in
	out.Permissions = cloneStrings(in.Permissions)
	out.AllowedMessages = cloneStrings(in.AllowedMessages)
	return &out
}

func isGateError(err error) bool {
	var gate *GateError
	return errors.As(err, &gate)
}
