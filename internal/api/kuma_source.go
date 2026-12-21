package api

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const kumaImportSource = "uptime-kuma"

func kumaSourceKey(source, sourceID string) string {
	return source + "\x00" + sourceID
}

// kumaIDString returns a stable Kuma id without losing integer ids.
func kumaIDString(value any) string {
	if value == nil {
		return ""
	}
	switch id := value.(type) {
	case string:
		return strings.TrimSpace(id)
	case []byte:
		return strings.TrimSpace(string(id))
	case int:
		return strconv.Itoa(id)
	case int64:
		return strconv.FormatInt(id, 10)
	case float64:
		return strconv.FormatFloat(id, 'f', -1, 64)
	default:
		return ""
	}
}

// kumaSourceID returns the stable Kuma monitor id without losing integer ids.
func kumaSourceID(raw map[string]any) string {
	return kumaIDString(raw["id"])
}

// mergeKumaMonitor keeps identity and runtime state from the existing row while
// taking the imported configuration. A missing domain link or push token is
// preserved rather than erased by a partial re-import.
func mergeKumaMonitor(existing, incoming store.Monitor) store.Monitor {
	incoming.ID = existing.ID
	incoming.CreatedAt = existing.CreatedAt
	incoming.Status = existing.Status
	incoming.NextRunAt = existing.NextRunAt
	incoming.LastCheckAt = existing.LastCheckAt
	incoming.PausedAt = existing.PausedAt
	incoming.Region = existing.Region
	incoming.MinRegions = existing.MinRegions
	incoming.RequiredRegions = existing.RequiredRegions
	if incoming.DomainID == nil && existing.Target == incoming.Target {
		incoming.DomainID = existing.DomainID
	}
	if existing.Type == "push" && incoming.Type == "push" {
		var incomingConfig, existingConfig map[string]any
		_ = json.Unmarshal(incoming.Config, &incomingConfig)
		_ = json.Unmarshal(existing.Config, &existingConfig)
		if incomingConfig == nil {
			incomingConfig = map[string]any{}
		}
		if token, ok := existingConfig["pushToken"].(string); ok && token != "" {
			if current, ok := incomingConfig["pushToken"].(string); !ok || current == "" {
				incomingConfig["pushToken"] = token
				incoming.Config, _ = json.Marshal(incomingConfig)
			}
		}
	}
	return incoming
}

func kumaMonitorImportEqual(a, b store.Monitor) bool {
	if a.Name != b.Name || a.Type != b.Type || a.Target != b.Target ||
		a.IntervalSeconds != b.IntervalSeconds || a.TimeoutSeconds != b.TimeoutSeconds ||
		a.Retries != b.Retries || a.Source != b.Source || a.SourceID != b.SourceID ||
		!equalOptionalString(a.DomainID, b.DomainID) {
		return false
	}
	return kumaJSONEqual(a.Config, b.Config)
}

func equalOptionalString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func kumaJSONEqual(a, b json.RawMessage) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(av, bv)
}
