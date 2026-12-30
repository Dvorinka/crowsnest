package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/flags"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func flagFromStore(f store.FeatureFlag) flags.Flag {
	out := flags.Flag{
		Key: f.Key, Name: f.Name, Description: f.Description, Type: f.Type,
		Enabled: f.Enabled, RolloutPercent: f.RolloutPercent, DefaultVariant: f.DefaultVariant,
		Variants: []flags.Variant{}, Conditions: []flags.Condition{}, Environments: map[string]flags.EnvironmentRule{},
	}
	_ = json.Unmarshal(f.Variants, &out.Variants)
	_ = json.Unmarshal(f.Conditions, &out.Conditions)
	_ = json.Unmarshal(f.Environments, &out.Environments)
	if out.Variants == nil {
		out.Variants = []flags.Variant{}
	}
	if out.Conditions == nil {
		out.Conditions = []flags.Condition{}
	}
	if out.Environments == nil {
		out.Environments = map[string]flags.EnvironmentRule{}
	}
	return out
}

func flagJSON(f store.FeatureFlag) gin.H {
	parsed := flagFromStore(f)
	return gin.H{
		"id": f.ID, "key": f.Key, "name": f.Name, "description": f.Description, "type": f.Type,
		"enabled": f.Enabled, "rolloutPercent": f.RolloutPercent, "variants": parsed.Variants,
		"defaultVariant": f.DefaultVariant, "conditions": parsed.Conditions, "environments": parsed.Environments,
		"createdAt": f.CreatedAt, "updatedAt": f.UpdatedAt,
	}
}

func flagJSONMap(parsed flags.Flag) (variants, conditions, environments string) {
	v, _ := json.Marshal(parsed.Variants)
	c, _ := json.Marshal(parsed.Conditions)
	e, _ := json.Marshal(parsed.Environments)
	return string(v), string(c), string(e)
}

type flagInput struct {
	Key            string                            `json:"key"`
	Name           string                            `json:"name"`
	Description    string                            `json:"description"`
	Type           string                            `json:"type"`
	Enabled        *bool                             `json:"enabled"`
	RolloutPercent *float64                          `json:"rolloutPercent"`
	Variants       *[]flags.Variant                  `json:"variants"`
	DefaultVariant *string                           `json:"defaultVariant"`
	Conditions     *[]flags.Condition                `json:"conditions"`
	Environments   *map[string]flags.EnvironmentRule `json:"environments"`
}

func (h *handlers) recordFlagChange(c *gin.Context, key, action string, f flags.Flag) {
	if h.db == nil {
		return
	}
	meta, _ := json.Marshal(map[string]any{
		"action": action, "key": key, "type": f.Type, "enabled": f.Enabled, "rolloutPercent": f.RolloutPercent,
		"variants": len(f.Variants),
	})
	if _, err := entity.New(h.db).RecordChangeEvent(c.Request.Context(), entity.ChangeInput{
		Kind: "flag", Title: fmt.Sprintf("Flag %s %s", key, action), Meta: meta,
	}); err != nil && h.log != nil {
		h.log.Warn("record flag change event", "error", err, "flag", key)
	}
}

func (h *handlers) listFlags(c *gin.Context) {
	stored, err := h.store.ListFeatureFlags(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list flags.")
		return
	}
	out := make([]gin.H, 0, len(stored))
	for _, f := range stored {
		out = append(out, flagJSON(f))
	}
	c.JSON(http.StatusOK, gin.H{"flags": out})
}

func (h *handlers) createFlag(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req flagInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the flag definition as JSON.")
		return
	}
	parsed := flags.Flag{
		Key: strings.TrimSpace(req.Key), Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(req.Description),
		Type: strings.TrimSpace(req.Type), DefaultVariant: "false",
		Variants: []flags.Variant{}, Conditions: []flags.Condition{}, Environments: map[string]flags.EnvironmentRule{},
	}
	if parsed.Type == "" {
		parsed.Type = flags.TypeBoolean
	}
	if req.Enabled != nil {
		parsed.Enabled = *req.Enabled
	}
	if req.RolloutPercent != nil {
		parsed.RolloutPercent = *req.RolloutPercent
	}
	if req.Variants != nil {
		parsed.Variants = *req.Variants
	}
	if req.Conditions != nil {
		parsed.Conditions = *req.Conditions
	}
	if req.Environments != nil {
		parsed.Environments = *req.Environments
	}
	if req.DefaultVariant != nil && strings.TrimSpace(*req.DefaultVariant) != "" {
		parsed.DefaultVariant = strings.TrimSpace(*req.DefaultVariant)
	}
	if err := flags.Validate(parsed); err != nil {
		fail(c, http.StatusBadRequest, "invalid_flag", err.Error())
		return
	}
	variants, conditions, environments := flagJSONMap(parsed)
	created, err := h.store.CreateFeatureFlag(c.Request.Context(), store.FeatureFlag{
		Key: parsed.Key, Name: parsed.Name, Description: parsed.Description, Type: parsed.Type, Enabled: parsed.Enabled,
		RolloutPercent: parsed.RolloutPercent, Variants: json.RawMessage(variants), DefaultVariant: parsed.DefaultVariant,
		Conditions: json.RawMessage(conditions), Environments: json.RawMessage(environments),
	})
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "flag_exists", "A flag with that key already exists in this project.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the flag.")
		return
	}
	h.recordFlagChange(c, parsed.Key, "created", parsed)
	c.JSON(http.StatusCreated, gin.H{"flag": flagJSON(created)})
}

func (h *handlers) flagByKey(c *gin.Context) (store.FeatureFlag, bool) {
	f, err := h.store.FeatureFlagByKey(c.Request.Context(), c.Param("key"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That flag does not exist.")
		return store.FeatureFlag{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the flag.")
		return store.FeatureFlag{}, false
	}
	return f, true
}

func (h *handlers) getFlag(c *gin.Context) {
	f, ok := h.flagByKey(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"flag": flagJSON(f)})
}

func (h *handlers) updateFlag(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	existing, ok := h.flagByKey(c)
	if !ok {
		return
	}
	parsed := flagFromStore(existing)
	var req flagInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the flag fields to change.")
		return
	}
	if req.Name != "" {
		parsed.Name = strings.TrimSpace(req.Name)
	}
	if req.Description != "" {
		parsed.Description = strings.TrimSpace(req.Description)
	}
	if req.Type != "" {
		parsed.Type = strings.TrimSpace(req.Type)
	}
	if req.Enabled != nil {
		parsed.Enabled = *req.Enabled
	}
	if req.RolloutPercent != nil {
		parsed.RolloutPercent = *req.RolloutPercent
	}
	if req.Variants != nil {
		parsed.Variants = *req.Variants
	}
	if req.Conditions != nil {
		parsed.Conditions = *req.Conditions
	}
	if req.Environments != nil {
		parsed.Environments = *req.Environments
	}
	if req.DefaultVariant != nil {
		parsed.DefaultVariant = strings.TrimSpace(*req.DefaultVariant)
	}
	if parsed.Type == flags.TypeBoolean {
		if parsed.DefaultVariant != "true" {
			parsed.DefaultVariant = "false"
		}
		parsed.Variants = []flags.Variant{}
	}
	if err := flags.Validate(parsed); err != nil {
		fail(c, http.StatusBadRequest, "invalid_flag", err.Error())
		return
	}
	variants, conditions, environments := flagJSONMap(parsed)
	updated, err := h.store.UpdateFeatureFlag(c.Request.Context(), store.FeatureFlag{
		ID: existing.ID, Key: existing.Key, Name: parsed.Name, Description: parsed.Description, Type: parsed.Type,
		Enabled: parsed.Enabled, RolloutPercent: parsed.RolloutPercent, Variants: json.RawMessage(variants),
		DefaultVariant: parsed.DefaultVariant, Conditions: json.RawMessage(conditions), Environments: json.RawMessage(environments),
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the flag.")
		return
	}
	h.recordFlagChange(c, existing.Key, "updated", parsed)
	c.JSON(http.StatusOK, gin.H{"flag": flagJSON(updated)})
}

func (h *handlers) deleteFlag(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	f, ok := h.flagByKey(c)
	if !ok {
		return
	}
	if err := h.store.DeleteFeatureFlag(c.Request.Context(), f.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the flag.")
		return
	}
	h.recordFlagChange(c, f.Key, "deleted", flagFromStore(f))
	c.JSON(http.StatusOK, gin.H{"ok": true, "key": f.Key})
}

// getFlagDefinitions returns the local-evaluation payload for server SDKs:
// every flag definition in the resolved project.
func (h *handlers) getFlagDefinitions(c *gin.Context) {
	stored, err := h.store.ListFeatureFlags(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load flag definitions.")
		return
	}
	defs := make([]flags.Flag, 0, len(stored))
	for _, f := range stored {
		defs = append(defs, flagFromStore(f))
	}
	c.JSON(http.StatusOK, gin.H{"flags": defs, "count": len(defs)})
}

// ---------- experiments ----------

type experimentInput struct {
	Name      string `json:"name"`
	FlagKey   string `json:"flagKey"`
	GoalEvent string `json:"goalEvent"`
	MinSample *int   `json:"minSample"`
}

func (h *handlers) listExperiments(c *gin.Context) {
	rows, err := h.store.ListExperiments(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list experiments.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"experiments": rows})
}

func validateExperiment(e *store.Experiment) error {
	e.Name = strings.TrimSpace(e.Name)
	e.FlagKey = strings.TrimSpace(e.FlagKey)
	e.GoalEvent = strings.TrimSpace(e.GoalEvent)
	if e.Name == "" || len([]rune(e.Name)) > 120 {
		return errors.New("name must be 1-120 characters")
	}
	if e.FlagKey == "" {
		return errors.New("flagKey is required")
	}
	if e.GoalEvent == "" || len([]rune(e.GoalEvent)) > 200 {
		return errors.New("goalEvent must be 1-200 characters")
	}
	if e.MinSample < 1 || e.MinSample > 100000 {
		return errors.New("minSample must be between 1 and 100000")
	}
	return nil
}

func (h *handlers) createExperiment(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req experimentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the experiment fields as JSON.")
		return
	}
	e := store.Experiment{Name: req.Name, FlagKey: req.FlagKey, GoalEvent: req.GoalEvent, MinSample: flags.DefaultMinSample}
	if req.MinSample != nil {
		e.MinSample = *req.MinSample
	}
	if err := validateExperiment(&e); err != nil {
		fail(c, http.StatusBadRequest, "invalid_experiment", err.Error())
		return
	}
	if _, err := h.store.FeatureFlagByKey(c.Request.Context(), e.FlagKey); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "invalid_experiment", "Choose an existing flag for this experiment.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the flag.")
		return
	}
	created, err := h.store.CreateExperiment(c.Request.Context(), e)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the experiment.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"experiment": created})
}

func (h *handlers) experimentByID(c *gin.Context) (store.Experiment, bool) {
	e, err := h.store.ExperimentByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That experiment does not exist.")
		return store.Experiment{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the experiment.")
		return store.Experiment{}, false
	}
	return e, true
}

func (h *handlers) getExperiment(c *gin.Context) {
	e, ok := h.experimentByID(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"experiment": e})
}

func (h *handlers) updateExperiment(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	existing, ok := h.experimentByID(c)
	if !ok {
		return
	}
	var req experimentInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the experiment fields to change.")
		return
	}
	if req.Name != "" {
		existing.Name = req.Name
	}
	if req.FlagKey != "" {
		existing.FlagKey = req.FlagKey
	}
	if req.GoalEvent != "" {
		existing.GoalEvent = req.GoalEvent
	}
	if req.MinSample != nil {
		existing.MinSample = *req.MinSample
	}
	if err := validateExperiment(&existing); err != nil {
		fail(c, http.StatusBadRequest, "invalid_experiment", err.Error())
		return
	}
	if _, err := h.store.FeatureFlagByKey(c.Request.Context(), existing.FlagKey); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "invalid_experiment", "Choose an existing flag for this experiment.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check the flag.")
		return
	}
	updated, err := h.store.UpdateExperiment(c.Request.Context(), existing)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the experiment.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"experiment": updated})
}

func (h *handlers) deleteExperiment(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	e, ok := h.experimentByID(c)
	if !ok {
		return
	}
	if err := h.store.DeleteExperiment(c.Request.Context(), e.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the experiment.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "id": e.ID})
}

func (h *handlers) getExperimentResults(c *gin.Context) {
	e, ok := h.experimentByID(c)
	if !ok {
		return
	}
	storedFlag, err := h.store.FeatureFlagByKey(c.Request.Context(), e.FlagKey)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "The experiment flag no longer exists.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the experiment flag.")
		return
	}
	counts, err := h.store.ExperimentExposureCounts(c.Request.Context(), e.FlagKey, e.GoalEvent)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compute experiment results.")
		return
	}
	flagDef := flagFromStore(storedFlag)
	known := map[string]bool{}
	for _, c := range counts {
		known[c.Key] = true
	}
	for _, v := range flagDef.Variants {
		if !known[v.Key] {
			counts = append(counts, flags.VariantCounts{Key: v.Key})
		}
	}
	if flagDef.DefaultVariant != "" && !known[flagDef.DefaultVariant] && flagDef.Type == flags.TypeMultivariate {
		counts = append(counts, flags.VariantCounts{Key: flagDef.DefaultVariant})
	}
	result := flags.Analyze(counts, e.MinSample)
	c.JSON(http.StatusOK, gin.H{"experiment": e, "flag": flagJSON(storedFlag), "results": result})
}

// ---------- PostHog decide/flags evaluation ----------

type posthogDecideInput struct {
	Token            string                    `json:"token"`
	APIKey           string                    `json:"api_key"`
	DistinctID       string                    `json:"distinct_id"`
	Environment      string                    `json:"environment"`
	PersonProperties map[string]any            `json:"person_properties"`
	Properties       map[string]any            `json:"properties"`
	Groups           map[string]any            `json:"groups"`
	GroupProperties  map[string]map[string]any `json:"group_properties"`
}

func decideGroupProperties(in posthogDecideInput) map[string]map[string]any {
	out := map[string]map[string]any{}
	for groupType, props := range in.GroupProperties {
		out[groupType] = props
	}
	for groupType, raw := range in.Groups {
		if out[groupType] != nil {
			continue
		}
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if nested, ok := m["properties"].(map[string]any); ok {
			out[groupType] = nested
		} else {
			out[groupType] = m
		}
	}
	return out
}

func (h *handlers) posthogDecide(c *gin.Context) {
	base := gin.H{
		"featureFlags": gin.H{}, "featureFlagPayloads": gin.H{}, "flags": gin.H{},
		"errorsWhileComputingFlags": false, "sessionRecording": true,
		"sessionRecordingConfig": gin.H{
			"maskAllInputs": true, "maskTextSelector": "*", "blockSelector": "[data-sensitive]",
		},
		"supportedCompression": []string{"gzip", "gzip-js", "lz64"}, "autocapture_opt_out": true,
	}
	token := firstNonEmpty(c.Query("token"), c.Query("api_key"))
	var in posthogDecideInput
	if c.Request.Method == http.MethodPost && c.Request.Body != nil {
		raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
		if err != nil {
			fail(c, http.StatusRequestEntityTooLarge, "too_large", "The decide payload is too large.")
			return
		}
		if len(strings.TrimSpace(string(raw))) > 0 {
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.UseNumber()
			if err := dec.Decode(&in); err != nil {
				fail(c, http.StatusBadRequest, "invalid_body", "Send the decide payload as a JSON object.")
				return
			}
		}
	}
	token = firstNonEmpty(token, in.Token, in.APIKey, tokenFromHeaders(c))
	if token == "" {
		c.JSON(http.StatusOK, base)
		return
	}
	if !strings.HasPrefix(token, "cni_") && !strings.HasPrefix(token, "cn_") {
		c.JSON(http.StatusOK, base)
		return
	}
	resolved, ok := h.ingestKey(c, token, "events")
	if !ok {
		return
	}
	ingestCtx := store.WithProject(store.WithWorkspace(c.Request.Context(), resolved.WorkspaceID), resolved.ProjectID)
	mod, err := h.store.ProjectModuleByModule(ingestCtx, "flags")
	if err != nil || !mod.Enabled {
		c.JSON(http.StatusOK, base)
		return
	}
	storedFlags, err := h.store.ListFeatureFlags(ingestCtx)
	if err != nil {
		base["errorsWhileComputingFlags"] = true
		c.JSON(http.StatusOK, base)
		return
	}
	personProps := in.PersonProperties
	if len(personProps) == 0 {
		personProps = in.Properties
	}
	environment := strings.TrimSpace(firstNonEmpty(in.Environment, c.Query("environment")))
	if environment == "" {
		environment = "production"
	}
	distinctID := strings.TrimSpace(in.DistinctID)
	if distinctID == "" && personProps != nil {
		if v, ok := personProps["distinct_id"].(string); ok {
			distinctID = strings.TrimSpace(v)
		}
	}
	groups := decideGroupProperties(in)
	featureFlags := gin.H{}
	flagObjects := gin.H{}
	payloads := gin.H{}
	for _, sf := range storedFlags {
		f := flagFromStore(sf)
		res := flags.Evaluate(f, flags.EvalInput{
			DistinctID: distinctID, Environment: environment, PersonProperties: personProps, Groups: groups,
		})
		reason := gin.H{"code": res.Reason.Code}
		if res.Reason.Description != "" {
			reason["description"] = res.Reason.Description
		}
		if res.Reason.ConditionIndex != nil {
			reason["condition_index"] = *res.Reason.ConditionIndex
		}
		var variant any
		if f.Type == flags.TypeMultivariate && res.Variant != "" {
			variant = res.Variant
		}
		metadata := gin.H{}
		if len(res.Payload) > 0 {
			var payload any
			if json.Unmarshal(res.Payload, &payload) == nil {
				metadata["payload"] = payload
				payloads[f.Key] = payload
			}
		}
		flagObjects[f.Key] = gin.H{
			"key": f.Key, "enabled": res.Enabled, "variant": variant, "reason": reason, "metadata": metadata,
		}
		featureFlags[f.Key] = res.Value
		if distinctID != "" {
			variantValue := "false"
			switch v := res.Value.(type) {
			case bool:
				variantValue = strconv.FormatBool(v)
			case string:
				variantValue = v
			}
			if err := h.store.RecordFlagExposure(ingestCtx, f.Key, variantValue, distinctID); err != nil && h.log != nil {
				h.log.Warn("record flag exposure", "error", err, "flag", f.Key)
			}
		}
	}
	base["featureFlags"] = featureFlags
	base["flags"] = flagObjects
	base["featureFlagPayloads"] = payloads
	c.JSON(http.StatusOK, base)
}
