package main

import "testing"

func TestDomainSourceSwitchesDefaultOnAndCanDisableIndividually(t *testing.T) {
	base := func(k string) string {
		if k == "DATABASE_URL" {
			return "postgres://u:p@localhost/db"
		}
		return ""
	}
	cfg, err := loadConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.crtshEnabled || !cfg.rdapEnabled {
		t.Fatalf("defaults crtsh=%v rdap=%v, want both enabled", cfg.crtshEnabled, cfg.rdapEnabled)
	}
	env := func(k string) string {
		switch k {
		case "DATABASE_URL":
			return "postgres://u:p@localhost/db"
		case "CROWSNEST_CRTSH_ENABLED":
			return "false"
		default:
			return ""
		}
	}
	cfg, err = loadConfig(env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.crtshEnabled || !cfg.rdapEnabled {
		t.Fatalf("crtsh false: crtsh=%v rdap=%v", cfg.crtshEnabled, cfg.rdapEnabled)
	}
	env = func(k string) string {
		switch k {
		case "DATABASE_URL":
			return "postgres://u:p@localhost/db"
		case "CROWSNEST_RDAP_ENABLED":
			return "0"
		default:
			return ""
		}
	}
	cfg, err = loadConfig(env)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.crtshEnabled || cfg.rdapEnabled {
		t.Fatalf("rdap false: crtsh=%v rdap=%v", cfg.crtshEnabled, cfg.rdapEnabled)
	}
	if _, err := loadConfig(func(k string) string {
		switch k {
		case "DATABASE_URL":
			return "postgres://u:p@localhost/db"
		case "CROWSNEST_RDAP_ENABLED":
			return "maybe"
		default:
			return ""
		}
	}); err == nil {
		t.Fatal("invalid boolean accepted")
	}
}
