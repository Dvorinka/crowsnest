package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Profile is one stored crowsnest server connection. Tokens and session
// cookies live only in the config file (mode 0600) or the environment.
type Profile struct {
	Server  string `json:"server"`
	Token   string `json:"token,omitempty"`
	Session string `json:"session,omitempty"`
	CSRF    string `json:"csrf,omitempty"`
	Project string `json:"project,omitempty"`
}

type Config struct {
	Current  string             `json:"currentProfile"`
	Profiles map[string]Profile `json:"profiles"`
}

func configPath(getenv func(string) string) (string, error) {
	if p := strings.TrimSpace(getenv("CROWSNEST_CONFIG")); p != "" {
		return p, nil
	}
	if dir := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); dir != "" {
		return filepath.Join(dir, "crowsnest", "config.json"), nil
	}
	home := strings.TrimSpace(getenv("HOME"))
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("cannot locate home directory for crowsnest config")
		}
		home = h
	}
	return filepath.Join(home, ".config", "crowsnest", "config.json"), nil
}

func loadConfig(getenv func(string) string) (Config, string, error) {
	path, err := configPath(getenv)
	if err != nil {
		return Config{}, "", err
	}
	cfg := Config{Profiles: map[string]Profile{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, path, nil
	}
	if err != nil {
		return Config{}, path, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, path, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	return cfg, path, nil
}

// saveConfig writes the config atomically with mode 0600. Data is written to a
// sibling temp file first and renamed last, so a crash cannot truncate it.
func saveConfig(path string, cfg Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// resolveProfile applies flag and environment overrides over the stored config.
func resolveProfile(getenv func(string) string, cfg Config, flagProfile, flagServer, flagProject string) (string, Profile, error) {
	name := strings.TrimSpace(flagProfile)
	if name == "" {
		name = strings.TrimSpace(getenv("CROWSNEST_PROFILE"))
	}
	if name == "" {
		name = cfg.Current
	}
	if name == "" {
		name = "default"
	}
	profile := Profile{}
	if stored, ok := cfg.Profiles[name]; ok {
		profile = stored
	}
	if envServer := strings.TrimSpace(getenv("CROWSNEST_SERVER")); envServer != "" {
		profile.Server = envServer
	}
	if flagServer != "" {
		profile.Server = flagServer
	}
	if token := strings.TrimSpace(getenv("CROWSNEST_TOKEN")); token != "" {
		profile.Token = token
		profile.Session = ""
		profile.CSRF = ""
	}
	if project := strings.TrimSpace(getenv("CROWSNEST_PROJECT")); project != "" {
		profile.Project = project
	}
	if flagProject != "" {
		profile.Project = flagProject
	}
	if profile.Server == "" {
		return name, profile, fmt.Errorf("no server configured for profile %q; run `crowsnest login --server URL --token-stdin` or set CROWSNEST_SERVER", name)
	}
	profile.Server = strings.TrimRight(profile.Server, "/")
	if !strings.HasPrefix(profile.Server, "http://") && !strings.HasPrefix(profile.Server, "https://") {
		return name, profile, fmt.Errorf("server %q must start with http:// or https://", profile.Server)
	}
	return name, profile, nil
}

// RedactToken keeps enough to identify a key prefix while never printing a secret.
func RedactToken(token string) string {
	if token == "" {
		return ""
	}
	if len(token) > 12 {
		return token[:12] + "..."
	}
	return token[:min(len(token), 3)] + "..."
}
