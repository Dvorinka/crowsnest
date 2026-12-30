package prefs

import (
	"reflect"
	"testing"
)

func TestNormalizeDefaultsAndCorruptStored(t *testing.T) {
	def := Default()
	if def.Spacing != SpacingComfortable || !reflect.DeepEqual(def.HomeOrder, HomeSections) || len(def.HomeHidden) != 0 || len(def.PinnedNav) != 0 {
		t.Fatalf("default prefs = %+v", def)
	}
	if got := FromStored([]byte(`not json`)); !reflect.DeepEqual(got, def) {
		t.Errorf("corrupt stored prefs = %+v, want defaults", got)
	}
	if got := FromStored([]byte(`{"spacing":"dense"}`)); !reflect.DeepEqual(got, def) {
		t.Errorf("invalid stored spacing = %+v, want defaults", got)
	}
}

func TestNormalizeFillsOrderFiltersUnknownAndDedupes(t *testing.T) {
	got, err := Normalize(Preferences{
		Spacing:    "compact",
		HomeOrder:  []string{"focus", "unknown", "focus", "totals"},
		HomeHidden: []string{"sites", "sites", "unknown"},
		PinnedNav:  []string{" hosts ", "hosts", "", "sites"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Spacing != SpacingCompact {
		t.Errorf("spacing = %q", got.Spacing)
	}
	wantOrder := []string{"focus", "totals", "sites", "fleet", "changes"}
	if !reflect.DeepEqual(got.HomeOrder, wantOrder) {
		t.Errorf("homeOrder = %v, want %v", got.HomeOrder, wantOrder)
	}
	if !reflect.DeepEqual(got.HomeHidden, []string{"sites"}) {
		t.Errorf("homeHidden = %v", got.HomeHidden)
	}
	if !reflect.DeepEqual(got.PinnedNav, []string{"hosts", "sites"}) {
		t.Errorf("pinnedNav = %v", got.PinnedNav)
	}
}

func TestNormalizeViolations(t *testing.T) {
	if _, err := Normalize(Preferences{Spacing: "dense"}); err == nil {
		t.Error("invalid spacing accepted")
	}
	cpu := 120.0
	if _, err := Normalize(Preferences{Thresholds: Thresholds{Default: &Threshold{CPUPercent: &cpu}}}); err == nil {
		t.Error("cpu threshold above 100 accepted")
	}
	zero := 0.0
	if _, err := Normalize(Preferences{Thresholds: Thresholds{Tags: map[string]Threshold{"prod": {DiskPercent: &zero}}}}); err == nil {
		t.Error("zero disk threshold accepted")
	}
	if _, err := Normalize(Preferences{Thresholds: Thresholds{Tags: map[string]Threshold{"": {}}}}); err == nil {
		t.Error("empty tag threshold accepted")
	}
}
