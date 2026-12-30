package flags

import (
	"encoding/json"
	"strings"
	"testing"
)

func convertOne(t *testing.T, export string) Conversion {
	t.Helper()
	conv, err := ConvertPostHog([]byte(export))
	if err != nil {
		t.Fatalf("ConvertPostHog error: %v", err)
	}
	if len(conv) != 1 {
		t.Fatalf("expected 1 conversion, got %d", len(conv))
	}
	return conv[0]
}

func hasIssue(conv Conversion, code string) bool {
	for _, issue := range conv.Issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestParsePostHogEntriesShapes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"array", `[{"key":"a"},{"key":"b"}]`, 2},
		{"results wrapper", `{"results":[{"key":"a"}],"count":1}`, 1},
		{"flags wrapper", `{"flags":[{"key":"a"},{"key":"b"}]}`, 2},
		{"single object", `{"key":"a","name":"A"}`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := ParsePostHogEntries([]byte(tc.in))
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if len(entries) != tc.want {
				t.Fatalf("entries = %d, want %d", len(entries), tc.want)
			}
		})
	}
	for _, bad := range []string{"", "   ", "nope", `{"foo":1}`, `[`} {
		if _, err := ParsePostHogEntries([]byte(bad)); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestConvertPostHogBooleanWithConditionsAndRollout(t *testing.T) {
	conv := convertOne(t, `[{
		"id": 1, "key": "new-checkout", "name": "New checkout", "description": "Checkout rewrite",
		"active": true, "deleted": false,
		"filters": {
			"groups": [{
				"rollout_percentage": 50,
				"properties": [
					{"key": "plan", "operator": "exact", "value": "pro", "type": "person"},
					{"key": "seats", "operator": "gte", "value": 5, "type": "person"},
					{"key": "beta", "operator": "is_set", "type": "person"},
					{"key": "company", "operator": "is_not", "value": "acme", "type": "group", "group_type_index": 0}
				]
			}]
		}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s (%v)", conv.Skip, conv.Issues)
	}
	f := conv.Flag
	if f.Key != "new-checkout" || f.Name != "New checkout" || f.Description != "Checkout rewrite" {
		t.Fatalf("identity mismatch: %+v", f)
	}
	if f.Type != TypeBoolean || !f.Enabled || f.RolloutPercent != 50 || f.DefaultVariant != "false" {
		t.Fatalf("boolean mapping mismatch: %+v", f)
	}
	if len(f.Variants) != 0 {
		t.Fatalf("boolean flag variants = %v", f.Variants)
	}
	if len(f.Conditions) != 4 {
		t.Fatalf("conditions = %+v", f.Conditions)
	}
	if f.Conditions[0].Property != "plan" || f.Conditions[0].Operator != "equals" || f.Conditions[0].Value != "pro" {
		t.Fatalf("condition[0] = %+v", f.Conditions[0])
	}
	if f.Conditions[1].Operator != "gte" || f.Conditions[1].Value != float64(5) {
		t.Fatalf("condition[1] = %+v", f.Conditions[1])
	}
	if f.Conditions[2].Operator != "is_set" || f.Conditions[2].Value != nil {
		t.Fatalf("condition[2] = %+v", f.Conditions[2])
	}
	if f.Conditions[3].Operator != "not_equals" || f.Conditions[3].GroupType != "0" {
		t.Fatalf("condition[3] = %+v", f.Conditions[3])
	}
	if len(conv.Issues) != 0 {
		t.Fatalf("unexpected issues: %+v", conv.Issues)
	}
}

func TestConvertPostHogMultivariateNormalizesVariantsAndPayloads(t *testing.T) {
	conv := convertOne(t, `[{
		"key": "pricing", "name": "Pricing", "active": true,
		"filters": {
			"groups": [{"rollout_percentage": 100, "properties": []}],
			"multivariate": {
				"variants": [
					{"key": "control", "name": "Control", "rollout_percentage": 30},
					{"key": "test", "name": "Test", "rollout_percentage": 30}
				]
			},
			"payloads": {"control": {"price": 10}, "test": "12", "ghost": true}
		}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s", conv.Skip)
	}
	f := conv.Flag
	if f.Type != TypeMultivariate || f.DefaultVariant != "control" {
		t.Fatalf("multivariate mapping = %+v", f)
	}
	if len(f.Variants) != 2 {
		t.Fatalf("variants = %+v", f.Variants)
	}
	if f.Variants[0].RolloutPercent != 50 || f.Variants[1].RolloutPercent != 50 {
		t.Fatalf("normalized variants = %+v", f.Variants)
	}
	if string(f.Variants[0].Payload) != `{"price": 10}` {
		t.Fatalf("control payload = %s", f.Variants[0].Payload)
	}
	if string(f.Variants[1].Payload) != `"12"` {
		t.Fatalf("test payload = %s", f.Variants[1].Payload)
	}
	if !hasIssue(conv, IssuePayloadUnknown) {
		t.Fatalf("expected unknown payload warning: %+v", conv.Issues)
	}
	// Normalized variants must validate and evaluate deterministically.
	if err := Validate(f); err != nil {
		t.Fatalf("converted flag invalid: %v", err)
	}
}

func TestConvertPostHogNormalizationRounding(t *testing.T) {
	conv := convertOne(t, `[{
		"key": "odds", "active": true,
		"filters": {"groups": [{"rollout_percentage": 100}], "multivariate": {"variants": [
			{"key": "a", "rollout_percentage": 33.333},
			{"key": "b", "rollout_percentage": 33.333},
			{"key": "c", "rollout_percentage": 33.334}
		]}}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s", conv.Skip)
	}
	total := 0.0
	for _, v := range conv.Flag.Variants {
		total += v.RolloutPercent
	}
	if total < 99.99 || total > 100.01 {
		t.Fatalf("normalized total = %v (%+v)", total, conv.Flag.Variants)
	}
}

func TestConvertPostHogSkipsUnsupportedConstructs(t *testing.T) {
	export := `[
		{"key": "deleted-flag", "deleted": true, "active": true},
		{"key": "Bad Key", "active": true},
		{"key": "no-operator", "active": true, "filters": {"groups": [{"rollout_percentage": 100, "properties": [{"key": "email", "operator": "not_regex", "value": ".*@test", "type": "person"}]}]}},
		{"key": "cohort-flag", "active": true, "filters": {"groups": [{"rollout_percentage": 100, "properties": [{"key": "cohort", "operator": "exact", "value": 1, "type": "cohort"}]}]}},
		{"key": "zero-rollout", "active": true, "filters": {"groups": [{"rollout_percentage": 100}], "multivariate": {"variants": [{"key": "a", "rollout_percentage": 0}, {"key": "b", "rollout_percentage": 0}]}}},
		{"key": "bad-regex", "active": true, "filters": {"groups": [{"rollout_percentage": 100, "properties": [{"key": "email", "operator": "regex", "value": "[unclosed", "type": "person"}]}]}},
		{"key": "ok-flag", "active": true, "filters": {"groups": [{"rollout_percentage": 100}]}}
	]`
	conv, err := ConvertPostHog([]byte(export))
	if err != nil {
		t.Fatalf("ConvertPostHog: %v", err)
	}
	if len(conv) != 7 {
		t.Fatalf("conversions = %d", len(conv))
	}
	wantSkip := map[string]string{
		"deleted-flag": IssueDeleted,
		"Bad Key":      IssueInvalidKey,
		"no-operator":  IssueUnsupported,
		"cohort-flag":  IssueUnsupported,
		"zero-rollout": IssueZeroVariantRollout,
		"bad-regex":    IssueInvalidFlag,
	}
	for _, c := range conv {
		if want, ok := wantSkip[c.Key]; ok {
			if c.Skip != want {
				t.Errorf("%s skip = %q, want %q (issues %+v)", c.Key, c.Skip, want, c.Issues)
			}
		}
	}
	if conv[6].Skip != "" || conv[6].Flag.Key != "ok-flag" {
		t.Fatalf("ok-flag should import: %+v", conv[6])
	}
}

func TestConvertPostHogWarningsAndDefaults(t *testing.T) {
	conv := convertOne(t, `[{
		"key": "warn-flag",
		"name": "`+strings.Repeat("n", 140)+`",
		"active": true,
		"filters": {"groups": [
			{"rollout_percentage": 150, "properties": [{"key": "email", "operator": "icontains", "value": "@corp", "type": "person"}]},
			{"rollout_percentage": 10}
		]}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s", conv.Skip)
	}
	for _, code := range []string{IssueNameTruncated, IssueRolloutClamped, IssueExtraGroups, IssueCaseInsensitive} {
		if !hasIssue(conv, code) {
			t.Errorf("missing issue %s in %+v", code, conv.Issues)
		}
	}
	if conv.Flag.RolloutPercent != 100 {
		t.Fatalf("clamped rollout = %v", conv.Flag.RolloutPercent)
	}
	if len([]rune(conv.Flag.Name)) != 120 {
		t.Fatalf("name length = %d", len([]rune(conv.Flag.Name)))
	}
	if len(conv.Flag.Conditions) != 1 || conv.Flag.Conditions[0].Operator != "contains" {
		t.Fatalf("conditions = %+v", conv.Flag.Conditions)
	}
}

func TestConvertPostHogSingleVariantAndMissingActive(t *testing.T) {
	conv := convertOne(t, `[{
		"key": "solo", "name": "",
		"filters": {"groups": [{"rollout_percentage": 100}], "multivariate": {"variants": [{"key": "only", "rollout_percentage": 100}]}}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s", conv.Skip)
	}
	if conv.Flag.Type != TypeBoolean || conv.Flag.Enabled || conv.Flag.Name != "solo" {
		t.Fatalf("flag = %+v", conv.Flag)
	}
	if !hasIssue(conv, IssueSingleVariant) || !hasIssue(conv, IssueActiveDefaulted) {
		t.Fatalf("issues = %+v", conv.Issues)
	}
}

func TestConvertPostHogPayloadTooLargeDropped(t *testing.T) {
	big := `"` + strings.Repeat("x", 5000) + `"`
	conv := convertOne(t, `[{
		"key": "big-payload", "active": true,
		"filters": {"groups": [{"rollout_percentage": 100}], "multivariate": {"variants": [
			{"key": "a", "rollout_percentage": 50},
			{"key": "b", "rollout_percentage": 50}
		]}, "payloads": {"a": `+big+`}}
	}]`)
	if conv.Skip != "" {
		t.Fatalf("unexpected skip: %s", conv.Skip)
	}
	if !hasIssue(conv, IssuePayloadTooLarge) {
		t.Fatalf("expected payload warning: %+v", conv.Issues)
	}
	if len(conv.Flag.Variants[0].Payload) != 0 {
		t.Fatalf("payload should be dropped, got %d bytes", len(conv.Flag.Variants[0].Payload))
	}
}

func TestConvertPostHogDuplicateKeyAndLegacyRollout(t *testing.T) {
	conv, err := ConvertPostHog([]byte(`[
		{"key": "dup", "active": true, "rollout_percentage": 25, "filters": null},
		{"key": "dup", "active": false}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(conv) != 2 {
		t.Fatalf("conversions = %d", len(conv))
	}
	if conv[0].Skip != "" || conv[0].Flag.RolloutPercent != 25 {
		t.Fatalf("first duplicate = %+v", conv[0])
	}
	if conv[1].Skip != IssueDuplicateInExport {
		t.Fatalf("second duplicate skip = %q", conv[1].Skip)
	}
}

func TestComparableDetectsSemanticChange(t *testing.T) {
	base := Flag{Key: "x", Name: "X", Type: TypeBoolean, Enabled: true, RolloutPercent: 50, DefaultVariant: "false",
		Variants: []Variant{}, Conditions: []Condition{{Property: "plan", Operator: "equals", Value: "pro"}}, Environments: map[string]EnvironmentRule{}}
	same := base
	same.Key = "other-key" // key/id are not part of comparability
	if Comparable(base) != Comparable(same) {
		t.Fatal("key change should not affect comparability")
	}
	changed := base
	changed.RolloutPercent = 75
	if Comparable(base) == Comparable(changed) {
		t.Fatal("rollout change should be detected")
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(Comparable(base)), &parsed); err != nil {
		t.Fatalf("comparable is not JSON: %v", err)
	}
}
