package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (s *server) addSettingsReadTools(out *sdkmcp.Server) {
	if s.access.Settings == nil {
		return
	}
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "get_settings", Title: "Get runtime settings", Annotations: readOnlyAnnotations("Get runtime settings"),
		Description: "Read effective runtime settings with source badges (override, env, default), restart markers and managed ENV sync state. Secret values are never returned; responses only report whether a secret is set. Optional key or group filters the list. Schema metadata is also available as the crowsnest://settings/schema resource.",
		InputSchema: schemaWithExample(schemaObj(map[string]any{
			"key":   propStr("optional setting key such as CROWSNEST_DNS_RESOLVER"),
			"group": propStr("optional registry group such as network, metrics, ingest"),
		}, nil), map[string]any{"key": "CROWSNEST_DNS_RESOLVER"}),
	}, s.getSettings)
}

func (s *server) addSettingsWriteTools(out *sdkmcp.Server) {
	if s.access.Settings == nil {
		return
	}
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "update_setting", Title: "Update runtime setting", Annotations: writeAnnotations("Update runtime setting", false),
		Description: "Preview or save one runtime setting override. Without confirm=true it returns a validated preview and writes nothing. With confirm=true it requires the settings:write scope and an owner or admin workspace role, stores the override sealed, applies it immediately when hot-reloadable (otherwise reports restartRequired) and reconciles the managed ENV file. Secret values are write-only and never echoed. Bootstrap-only ENV variables are rejected.",
		InputSchema: schemaWithExample(schemaObj(map[string]any{
			"key":     propStr("setting key (ENV name) from the schema resource, e.g. CROWSNEST_DNS_RESOLVER"),
			"value":   propStr("new value as text; booleans and numbers are accepted as strings"),
			"confirm": propBool("must be true to save the override; omit to receive a preview"),
		}, []string{"key", "value"}), map[string]any{
			"key": "CROWSNEST_DNS_RESOLVER", "value": "9.9.9.9:53", "confirm": false,
		}),
	}, s.updateSetting)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "reset_setting", Title: "Reset runtime setting", Annotations: writeAnnotations("Reset runtime setting", true),
		Description: "Preview or remove one persisted runtime setting override and its managed ENV entry so ENV or the schema default applies again. Without confirm=true it returns a preview. Requires settings:write and an owner or admin workspace role.",
		InputSchema: schemaWithExample(schemaObj(map[string]any{
			"key":     propStr("setting key to unset"),
			"confirm": propBool("must be true to remove the override; omit to receive a preview"),
		}, []string{"key"}), map[string]any{"key": "CROWSNEST_DNS_RESOLVER", "confirm": false}),
	}, s.resetSetting)
	sdkmcp.AddTool(out, &sdkmcp.Tool{
		Name: "sync_settings_env", Title: "Sync managed ENV file", Annotations: writeAnnotations("Sync managed ENV file", true),
		Description: "Preview or repair drift between persisted runtime setting overrides and the managed ENV file. Without confirm=true it reports drift only (same as dry-run). With confirm=true it rewrites drifted or missing managed entries atomically with a 0600 file and backup. Requires settings:write and an owner or admin workspace role.",
		InputSchema: schemaWithExample(schemaObj(map[string]any{
			"confirm": propBool("must be true to repair the managed ENV file; omit to report drift only"),
			"dryRun":  propBool("report drift only, even with confirm=true"),
		}, nil), map[string]any{"confirm": false}),
	}, s.syncSettingsEnv)
}

type getSettingsInput struct {
	Key   string `json:"key,omitempty" jsonschema:"optional setting key"`
	Group string `json:"group,omitempty" jsonschema:"optional registry group"`
}

func (s *server) getSettings(ctx context.Context, _ *sdkmcp.CallToolRequest, in getSettingsInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeRead(ctx, "settings:read", ""); err != nil {
		return nil, nil, err
	}
	if s.access.Settings == nil {
		return nil, nil, fmt.Errorf("settings are unavailable")
	}
	key := strings.TrimSpace(in.Key)
	group := strings.TrimSpace(in.Group)
	if key != "" {
		entry, err := s.access.Settings.Get(ctx, key)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, fmt.Errorf("setting %s does not exist", key)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("could not load setting %s", key)
		}
		return nil, map[string]any{"settings": []settings.Entry{entry}, "count": 1, "envSync": s.access.Settings.EnvSyncStatus(), "uiUrl": s.uiURL("/settings?tab=runtime")}, nil
	}
	snap, err := s.access.Settings.Snapshot(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("could not load runtime settings")
	}
	entries := make([]settings.Entry, 0, len(snap.Settings))
	for _, e := range snap.Settings {
		if group != "" && e.Group != group {
			continue
		}
		entries = append(entries, e)
	}
	return nil, map[string]any{
		"settings": entries, "count": len(entries), "envSync": snap.EnvSync,
		"restartRequired": snap.RestartRequired, "bootstrapOnly": snap.BootstrapOnly,
		"uiUrl": s.uiURL("/settings?tab=runtime"),
	}, nil
}

type updateSettingInput struct {
	Key     string `json:"key" jsonschema:"setting key"`
	Value   string `json:"value" jsonschema:"new value"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true to save"`
}

func (s *server) settingsActor() settings.Actor {
	actor := settings.Actor{Type: s.access.Actor.Type, ID: s.access.Actor.ID}
	if actor.Type == "" {
		actor.Type = "mcp"
	}
	return actor
}

func (s *server) auditSettingsMCP(ctx context.Context, tool string, extra map[string]any) {
	if s.store == nil {
		return
	}
	payload := map[string]any{
		"tool": tool, "actorType": s.access.Actor.Type, "actorId": s.access.Actor.ID,
		"userId": s.access.UserID, "projectId": s.access.ProjectID,
	}
	for k, v := range extra {
		payload[k] = v
	}
	projectID := s.access.ProjectID
	if projectID == "" {
		projectID = store.DefaultProjectID
	}
	_ = s.store.QueueEvent(ctx, "mcp.write", "project", projectID, payload)
	_ = s.store.QueueEvent(ctx, "settings.update", "project", projectID, payload)
}

func settingsChangesPayload(res settings.SetResult) []map[string]any {
	changes := make([]map[string]any, 0, len(res.Applied))
	for _, ch := range res.Applied {
		item := map[string]any{
			"key": ch.Key, "type": ch.Type, "group": ch.Group, "secret": ch.Secret, "changed": ch.Changed,
			"previousSource": ch.PreviousSource, "source": ch.Source,
			"hotReload": ch.HotReload, "restartRequired": ch.RestartRequired,
		}
		if ch.PreviousValue != nil {
			item["previousValue"] = *ch.PreviousValue
		}
		if ch.Value != nil {
			item["value"] = *ch.Value
		}
		changes = append(changes, item)
	}
	return changes
}

func (s *server) updateSetting(ctx context.Context, _ *sdkmcp.CallToolRequest, in updateSettingInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "settings:write", ""); err != nil {
		return nil, nil, err
	}
	if err := s.requireRole("owner", "admin"); err != nil {
		return nil, nil, err
	}
	if s.access.Settings == nil {
		return nil, nil, fmt.Errorf("settings are unavailable")
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return nil, nil, fmt.Errorf("key is required")
	}
	values := map[string]string{key: in.Value}
	if !in.Confirm {
		res, err := s.access.Settings.Preview(ctx, values)
		if err != nil {
			return nil, nil, settingsToolError(err)
		}
		return nil, map[string]any{
			"preview": true, "confirmationRequired": true, "action": "update_setting",
			"changes": settingsChangesPayload(res), "restartRequired": res.RestartRequired,
			"envSync": res.EnvSync,
			"effect":  "Nothing is written until confirm=true is supplied. Values apply immediately when hot-reloadable and the managed ENV file is updated.",
			"uiUrl":   s.uiURL("/settings?tab=runtime"),
		}, nil
	}
	res, err := s.access.Settings.Set(ctx, values, s.settingsActor())
	if err != nil {
		return nil, nil, settingsToolError(err)
	}
	s.auditSettingsMCP(ctx, "update_setting", map[string]any{
		"runtimeKey": key, "source": "override", "restartRequired": res.RestartRequired,
	})
	return nil, map[string]any{
		"applied": settingsChangesPayload(res), "restartRequired": res.RestartRequired,
		"envSync": res.EnvSync, "uiUrl": s.uiURL("/settings?tab=runtime"),
	}, nil
}

type resetSettingInput struct {
	Key     string `json:"key" jsonschema:"setting key"`
	Confirm bool   `json:"confirm,omitempty" jsonschema:"must be true to reset"`
}

func (s *server) resetSetting(ctx context.Context, _ *sdkmcp.CallToolRequest, in resetSettingInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "settings:write", ""); err != nil {
		return nil, nil, err
	}
	if err := s.requireRole("owner", "admin"); err != nil {
		return nil, nil, err
	}
	if s.access.Settings == nil {
		return nil, nil, fmt.Errorf("settings are unavailable")
	}
	key := strings.TrimSpace(in.Key)
	entry, err := s.access.Settings.Get(ctx, key)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, fmt.Errorf("setting %s does not exist", key)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("could not load setting %s", key)
	}
	if !in.Confirm {
		return nil, map[string]any{
			"preview": true, "confirmationRequired": true, "action": "reset_setting",
			"key": entry.Key, "overrideSet": entry.OverrideSet, "source": entry.Source, "secret": entry.Secret,
			"effect": "Resetting removes the explicit override and managed ENV entry so ENV or the default applies again. Re-run with confirm=true to apply.",
			"uiUrl":  s.uiURL("/settings?tab=runtime"),
		}, nil
	}
	res, err := s.access.Settings.Unset(ctx, key, s.settingsActor())
	if err != nil {
		return nil, nil, settingsToolError(err)
	}
	s.auditSettingsMCP(ctx, "reset_setting", map[string]any{"runtimeKey": res.Key, "runtimeUnset": true, "removed": res.Removed})
	return nil, map[string]any{"key": res.Key, "removed": res.Removed, "envSync": res.EnvSync, "uiUrl": s.uiURL("/settings?tab=runtime")}, nil
}

type syncSettingsEnvInput struct {
	Confirm bool `json:"confirm,omitempty" jsonschema:"must be true to repair the managed ENV file"`
	DryRun  bool `json:"dryRun,omitempty" jsonschema:"report drift only"`
}

func (s *server) syncSettingsEnv(ctx context.Context, _ *sdkmcp.CallToolRequest, in syncSettingsEnvInput) (*sdkmcp.CallToolResult, map[string]any, error) {
	if err := s.authorizeWrite(ctx, "settings:write", ""); err != nil {
		return nil, nil, err
	}
	if err := s.requireRole("owner", "admin"); err != nil {
		return nil, nil, err
	}
	if s.access.Settings == nil {
		return nil, nil, fmt.Errorf("settings are unavailable")
	}
	if !in.Confirm || in.DryRun {
		res, err := s.access.Settings.Diff(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("could not read managed ENV file")
		}
		return nil, map[string]any{
			"preview": true, "confirmationRequired": !in.Confirm, "action": "sync_settings_env",
			"drifted": res.Changed, "items": res.Items, "envSync": res.EnvSync,
			"effect": "Syncing rewrites drifted or missing managed ENV entries from persisted overrides with a 0600 file and backup. Re-run with confirm=true to repair.",
			"uiUrl":  s.uiURL("/settings?tab=runtime"),
		}, nil
	}
	res, err := s.access.Settings.Sync(ctx, false)
	if err != nil {
		return nil, nil, fmt.Errorf("could not sync managed ENV file")
	}
	s.auditSettingsMCP(ctx, "sync_settings_env", map[string]any{
		"runtimeEnvSync": res.EnvSync.Status, "repaired": append([]string(nil), res.Repaired...),
	})
	return nil, map[string]any{"repaired": res.Repaired, "items": res.Items, "envSync": res.EnvSync, "uiUrl": s.uiURL("/settings?tab=runtime")}, nil
}

func settingsToolError(err error) error {
	var invalid *settings.InvalidError
	if errors.As(err, &invalid) {
		return fmt.Errorf("%s", invalid.Error())
	}
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("setting does not exist")
	}
	return fmt.Errorf("settings change could not be completed")
}

func (s *server) addSettingsResources(out *sdkmcp.Server) {
	if s.access.Settings == nil {
		return
	}
	out.AddResource(&sdkmcp.Resource{
		URI: "crowsnest://settings/schema", Name: "settings-schema", Title: "Runtime settings schema",
		Description: "Typed runtime settings registry: keys, types, defaults, groups, validation, hot/restart behavior, secret flags and bootstrap-only ENV exceptions",
		MIMEType:    "application/json",
	}, s.readSettingsSchemaResource)
}

func (s *server) readSettingsSchemaResource(ctx context.Context, req *sdkmcp.ReadResourceRequest) (*sdkmcp.ReadResourceResult, error) {
	if err := s.authorizeRead(ctx, "settings:read", ""); err != nil {
		return nil, err
	}
	if s.access.Settings == nil {
		return nil, fmt.Errorf("settings are unavailable")
	}
	schema := s.access.Settings.Schema()
	return jsonResource(req.Params.URI, map[string]any{
		"groups": schema.Groups, "settings": schema.Settings, "bootstrapOnly": schema.BootstrapOnly,
	})
}
