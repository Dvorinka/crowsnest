package settings

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// Store persists sealed runtime setting overrides.
type Store interface {
	ListRuntimeSettings(ctx context.Context) ([]store.RuntimeSetting, error)
	UpsertRuntimeSetting(ctx context.Context, key, sealedValue, actor string) error
	DeleteRuntimeSetting(ctx context.Context, key string) (bool, error)
}

// Actor identifies who changed a setting for audit records.
type Actor struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Email string `json:"email,omitempty"`
}

func (a Actor) label() string {
	switch {
	case a.Email != "":
		return a.Email
	case a.ID != "":
		return a.ID
	default:
		return a.Type
	}
}

// Override is one decrypted persisted override.
type Override struct {
	Value     string
	UpdatedAt time.Time
	UpdatedBy string
}

// Entry is the API shape of one effective runtime setting. Secret values are
// never present: Value is nil and IsSet reports whether a secret is configured.
type Entry struct {
	Key             string   `json:"key"`
	Env             string   `json:"env"`
	Type            string   `json:"type"`
	Group           string   `json:"group"`
	Description     string   `json:"description"`
	Default         string   `json:"default"`
	Value           *string  `json:"value"`
	IsSet           bool     `json:"isSet"`
	Source          string   `json:"source"`
	Secret          bool     `json:"secret"`
	OverrideSet     bool     `json:"overrideSet"`
	HotReload       bool     `json:"hotReload"`
	RestartRequired bool     `json:"restartRequired"`
	BootstrapOnly   bool     `json:"bootstrapOnly"`
	Drift           bool     `json:"drift"`
	Enum            []string `json:"enum,omitempty"`
	Unit            string   `json:"unit,omitempty"`
	ValidationError string   `json:"validationError,omitempty"`
}

// EnvSync describes the managed ENV file reconciliation state.
type EnvSync struct {
	Path         string     `json:"path"`
	Status       string     `json:"status"`
	LastSyncedAt *time.Time `json:"lastSyncedAt,omitempty"`
	LastError    string     `json:"lastError,omitempty"`
	DriftedKeys  []string   `json:"driftedKeys"`
	PendingKeys  []string   `json:"pendingKeys"`
}

// RuntimeSnapshot is the effective settings list plus ENV sync state.
type RuntimeSnapshot struct {
	Settings        []Entry              `json:"settings"`
	EnvSync         EnvSync              `json:"envSync"`
	RestartRequired []string             `json:"restartRequired"`
	BootstrapOnly   []BootstrapException `json:"bootstrapOnly"`
}

// SchemaResponse is the registry metadata returned by GET /settings/schema.
type SchemaResponse struct {
	Groups        []map[string]string  `json:"groups"`
	Settings      []Definition         `json:"settings"`
	BootstrapOnly []BootstrapException `json:"bootstrapOnly"`
}

// Change is one previewed or applied setting change.
type Change struct {
	Key             string  `json:"key"`
	Type            string  `json:"type"`
	Group           string  `json:"group"`
	Secret          bool    `json:"secret"`
	Changed         bool    `json:"changed"`
	PreviousSource  string  `json:"previousSource"`
	Source          string  `json:"source"`
	PreviousValue   *string `json:"previousValue"`
	Value           *string `json:"value"`
	HotReload       bool    `json:"hotReload"`
	RestartRequired bool    `json:"restartRequired"`
}

// SetResult is returned by Set and Preview.
type SetResult struct {
	DryRun          bool     `json:"dryRun"`
	Preview         bool     `json:"preview"`
	Applied         []Change `json:"applied"`
	RestartRequired []string `json:"restartRequired"`
	EnvSync         EnvSync  `json:"envSync"`
}

// UnsetResult is returned by Unset.
type UnsetResult struct {
	Key     string  `json:"key"`
	Removed bool    `json:"removed"`
	EnvSync EnvSync `json:"envSync"`
}

// DriftItem compares one persisted override with the managed ENV file.
type DriftItem struct {
	Key      string  `json:"key"`
	Secret   bool    `json:"secret"`
	Status   string  `json:"status"`
	Expected *string `json:"expected"`
	Actual   *string `json:"actual"`
}

// SyncResult is returned by Sync and Diff.
type SyncResult struct {
	DryRun   bool        `json:"dryRun"`
	Items    []DriftItem `json:"items"`
	Repaired []string    `json:"repaired"`
	Changed  []string    `json:"changed"`
	EnvSync  EnvSync     `json:"envSync"`
}

// FieldError names one invalid key.
type FieldError struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// InvalidError is returned when one or more setting values fail validation.
type InvalidError struct {
	Problems []FieldError
}

func (e *InvalidError) Error() string {
	parts := make([]string, 0, len(e.Problems))
	for _, p := range e.Problems {
		parts = append(parts, p.Key+": "+p.Message)
	}
	return strings.Join(parts, "; ")
}

// Config configures a Service.
type Config struct {
	Store     Store
	Env       func(string) string
	SecretKey string
	DataDir   string
	EnvFile   string
	Now       func() time.Time
}

// Service resolves runtime settings and reconciles the managed ENV file.
type Service struct {
	mu           sync.RWMutex
	store        Store
	env          func(string) string
	secretKey    string
	dataDir      string
	envFile      EnvFile
	now          func() time.Time
	sealer       *Sealer
	overrides    map[string]Override
	lastSyncedAt time.Time
	lastSyncErr  string
	pendingKeys  map[string]bool
}

// New creates a Service. Call Refresh to load persisted overrides.
func New(cfg Config) *Service {
	env := cfg.Env
	if env == nil {
		env = func(string) string { return "" }
	}
	s := &Service{
		store:       cfg.Store,
		env:         env,
		secretKey:   cfg.SecretKey,
		dataDir:     cfg.DataDir,
		now:         cfg.Now,
		overrides:   map[string]Override{},
		pendingKeys: map[string]bool{},
	}
	if s.now == nil {
		s.now = time.Now
	}
	path := strings.TrimSpace(cfg.EnvFile)
	if path == "" {
		path = strings.TrimSpace(env("CROWSNEST_ENV_FILE"))
	}
	if path == "" {
		path = defaultEnvFilePath
	}
	s.envFile = EnvFile{Path: path}
	if sealer, err := NewSealer(cfg.SecretKey); err == nil {
		s.sealer = sealer
	}
	return s
}

// EnvFilePath returns the managed ENV file path this service writes.
func (s *Service) EnvFilePath() string { return s.envFile.Path }

// Refresh reloads persisted overrides from the store. When decryption fails
// for any row it returns an error and keeps the previous cache.
func (s *Service) Refresh(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	rows, err := s.store.ListRuntimeSettings(ctx)
	if err != nil {
		return err
	}
	next := make(map[string]Override, len(rows))
	for _, r := range rows {
		if _, ok := Lookup(r.Key); !ok {
			continue
		}
		if s.sealer == nil {
			return errors.New("CROWSNEST_SECRET_KEY is required to decrypt stored runtime settings")
		}
		value, err := s.sealer.Unseal(r.SealedValue)
		if err != nil {
			return fmt.Errorf("decrypt stored setting %s: %w", r.Key, err)
		}
		next[r.Key] = Override{Value: value, UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy}
	}
	s.mu.Lock()
	s.overrides = next
	s.mu.Unlock()
	return nil
}

func (s *Service) getenv(key string) string {
	if s.env == nil {
		return ""
	}
	return strings.TrimSpace(s.env(key))
}

func (s *Service) defaultFor(d Definition) string {
	return d.DefaultValue(s.dataDir)
}

// IsRuntimeProvided reports whether an override or non-empty ENV value exists
// for key, as opposed to falling through to the registry default.
func (s *Service) IsRuntimeProvided(key string) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	_, has := s.overrides[key]
	s.mu.RUnlock()
	if has {
		return true
	}
	return s.getenv(key) != ""
}

// Effective returns the resolved value with precedence override > ENV > default.
func (s *Service) Effective(key string) string {
	d, ok := Lookup(key)
	if !ok {
		return ""
	}
	s.mu.RLock()
	ov, hasOverride := s.overrides[key]
	s.mu.RUnlock()
	if hasOverride {
		return ov.Value
	}
	if v := s.getenv(key); v != "" {
		return v
	}
	return s.defaultFor(d)
}

// String returns the effective string value of key, or "" when unknown.
func (s *Service) String(key string) string {
	if s == nil {
		return ""
	}
	return s.Effective(key)
}

// Bool returns the effective boolean value of key.
func (s *Service) Bool(key string) bool {
	if s == nil {
		return false
	}
	d, ok := Lookup(key)
	if !ok {
		return false
	}
	return ParseBool(s.Effective(key), ParseBool(s.defaultFor(d), false))
}

// Int returns the effective integer value of key.
func (s *Service) Int(key string) int {
	if s == nil {
		return 0
	}
	d, ok := Lookup(key)
	if !ok {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(s.Effective(key))); err == nil {
		return n
	}
	n, _ := strconv.Atoi(strings.TrimSpace(s.defaultFor(d)))
	return n
}

// Duration returns the effective duration value of key.
func (s *Service) Duration(key string) time.Duration {
	if s == nil {
		return 0
	}
	d, ok := Lookup(key)
	if !ok {
		return 0
	}
	if parsed, err := ParseRetention(s.Effective(key)); err == nil {
		return parsed
	}
	parsed, _ := ParseRetention(s.defaultFor(d))
	return parsed
}

// Bytes returns the effective byte-size value of key.
func (s *Service) Bytes(key string) int64 {
	if s == nil {
		return 0
	}
	d, ok := Lookup(key)
	if !ok {
		return 0
	}
	if parsed, err := ParseByteSize(s.Effective(key)); err == nil {
		return parsed
	}
	parsed, _ := ParseByteSize(s.defaultFor(d))
	return parsed
}

// Schema returns the registry metadata without any values.
func (s *Service) Schema() SchemaResponse {
	defs := Registry()
	for i := range defs {
		if defs[i].DerivedDefault != "" {
			defs[i].Default = defs[i].DefaultValue(s.dataDir)
		}
	}
	return SchemaResponse{Groups: Groups(), Settings: defs, BootstrapOnly: BootstrapOnly()}
}

func (s *Service) sourceOf(key string) string {
	d, ok := Lookup(key)
	if !ok {
		return "default"
	}
	s.mu.RLock()
	_, hasOverride := s.overrides[key]
	s.mu.RUnlock()
	if hasOverride {
		return "override"
	}
	if s.getenv(key) != "" {
		return "env"
	}
	_ = d
	return "default"
}

func nonSecretValue(secret bool, value string) *string {
	if secret {
		return nil
	}
	v := value
	return &v
}

func (s *Service) entry(def Definition, managed map[string]string, managedOK bool) Entry {
	s.mu.RLock()
	ov, hasOverride := s.overrides[def.Key]
	s.mu.RUnlock()
	d := def
	d.Env = def.Key
	effective := s.defaultFor(d)
	source := "default"
	if v := s.getenv(def.Key); v != "" {
		effective = v
		source = "env"
	}
	if hasOverride {
		effective = ov.Value
		source = "override"
	}
	e := Entry{
		Key: def.Key, Env: def.Key, Type: def.Type, Group: def.Group, Description: def.Description,
		Default: s.defaultFor(d), Value: nonSecretValue(def.Secret, effective), IsSet: effective != "",
		Source: source, Secret: def.Secret, OverrideSet: hasOverride, HotReload: def.Hot,
		RestartRequired: def.RestartRequired(), BootstrapOnly: def.BootstrapOnly,
		Enum: def.Enum, Unit: def.Unit,
	}
	if err := Validate(def, effective); err != nil {
		e.ValidationError = err.Error()
	}
	if hasOverride && managedOK {
		actual, present := managed[def.Key]
		e.Drift = !present || actual != ov.Value
	}
	return e
}

func (s *Service) envSyncLocked(managed map[string]string, managedOK bool, readErr error) EnvSync {
	drifted := []string{}
	if managedOK {
		s.mu.RLock()
		for key, ov := range s.overrides {
			if actual, ok := managed[key]; !ok || actual != ov.Value {
				drifted = append(drifted, key)
			}
		}
		s.mu.RUnlock()
	}
	sort.Strings(drifted)
	pending := make([]string, 0, len(s.pendingKeys))
	for k := range s.pendingKeys {
		pending = append(pending, k)
	}
	sort.Strings(pending)
	status := "synced"
	lastErr := s.lastSyncErr
	if readErr != nil {
		status = "error"
		if lastErr == "" {
			lastErr = readErr.Error()
		}
	} else if lastErr != "" {
		status = "error"
	} else if len(drifted) > 0 {
		status = "pending"
	}
	out := EnvSync{
		Path: s.envFile.Path, Status: status, LastError: lastErr,
		DriftedKeys: drifted, PendingKeys: pending,
	}
	if !s.lastSyncedAt.IsZero() {
		ts := s.lastSyncedAt
		out.LastSyncedAt = &ts
	}
	return out
}

func (s *Service) envSyncFromFile() EnvSync {
	managed, err := s.envFile.ReadManaged()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.envSyncLocked(managed, err == nil, err)
}

// EnvSyncStatus returns the current ENV sync status.
func (s *Service) EnvSyncStatus() EnvSync { return s.envSyncFromFile() }

// Snapshot returns every effective setting and the ENV sync state.
func (s *Service) Snapshot(ctx context.Context) (RuntimeSnapshot, error) {
	if err := s.Refresh(ctx); err != nil {
		return RuntimeSnapshot{}, err
	}
	managed, readErr := s.envFile.ReadManaged()
	managedOK := readErr == nil
	entries := make([]Entry, 0, len(registry))
	restart := []string{}
	for _, def := range registry {
		e := s.entry(def, managed, managedOK)
		entries = append(entries, e)
		if e.OverrideSet && e.RestartRequired {
			restart = append(restart, e.Key)
		}
	}
	sort.Strings(restart)
	s.mu.RLock()
	sync := s.envSyncLocked(managed, managedOK, readErr)
	s.mu.RUnlock()
	return RuntimeSnapshot{Settings: entries, EnvSync: sync, RestartRequired: restart, BootstrapOnly: BootstrapOnly()}, nil
}

// Get returns one effective setting entry.
func (s *Service) Get(ctx context.Context, key string) (Entry, error) {
	def, ok := Lookup(key)
	if !ok {
		return Entry{}, store.ErrNotFound
	}
	if err := s.Refresh(ctx); err != nil {
		return Entry{}, err
	}
	managed, readErr := s.envFile.ReadManaged()
	return s.entry(def, managed, readErr == nil), nil
}

func (s *Service) currentEffectiveLocked(def Definition) string {
	s.mu.RLock()
	ov, hasOverride := s.overrides[def.Key]
	s.mu.RUnlock()
	if hasOverride {
		return ov.Value
	}
	if v := s.getenv(def.Key); v != "" {
		return v
	}
	return s.defaultFor(def)
}

func (s *Service) plannedChangesLocked(values map[string]string) (map[string]string, []Change, []FieldError) {
	clean := map[string]string{}
	var problems []FieldError
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, rawKey := range keys {
		key := strings.TrimSpace(rawKey)
		def, ok := Lookup(key)
		if !ok {
			problems = append(problems, FieldError{Key: rawKey, Message: "unknown setting"})
			continue
		}
		if def.BootstrapOnly {
			problems = append(problems, FieldError{Key: key, Message: "bootstrap-only setting; configure it through ENV"})
			continue
		}
		value := strings.TrimSpace(values[rawKey])
		if err := Validate(def, value); err != nil {
			problems = append(problems, FieldError{Key: key, Message: err.Error()})
			continue
		}
		clean[key] = value
	}
	if len(problems) > 0 {
		return nil, nil, problems
	}
	if len(clean) == 0 {
		return nil, nil, []FieldError{{Key: "values", Message: "no settings provided"}}
	}
	eff := map[string]string{}
	for _, def := range registry {
		eff[def.Key] = s.currentEffectiveLocked(def)
	}
	for k, v := range clean {
		eff[k] = v
	}
	if err := ValidateEffective(eff); err != nil {
		return nil, nil, []FieldError{{Key: "settings", Message: err.Error()}}
	}
	changes := make([]Change, 0, len(clean))
	for _, key := range keys {
		key = strings.TrimSpace(key)
		def := byKey[key]
		next := clean[key]
		prev := s.currentEffectiveLocked(def)
		prevSource := s.sourceOf(def.Key)
		s.mu.RLock()
		ov, hasOverride := s.overrides[key]
		s.mu.RUnlock()
		changed := !hasOverride || ov.Value != next
		changes = append(changes, Change{
			Key: key, Type: def.Type, Group: def.Group, Secret: def.Secret, Changed: changed,
			PreviousSource: prevSource, Source: "override",
			PreviousValue: nonSecretValue(def.Secret, prev), Value: nonSecretValue(def.Secret, next),
			HotReload: def.Hot, RestartRequired: def.RestartRequired(),
		})
	}
	return clean, changes, nil
}

// Preview validates values and returns the planned changes without writing.
func (s *Service) Preview(ctx context.Context, values map[string]string) (SetResult, error) {
	if err := s.Refresh(ctx); err != nil {
		return SetResult{}, err
	}
	s.mu.RLock()
	_, changes, problems := s.plannedChangesLocked(values)
	s.mu.RUnlock()
	if len(problems) > 0 {
		return SetResult{}, &InvalidError{Problems: problems}
	}
	restart := []string{}
	for _, c := range changes {
		if c.Changed && c.RestartRequired {
			restart = append(restart, c.Key)
		}
	}
	sort.Strings(restart)
	return SetResult{DryRun: true, Preview: true, Applied: changes, RestartRequired: restart, EnvSync: s.envSyncFromFile()}, nil
}

// Set validates and persists explicit overrides, then reconciles the managed
// ENV file for those keys.
func (s *Service) Set(ctx context.Context, values map[string]string, actor Actor) (SetResult, error) {
	if err := s.Refresh(ctx); err != nil {
		return SetResult{}, err
	}
	sealer, err := NewSealer(s.secretKey)
	if err != nil {
		return SetResult{}, err
	}
	s.mu.RLock()
	clean, changes, problems := s.plannedChangesLocked(values)
	s.mu.RUnlock()
	if len(problems) > 0 {
		return SetResult{}, &InvalidError{Problems: problems}
	}
	keys := make([]string, 0, len(clean))
	for k := range clean {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if s.store == nil {
		return SetResult{}, errors.New("settings store is unavailable")
	}
	now := s.now().UTC()
	for _, key := range keys {
		sealed, err := sealer.Seal(clean[key])
		if err != nil {
			return SetResult{}, fmt.Errorf("seal setting %s: %w", key, err)
		}
		if err := s.store.UpsertRuntimeSetting(ctx, key, sealed, actor.label()); err != nil {
			return SetResult{}, err
		}
		s.mu.Lock()
		s.overrides[key] = Override{Value: clean[key], UpdatedAt: now, UpdatedBy: actor.label()}
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.sealer = sealer
	s.mu.Unlock()
	// Reconcile the managed ENV file for every key written.
	envErr := s.envFile.Apply(clean, nil)
	s.recordEnvWrite(keys, envErr)
	restart := []string{}
	for _, c := range changes {
		if c.Changed && c.RestartRequired {
			restart = append(restart, c.Key)
		}
	}
	sort.Strings(restart)
	return SetResult{DryRun: false, Preview: false, Applied: changes, RestartRequired: restart, EnvSync: s.envSyncFromFile()}, nil
}

func (s *Service) recordEnvWrite(keys []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.lastSyncErr = err.Error()
		for _, k := range keys {
			s.pendingKeys[k] = true
		}
		return
	}
	s.lastSyncErr = ""
	s.lastSyncedAt = s.now().UTC()
	for _, k := range keys {
		delete(s.pendingKeys, k)
	}
}

// Unset removes an explicit override and its managed ENV entry.
func (s *Service) Unset(ctx context.Context, key string, actor Actor) (UnsetResult, error) {
	def, ok := Lookup(strings.TrimSpace(key))
	if !ok {
		return UnsetResult{}, store.ErrNotFound
	}
	if def.BootstrapOnly {
		return UnsetResult{}, &InvalidError{Problems: []FieldError{{Key: def.Key, Message: "bootstrap-only setting; configure it through ENV"}}}
	}
	if err := s.Refresh(ctx); err != nil {
		return UnsetResult{}, err
	}
	if s.store == nil {
		return UnsetResult{}, errors.New("settings store is unavailable")
	}
	removed, err := s.store.DeleteRuntimeSetting(ctx, def.Key)
	if err != nil {
		return UnsetResult{}, err
	}
	s.mu.Lock()
	delete(s.overrides, def.Key)
	s.mu.Unlock()
	envErr := s.envFile.Apply(nil, map[string]bool{def.Key: true})
	s.recordEnvWrite([]string{def.Key}, envErr)
	return UnsetResult{Key: def.Key, Removed: removed, EnvSync: s.envSyncFromFile()}, nil
}

func (s *Service) driftItemsLocked(managed map[string]string) []DriftItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keys := make([]string, 0, len(s.overrides))
	for k := range s.overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	items := make([]DriftItem, 0, len(keys))
	for _, key := range keys {
		def, ok := Lookup(key)
		if !ok {
			continue
		}
		ov := s.overrides[key]
		actual, present := managed[key]
		status := "ok"
		switch {
		case !present:
			status = "missing"
		case actual != ov.Value:
			status = "drifted"
		}
		items = append(items, DriftItem{
			Key: key, Secret: def.Secret, Status: status,
			Expected: nonSecretValue(def.Secret, ov.Value), Actual: nonSecretValue(def.Secret, actual),
		})
	}
	return items
}

// Diff compares persisted overrides with the managed ENV file without writing.
func (s *Service) Diff(ctx context.Context) (SyncResult, error) {
	return s.Sync(ctx, true)
}

// Sync reconciles the managed ENV file from persisted overrides. With dryRun it
// only reports drift and makes no changes.
func (s *Service) Sync(ctx context.Context, dryRun bool) (SyncResult, error) {
	if err := s.Refresh(ctx); err != nil {
		return SyncResult{}, err
	}
	managed, readErr := s.envFile.ReadManaged()
	items := s.driftItemsLocked(managed)
	changed := []string{}
	for _, item := range items {
		if item.Status != "ok" {
			changed = append(changed, item.Key)
		}
	}
	if dryRun {
		return SyncResult{DryRun: true, Items: items, Changed: changed, Repaired: []string{}, EnvSync: s.envSyncFromFile()}, nil
	}
	set := map[string]string{}
	s.mu.RLock()
	for k, ov := range s.overrides {
		set[k] = ov.Value
	}
	s.mu.RUnlock()
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	var applyErr error
	if len(set) > 0 || len(managed) > 0 {
		applyErr = s.envFile.Apply(set, nil)
	}
	s.recordEnvWrite(keys, applyErr)
	repaired := []string{}
	if applyErr == nil {
		repaired = changed
	}
	_ = readErr
	return SyncResult{DryRun: false, Items: items, Changed: changed, Repaired: repaired, EnvSync: s.envSyncFromFile()}, nil
}
