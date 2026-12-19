// Package track owns snapshot canonicalisation and two-observation change
// confirmation. It never alerts on one-off sightings.
package track

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/store"
)

var noisyKeys = map[string]map[string]bool{
	"registration": {"raw": true},
	"dns":          {"ttl": true},
	"headers": {
		"date": true, "age": true, "cf-ray": true, "cf-cache-status": true, "x-request-id": true, "x-correlation-id": true,
		"x-amzn-requestid": true, "x-amz-cf-id": true, "x-amz-cf-pop": true, "server-timing": true,
	},
}

func cleanValue(section string, v any, key string) any {
	if noisyKeys[section][strings.ToLower(key)] {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, child := range x {
			if cleaned := cleanValue(section, child, k); cleaned != nil {
				out[k] = cleaned
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, child := range x {
			out = append(out, cleanValue(section, child, ""))
		}
		return out
	default:
		return v
	}
}

// Canonical normalizes data for hashing and diffing. The stored snapshot data
// remains complete; only this comparison view drops noise such as TTLs and
// per-request trace headers.
func Canonical(section string, data json.RawMessage) (json.RawMessage, string, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, "", err
	}
	if section == "dns" {
		if obj, ok := v.(map[string]any); ok {
			if records, ok := obj["records"].([]any); ok {
				kept := records[:0]
				for _, item := range records {
					rec, ok := item.(map[string]any)
					if !ok {
						kept = append(kept, item)
						continue
					}
					name, _ := rec["name"].(string)
					if rec["type"] == "TXT" && strings.HasPrefix(name, "_acme-challenge") {
						continue
					}
					kept = append(kept, item)
				}
				obj["records"] = kept
			}
		}
	}
	v = cleanValue(section, v, "")
	canonical, err := json.Marshal(v)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(canonical)
	return canonical, hex.EncodeToString(sum[:]), nil
}

type diff struct {
	Path  string
	Prior json.RawMessage
	Next  json.RawMessage
}

func marshalRaw(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return raw
}

func equalJSON(a, b any) bool {
	ar, _ := json.Marshal(a)
	br, _ := json.Marshal(b)
	return string(ar) == string(br)
}

func flattenDiffs(path string, prior, next any, out *[]diff) {
	if equalJSON(prior, next) {
		return
	}
	pm, pok := prior.(map[string]any)
	nm, nok := next.(map[string]any)
	if !pok || !nok {
		*out = append(*out, diff{Path: path, Prior: marshalRaw(prior), Next: marshalRaw(next)})
		return
	}
	keys := map[string]bool{}
	for k := range pm {
		keys[k] = true
	}
	for k := range nm {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		child := k
		if path != "" {
			child = path + "." + k
		}
		flattenDiffs(child, pm[k], nm[k], out)
	}
}

func DiffJSON(priorRaw, nextRaw json.RawMessage) ([]diff, error) {
	var prior, next any
	if err := json.Unmarshal(priorRaw, &prior); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(nextRaw, &next); err != nil {
		return nil, err
	}
	out := []diff{}
	flattenDiffs("", prior, next, &out)
	return out, nil
}

// ConfirmSnapshot inserts data as pending until a second observation repeats
// the same hash. Only then does it become confirmed and produce field diffs.
func ConfirmSnapshot(ctx context.Context, st *store.Store, domainID, section string, data json.RawMessage) (store.Snapshot, bool, error) {
	canonical, hash, err := Canonical(section, data)
	if err != nil {
		return store.Snapshot{}, false, fmt.Errorf("canonicalise %s snapshot: %w", section, err)
	}
	confirmed, confirmedErr := st.LatestSnapshotState(ctx, domainID, section, "confirmed")
	if errors.Is(confirmedErr, store.ErrNotFound) {
		snap, err := st.InsertSnapshot(ctx, domainID, section, "confirmed", data, hash, "")
		return snap, false, err
	}
	if confirmedErr != nil {
		return store.Snapshot{}, false, confirmedErr
	}
	if confirmed.Hash == hash {
		snap, err := st.InsertSnapshot(ctx, domainID, section, "confirmed", data, hash, "")
		return snap, false, err
	}

	pending, pendingErr := st.LatestSnapshotState(ctx, domainID, section, "pending")
	if pendingErr == nil && pending.Hash == hash {
		snap, err := st.InsertSnapshot(ctx, domainID, section, "confirmed", data, hash, "")
		if err != nil {
			return snap, false, err
		}
		diffs, err := DiffJSON(mustCanonical(section, confirmed.Data), canonical)
		if err == nil {
			for _, d := range diffs {
				if err := st.AddDomainChange(ctx, domainID, section, d.Path, d.Prior, d.Next); err != nil {
					return snap, false, err
				}
			}
		}
		return snap, len(diffs) > 0, err
	}
	if pendingErr != nil && !errors.Is(pendingErr, store.ErrNotFound) {
		return store.Snapshot{}, false, pendingErr
	}
	snap, err := st.InsertSnapshot(ctx, domainID, section, "pending", data, hash, "")
	return snap, false, err
}

func mustCanonical(section string, data json.RawMessage) json.RawMessage {
	canonical, _, err := Canonical(section, data)
	if err != nil {
		return data
	}
	return canonical
}
