package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/flags"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type flagImportResult struct {
	Key        string              `json:"key"`
	Action     string              `json:"action"`
	Type       string              `json:"type,omitempty"`
	SkipReason string              `json:"skipReason,omitempty"`
	Issues     []flags.ImportIssue `json:"issues"`
	Flag       *flags.Flag         `json:"flag,omitempty"`
}

type flagImportResponse struct {
	DryRun    bool               `json:"dryRun"`
	Total     int                `json:"total"`
	Created   int                `json:"created"`
	Updated   int                `json:"updated"`
	Unchanged int                `json:"unchanged"`
	Skipped   int                `json:"skipped"`
	Results   []flagImportResult `json:"results"`
}

const maxFlagImportEntries = 2000

// importFlags imports PostHog feature flag definitions from a JSON export
// (array or {results:[...]}). It is an idempotent upsert by key, supports a
// dry-run preview and reports unsupported constructs instead of dropping them
// silently.
func (h *handlers) importFlags(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	if err != nil {
		fail(c, http.StatusRequestEntityTooLarge, "too_large", "The flag import payload is too large.")
		return
	}
	var req struct {
		Flags  json.RawMessage `json:"flags"`
		DryRun bool            `json:"dryRun"`
	}
	if err := json.Unmarshal(raw, &req); err != nil || len(bytes.TrimSpace(req.Flags)) == 0 {
		fail(c, http.StatusBadRequest, "invalid_json", "Send {\"flags\":[...]} with a PostHog flag export array.")
		return
	}
	entries, err := flags.ParsePostHogEntries(req.Flags)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_export", err.Error())
		return
	}
	if len(entries) > maxFlagImportEntries {
		fail(c, http.StatusBadRequest, "too_many_flags", "Import at most 2000 flags per request.")
		return
	}
	conversions, err := flags.ConvertPostHog(req.Flags)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid_export", err.Error())
		return
	}
	stored, err := h.store.ListFeatureFlags(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load existing flags for the import.")
		return
	}
	existing := make(map[string]flags.Flag, len(stored))
	existingRows := make(map[string]store.FeatureFlag, len(stored))
	for _, row := range stored {
		existing[row.Key] = flagFromStore(row)
		existingRows[row.Key] = row
	}

	resp := flagImportResponse{DryRun: req.DryRun, Total: len(conversions), Results: make([]flagImportResult, 0, len(conversions))}
	for _, conv := range conversions {
		result := flagImportResult{Key: conv.Key, Issues: conv.Issues, SkipReason: conv.Skip}
		if result.Issues == nil {
			result.Issues = []flags.ImportIssue{}
		}
		if conv.Skip != "" {
			result.Action = "skipped"
			resp.Skipped++
			resp.Results = append(resp.Results, result)
			continue
		}
		imported := conv.Flag
		result.Type = imported.Type
		if prev, ok := existing[conv.Key]; ok {
			merged := imported
			merged.Environments = prev.Environments
			if merged.Description == "" {
				merged.Description = prev.Description
			}
			if flags.Comparable(merged) == flags.Comparable(prev) {
				result.Action = "unchanged"
				result.Flag = &merged
				resp.Unchanged++
				resp.Results = append(resp.Results, result)
				continue
			}
			if req.DryRun {
				result.Action = "updated"
				result.Flag = &merged
				resp.Updated++
				resp.Results = append(resp.Results, result)
				continue
			}
			variants, conditions, environments := flagJSONMap(merged)
			updated, err := h.store.UpdateFeatureFlag(c.Request.Context(), store.FeatureFlag{
				ID: existingRows[conv.Key].ID, Key: conv.Key, Name: merged.Name, Description: merged.Description,
				Type: merged.Type, Enabled: merged.Enabled, RolloutPercent: merged.RolloutPercent,
				Variants: json.RawMessage(variants), DefaultVariant: merged.DefaultVariant,
				Conditions: json.RawMessage(conditions), Environments: json.RawMessage(environments),
			})
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update flag "+conv.Key+".")
				return
			}
			result.Action = "updated"
			parsed := flagFromStore(updated)
			result.Flag = &parsed
			resp.Updated++
			h.recordFlagChange(c, conv.Key, "updated", merged)
			resp.Results = append(resp.Results, result)
			continue
		}
		if req.DryRun {
			result.Action = "created"
			result.Flag = &imported
			resp.Created++
			resp.Results = append(resp.Results, result)
			continue
		}
		variants, conditions, environments := flagJSONMap(imported)
		created, err := h.store.CreateFeatureFlag(c.Request.Context(), store.FeatureFlag{
			Key: imported.Key, Name: imported.Name, Description: imported.Description, Type: imported.Type,
			Enabled: imported.Enabled, RolloutPercent: imported.RolloutPercent, Variants: json.RawMessage(variants),
			DefaultVariant: imported.DefaultVariant, Conditions: json.RawMessage(conditions), Environments: json.RawMessage(environments),
		})
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create flag "+conv.Key+".")
			return
		}
		result.Action = "created"
		parsed := flagFromStore(created)
		result.Flag = &parsed
		resp.Created++
		h.recordFlagChange(c, conv.Key, "created", imported)
		resp.Results = append(resp.Results, result)
	}
	c.JSON(http.StatusOK, resp)
}
