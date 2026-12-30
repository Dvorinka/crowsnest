package flags

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Issue codes reported by ConvertPostHog.
const (
	IssueInvalidKey         = "invalid_key"
	IssueDeleted            = "deleted"
	IssueUnsupported        = "unsupported_condition"
	IssueExtraGroups        = "extra_groups_ignored"
	IssueSingleVariant      = "single_variant_ignored"
	IssueZeroVariantRollout = "zero_variant_rollout"
	IssueCaseInsensitive    = "case_insensitive_approximated"
	IssuePayloadTooLarge    = "payload_too_large_dropped"
	IssuePayloadUnknown     = "payload_unknown_variant"
	IssueNameTruncated      = "name_truncated"
	IssueDescriptionTrunc   = "description_truncated"
	IssueRolloutClamped     = "rollout_clamped"
	IssueActiveDefaulted    = "active_defaulted_false"
	IssueDuplicateInExport  = "duplicate_in_export"
	IssueInvalidFlag        = "invalid_flag"
	IssueMissingKey         = "missing_key"
)

// ImportIssue is one warning or skip reason for an imported flag.
type ImportIssue struct {
	Key     string `json:"key,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Conversion is the converted form of one PostHog flag export entry.
type Conversion struct {
	Key    string
	Flag   Flag
	Issues []ImportIssue
	Skip   string // non-empty issue code when the flag cannot be imported
}

type postHogFlag struct {
	Key               string          `json:"key"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	Active            *bool           `json:"active"`
	Deleted           bool            `json:"deleted"`
	RolloutPercentage *float64        `json:"rollout_percentage"`
	Filters           *postHogFilters `json:"filters"`
}

type postHogFilters struct {
	Groups       []postHogGroup             `json:"groups"`
	Multivariate *postHogMultivariate       `json:"multivariate"`
	Payloads     map[string]json.RawMessage `json:"payloads"`
}

type postHogGroup struct {
	Properties        []postHogProperty `json:"properties"`
	RolloutPercentage *float64          `json:"rollout_percentage"`
}

type postHogProperty struct {
	Key            string          `json:"key"`
	Operator       string          `json:"operator"`
	Value          json.RawMessage `json:"value"`
	Type           string          `json:"type"`
	GroupTypeIndex *int            `json:"group_type_index"`
}

type postHogMultivariate struct {
	Variants []postHogVariant `json:"variants"`
}

type postHogVariant struct {
	Key               string   `json:"key"`
	Name              string   `json:"name"`
	RolloutPercentage *float64 `json:"rollout_percentage"`
}

// ParsePostHogEntries accepts a PostHog flag export array, a PostHog API list
// response ({results:[...]}) or a single flag object, and returns the raw
// entries. The caller converts each entry with ConvertPostHogFlag.
func ParsePostHogEntries(raw []byte) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("the export is empty")
	}
	switch trimmed[0] {
	case '[':
		var entries []json.RawMessage
		if err := json.Unmarshal(trimmed, &entries); err != nil {
			return nil, fmt.Errorf("parse PostHog export array: %w", err)
		}
		return entries, nil
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, fmt.Errorf("parse PostHog export object: %w", err)
		}
		for _, field := range []string{"results", "flags"} {
			if rawList, ok := obj[field]; ok {
				var entries []json.RawMessage
				if err := json.Unmarshal(rawList, &entries); err != nil {
					return nil, fmt.Errorf("parse PostHog export %q: %w", field, err)
				}
				return entries, nil
			}
		}
		if _, ok := obj["key"]; ok {
			return []json.RawMessage{trimmed}, nil
		}
		return nil, errors.New("expected a PostHog flag export array, an object with results, or a single flag object")
	default:
		return nil, errors.New("expected JSON (a PostHog flag export array or object)")
	}
}

// ConvertPostHog converts a PostHog flag export into validated crowsnest flag
// definitions. Malformed JSON returns an error; per-flag problems are reported
// as issues and skips so one unsupported flag does not block the rest.
func ConvertPostHog(raw []byte) ([]Conversion, error) {
	entries, err := ParsePostHogEntries(raw)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]Conversion, 0, len(entries))
	for _, entry := range entries {
		var pf postHogFlag
		if err := json.Unmarshal(entry, &pf); err != nil {
			key := ""
			var hint struct {
				Key string `json:"key"`
			}
			_ = json.Unmarshal(entry, &hint)
			key = strings.TrimSpace(hint.Key)
			out = append(out, Conversion{Key: key, Skip: IssueInvalidFlag, Issues: []ImportIssue{{Key: key, Code: IssueInvalidFlag, Message: "entry is not a flag object"}}})
			continue
		}
		key := strings.TrimSpace(pf.Key)
		if key != "" && seen[key] {
			out = append(out, Conversion{Key: key, Skip: IssueDuplicateInExport, Issues: []ImportIssue{{Key: key, Code: IssueDuplicateInExport, Message: "duplicate key in export; the first definition was kept"}}})
			continue
		}
		if key != "" {
			seen[key] = true
		}
		out = append(out, convertPostHogFlag(key, pf))
	}
	return out, nil
}

func convertPostHogFlag(key string, pf postHogFlag) Conversion {
	issues := []ImportIssue{}
	addIssue := func(code, msg string) {
		issues = append(issues, ImportIssue{Key: key, Code: code, Message: msg})
	}
	skip := func(code, msg string) Conversion {
		addIssue(code, msg)
		return Conversion{Key: key, Issues: issues, Skip: code}
	}
	if key == "" {
		return skip(IssueMissingKey, "flag has no key")
	}
	if pf.Deleted {
		return skip(IssueDeleted, "flag is deleted in PostHog")
	}
	if !flagKeyPattern.MatchString(key) {
		return skip(IssueInvalidKey, "flag key must be 1-64 lowercase letters, digits, dots, underscores or hyphens and start with a letter or digit")
	}
	name := strings.TrimSpace(pf.Name)
	if name == "" {
		name = key
	}
	if runes := []rune(name); len(runes) > 120 {
		name = string(runes[:120])
		addIssue(IssueNameTruncated, "name was truncated to 120 characters")
	}
	description := strings.TrimSpace(pf.Description)
	if runes := []rune(description); len(runes) > 500 {
		description = string(runes[:500])
		addIssue(IssueDescriptionTrunc, "description was truncated to 500 characters")
	}
	enabled := false
	if pf.Active == nil {
		addIssue(IssueActiveDefaulted, "flag has no active field; imported as disabled")
	} else {
		enabled = *pf.Active
	}
	out := Flag{
		Key: key, Name: name, Description: description, Type: TypeBoolean, Enabled: enabled,
		DefaultVariant: "false", Variants: []Variant{}, Conditions: []Condition{}, Environments: map[string]EnvironmentRule{},
	}

	var groups []postHogGroup
	if pf.Filters != nil {
		groups = pf.Filters.Groups
	}
	rollout := 100.0
	if len(groups) > 0 {
		if len(groups) > 1 {
			addIssue(IssueExtraGroups, fmt.Sprintf("%d additional group(s) cannot be represented in one crowsnest flag; only the first group was imported", len(groups)-1))
		}
		if groups[0].RolloutPercentage != nil {
			rollout = *groups[0].RolloutPercentage
		} else if pf.RolloutPercentage != nil {
			rollout = *pf.RolloutPercentage
		}
		conditions, ok := convertProperties(key, groups[0].Properties, addIssue)
		if !ok {
			return Conversion{Key: key, Issues: issues, Skip: IssueUnsupported}
		}
		out.Conditions = conditions
	} else if pf.RolloutPercentage != nil {
		rollout = *pf.RolloutPercentage
	}
	if math.IsNaN(rollout) || rollout < 0 || rollout > 100 {
		addIssue(IssueRolloutClamped, "rollout percentage was outside 0-100 and was clamped")
		rollout = math.Max(0, math.Min(100, rollout))
	}
	out.RolloutPercent = rollout

	var variantSpecs []postHogVariant
	if pf.Filters != nil && pf.Filters.Multivariate != nil {
		variantSpecs = pf.Filters.Multivariate.Variants
	}
	switch {
	case len(variantSpecs) >= 2:
		out.Type = TypeMultivariate
		variants, defaultVariant, ok := convertVariants(key, variantSpecs, payloadsFor(pf), addIssue)
		if !ok {
			return Conversion{Key: key, Issues: issues, Skip: IssueZeroVariantRollout}
		}
		out.Variants = variants
		out.DefaultVariant = defaultVariant
	case len(variantSpecs) == 1:
		addIssue(IssueSingleVariant, "PostHog flag has a single variant; imported as a boolean flag")
	}
	if err := Validate(out); err != nil {
		return Conversion{Key: key, Flag: out, Issues: append(issues, ImportIssue{Key: key, Code: IssueInvalidFlag, Message: err.Error()}), Skip: IssueInvalidFlag}
	}
	return Conversion{Key: key, Flag: out, Issues: issues}
}

func payloadsFor(pf postHogFlag) map[string]json.RawMessage {
	if pf.Filters == nil {
		return nil
	}
	return pf.Filters.Payloads
}

func convertProperties(key string, props []postHogProperty, addIssue func(code, msg string)) ([]Condition, bool) {
	if len(props) > 20 {
		addIssue(IssueUnsupported, fmt.Sprintf("%d property conditions exceed the limit of 20", len(props)))
		return nil, false
	}
	out := make([]Condition, 0, len(props))
	for _, prop := range props {
		name := strings.TrimSpace(prop.Key)
		if name == "" || len(name) > 200 {
			addIssue(IssueUnsupported, "property condition has an empty or oversized property name")
			return nil, false
		}
		propType := strings.TrimSpace(prop.Type)
		groupType := ""
		switch propType {
		case "", "person":
		case "group":
			if prop.GroupTypeIndex == nil {
				addIssue(IssueUnsupported, fmt.Sprintf("group property %q has no group_type_index", name))
				return nil, false
			}
			groupType = strconv.Itoa(*prop.GroupTypeIndex)
		default:
			addIssue(IssueUnsupported, fmt.Sprintf("property %q uses unsupported property type %q", name, propType))
			return nil, false
		}
		operator := strings.TrimSpace(prop.Operator)
		mapped, ok := mapPostHogOperator(operator)
		if !ok {
			addIssue(IssueUnsupported, fmt.Sprintf("property %q uses unsupported operator %q", name, operator))
			return nil, false
		}
		if operator == "icontains" || operator == "not_icontains" {
			addIssue(IssueCaseInsensitive, fmt.Sprintf("property %q operator %s is case-insensitive in PostHog; imported as case-sensitive %s", name, operator, mapped))
		}
		cond := Condition{Property: name, Operator: mapped, GroupType: groupType}
		if mapped != "is_set" && mapped != "is_not_set" {
			value, err := decodePropertyValue(prop.Value)
			if err != nil {
				addIssue(IssueUnsupported, fmt.Sprintf("property %q value is invalid JSON", name))
				return nil, false
			}
			switch value.(type) {
			case []any, map[string]any:
				addIssue(IssueUnsupported, fmt.Sprintf("property %q uses a structured value that cannot be represented", name))
				return nil, false
			}
			cond.Value = value
		}
		out = append(out, cond)
	}
	return out, true
}

func mapPostHogOperator(op string) (string, bool) {
	switch op {
	case "exact":
		return "equals", true
	case "is_not":
		return "not_equals", true
	case "icontains":
		return "contains", true
	case "not_icontains":
		return "not_contains", true
	case "regex":
		return "regex", true
	case "gt", "gte", "lt", "lte", "is_set", "is_not_set":
		return op, true
	default:
		return "", false
	}
}

func decodePropertyValue(raw json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func convertVariants(key string, specs []postHogVariant, payloads map[string]json.RawMessage, addIssue func(code, msg string)) ([]Variant, string, bool) {
	if len(specs) > 10 {
		addIssue(IssueUnsupported, fmt.Sprintf("%d variants exceed the limit of 10", len(specs)))
		return nil, "", false
	}
	keys := make([]string, 0, len(specs))
	percents := make([]float64, 0, len(specs))
	seen := map[string]bool{}
	for _, spec := range specs {
		vk := strings.TrimSpace(spec.Key)
		if !variantKeyPattern.MatchString(vk) {
			addIssue(IssueUnsupported, fmt.Sprintf("variant key %q is invalid", spec.Key))
			return nil, "", false
		}
		if seen[vk] {
			addIssue(IssueUnsupported, fmt.Sprintf("variant key %q is duplicated", vk))
			return nil, "", false
		}
		seen[vk] = true
		pct := 0.0
		if spec.RolloutPercentage != nil {
			pct = *spec.RolloutPercentage
		}
		if math.IsNaN(pct) || pct < 0 {
			pct = 0
		}
		keys = append(keys, vk)
		percents = append(percents, pct)
	}
	normalized, ok := normalizeVariantPercents(percents)
	if !ok {
		return nil, "", false
	}
	variants := make([]Variant, 0, len(keys))
	for i, vk := range keys {
		v := Variant{Key: vk, RolloutPercent: normalized[i]}
		if raw, exists := payloads[vk]; exists {
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) > 0 && string(trimmed) != "null" {
				if len(trimmed) > 4096 {
					addIssue(IssuePayloadTooLarge, fmt.Sprintf("payload for variant %q exceeds 4096 bytes and was dropped", vk))
				} else {
					v.Payload = json.RawMessage(trimmed)
				}
			}
		}
		variants = append(variants, v)
	}
	for pk := range payloads {
		if !seen[pk] {
			addIssue(IssuePayloadUnknown, fmt.Sprintf("payload for unknown variant %q was ignored", pk))
		}
	}
	defaultVariant := keys[0]
	for _, vk := range keys {
		if vk == "control" {
			defaultVariant = "control"
			break
		}
	}
	return variants, defaultVariant, true
}

// normalizeVariantPercents scales variant weights to sum to 100. The last
// variant takes the rounding remainder so the total stays exactly 100 when the
// inputs sum to a positive value.
func normalizeVariantPercents(percents []float64) ([]float64, bool) {
	total := 0.0
	for _, p := range percents {
		total += p
	}
	if total <= 0 {
		return nil, false
	}
	out := make([]float64, len(percents))
	acc := 0.0
	for i, p := range percents {
		if i == len(percents)-1 {
			last := math.Round((100-acc)*100) / 100
			if last < 0 {
				last = 0
			}
			out[i] = last
			continue
		}
		v := math.Round(p/total*100*100) / 100
		out[i] = v
		acc += v
	}
	return out, true
}

// Comparable returns a canonical JSON string of the imported definition fields
// so repeated imports can detect unchanged flags.
func Comparable(f Flag) string {
	normalize := f
	if normalize.Variants == nil {
		normalize.Variants = []Variant{}
	}
	if normalize.Conditions == nil {
		normalize.Conditions = []Condition{}
	}
	if normalize.Environments == nil {
		normalize.Environments = map[string]EnvironmentRule{}
	}
	b, _ := json.Marshal(struct {
		Name           string                     `json:"name"`
		Description    string                     `json:"description"`
		Type           string                     `json:"type"`
		Enabled        bool                       `json:"enabled"`
		RolloutPercent float64                    `json:"rolloutPercent"`
		Variants       []Variant                  `json:"variants"`
		DefaultVariant string                     `json:"defaultVariant"`
		Conditions     []Condition                `json:"conditions"`
		Environments   map[string]EnvironmentRule `json:"environments"`
	}{
		Name: normalize.Name, Description: normalize.Description, Type: normalize.Type,
		Enabled: normalize.Enabled, RolloutPercent: normalize.RolloutPercent, Variants: normalize.Variants,
		DefaultVariant: normalize.DefaultVariant, Conditions: normalize.Conditions, Environments: normalize.Environments,
	})
	return string(b)
}
