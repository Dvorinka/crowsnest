// Package prefs defines the per-person layout preferences stored by the server.
// The shape matches web/src/lib/prefs.ts so a signed-in person's layout follows
// them to another browser, and a new person always gets the defaults.
package prefs

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	SpacingComfortable = "comfortable"
	SpacingCompact     = "compact"
)

// HomeSections is the default, complete order of Home sections.
var HomeSections = []string{"totals", "focus", "sites", "fleet", "changes"}

// Threshold holds optional warn thresholds (percent) for one host or tag.
type Threshold struct {
	CPUPercent    *float64 `json:"cpuPercent,omitempty"`
	MemoryPercent *float64 `json:"memoryPercent,omitempty"`
	DiskPercent   *float64 `json:"diskPercent,omitempty"`
}

// Thresholds applies a default to every host, with optional overrides per tag
// and per host id.
type Thresholds struct {
	Default *Threshold           `json:"default,omitempty"`
	Tags    map[string]Threshold `json:"tags,omitempty"`
	Hosts   map[string]Threshold `json:"hosts,omitempty"`
}

// Preferences is one person's layout in one project.
type Preferences struct {
	Spacing    string     `json:"spacing"`
	HomeOrder  []string   `json:"homeOrder"`
	HomeHidden []string   `json:"homeHidden"`
	PinnedNav  []string   `json:"pinnedNav"`
	Thresholds Thresholds `json:"thresholds"`
}

// Default returns a complete preferences value for a new person.
func Default() Preferences {
	return Preferences{
		Spacing:    SpacingComfortable,
		HomeOrder:  append([]string(nil), HomeSections...),
		HomeHidden: []string{},
		PinnedNav:  []string{},
		Thresholds: Thresholds{},
	}
}

// Normalize fills defaults, filters unknown sections, dedupes lists and
// validates thresholds. Unknown section ids are ignored so a removed section
// never blanks the page; an invalid spacing or threshold is an error.
func Normalize(in Preferences) (Preferences, error) {
	out := Default()
	if s := strings.TrimSpace(strings.ToLower(in.Spacing)); s != "" {
		if s != SpacingComfortable && s != SpacingCompact {
			return Preferences{}, fmt.Errorf("spacing must be comfortable or compact")
		}
		out.Spacing = s
	}
	known := make(map[string]bool, len(HomeSections))
	for _, id := range HomeSections {
		known[id] = true
	}
	seen := map[string]bool{}
	order := make([]string, 0, len(HomeSections))
	for _, id := range in.HomeOrder {
		id = strings.TrimSpace(id)
		if !known[id] || seen[id] {
			continue
		}
		seen[id] = true
		order = append(order, id)
	}
	for _, id := range HomeSections {
		if !seen[id] {
			order = append(order, id)
		}
	}
	out.HomeOrder = order

	hidden := make([]string, 0, len(in.HomeHidden))
	seenHidden := map[string]bool{}
	for _, id := range in.HomeHidden {
		id = strings.TrimSpace(id)
		if !known[id] || seenHidden[id] {
			continue
		}
		seenHidden[id] = true
		hidden = append(hidden, id)
	}
	out.HomeHidden = hidden

	pinned := make([]string, 0, len(in.PinnedNav))
	seenPinned := map[string]bool{}
	for _, id := range in.PinnedNav {
		id = strings.TrimSpace(id)
		if id == "" || utf8.RuneCountInString(id) > 64 || strings.ContainsAny(id, "\r\n\t") || seenPinned[id] {
			continue
		}
		seenPinned[id] = true
		pinned = append(pinned, id)
		if len(pinned) == 50 {
			break
		}
	}
	out.PinnedNav = pinned

	thresholds, err := normalizeThresholds(in.Thresholds)
	if err != nil {
		return Preferences{}, err
	}
	out.Thresholds = thresholds
	return out, nil
}

func normalizeThresholds(in Thresholds) (Thresholds, error) {
	out := Thresholds{}
	if in.Default != nil {
		t, err := normalizeThreshold(*in.Default)
		if err != nil {
			return Thresholds{}, fmt.Errorf("thresholds.default: %w", err)
		}
		out.Default = &t
	}
	if len(in.Tags) > 0 {
		if len(in.Tags) > 50 {
			return Thresholds{}, fmt.Errorf("thresholds.tags has more than 50 entries")
		}
		out.Tags = make(map[string]Threshold, len(in.Tags))
		for key, value := range in.Tags {
			key = strings.ToLower(strings.TrimSpace(key))
			if key == "" || utf8.RuneCountInString(key) > 40 || strings.ContainsAny(key, ",;") {
				return Thresholds{}, fmt.Errorf("thresholds.tags has an invalid tag name")
			}
			t, err := normalizeThreshold(value)
			if err != nil {
				return Thresholds{}, fmt.Errorf("thresholds.tags.%s: %w", key, err)
			}
			out.Tags[key] = t
		}
	}
	if len(in.Hosts) > 0 {
		if len(in.Hosts) > 200 {
			return Thresholds{}, fmt.Errorf("thresholds.hosts has more than 200 entries")
		}
		out.Hosts = make(map[string]Threshold, len(in.Hosts))
		for key, value := range in.Hosts {
			key = strings.TrimSpace(key)
			if key == "" || utf8.RuneCountInString(key) > 128 || strings.ContainsAny(key, "\r\n") {
				return Thresholds{}, fmt.Errorf("thresholds.hosts has an invalid host id")
			}
			t, err := normalizeThreshold(value)
			if err != nil {
				return Thresholds{}, fmt.Errorf("thresholds.hosts.%s: %w", key, err)
			}
			out.Hosts[key] = t
		}
	}
	return out, nil
}

func normalizeThreshold(in Threshold) (Threshold, error) {
	check := func(name string, v *float64) error {
		if v == nil {
			return nil
		}
		if *v <= 0 || *v > 100 {
			return fmt.Errorf("%s must be greater than 0 and at most 100", name)
		}
		return nil
	}
	if err := check("cpuPercent", in.CPUPercent); err != nil {
		return Threshold{}, err
	}
	if err := check("memoryPercent", in.MemoryPercent); err != nil {
		return Threshold{}, err
	}
	if err := check("diskPercent", in.DiskPercent); err != nil {
		return Threshold{}, err
	}
	return Threshold{CPUPercent: in.CPUPercent, MemoryPercent: in.MemoryPercent, DiskPercent: in.DiskPercent}, nil
}

// FromStored reads stored JSON, falling back to defaults for corrupt or
// invalid data so a bad row never hides content or blanks a page.
func FromStored(raw []byte) Preferences {
	if len(raw) == 0 {
		return Default()
	}
	var stored Preferences
	if err := json.Unmarshal(raw, &stored); err != nil {
		return Default()
	}
	normalized, err := Normalize(stored)
	if err != nil {
		return Default()
	}
	return normalized
}
