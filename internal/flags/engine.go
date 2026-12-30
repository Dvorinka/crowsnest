// Package flags implements feature flag evaluation, stable bucketing and
// sequential experiment statistics.
package flags

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Flag types.
const (
	TypeBoolean      = "boolean"
	TypeMultivariate = "multivariate"
)

// Condition operators.
var conditionOperators = map[string]bool{
	"equals": true, "not_equals": true, "contains": true, "not_contains": true,
	"regex": true, "gt": true, "gte": true, "lt": true, "lte": true,
	"is_set": true, "is_not_set": true,
}

// Condition is one property or group-property predicate. All conditions on a
// flag (or environment rule) must match.
type Condition struct {
	Property  string `json:"property"`
	Operator  string `json:"operator"`
	Value     any    `json:"value,omitempty"`
	GroupType string `json:"groupType,omitempty"`
}

// Variant is one multivariate outcome with its relative rollout weight.
type Variant struct {
	Key            string          `json:"key"`
	RolloutPercent float64         `json:"rolloutPercent"`
	Payload        json.RawMessage `json:"payload,omitempty"`
}

// EnvironmentRule overrides enabled/rollout/conditions for one environment.
type EnvironmentRule struct {
	Enabled        *bool        `json:"enabled,omitempty"`
	RolloutPercent *float64     `json:"rolloutPercent,omitempty"`
	Conditions     *[]Condition `json:"conditions,omitempty"`
}

// Flag is the evaluation view of one feature flag.
type Flag struct {
	Key            string                     `json:"key"`
	Name           string                     `json:"name"`
	Description    string                     `json:"description"`
	Type           string                     `json:"type"`
	Enabled        bool                       `json:"enabled"`
	RolloutPercent float64                    `json:"rolloutPercent"`
	Variants       []Variant                  `json:"variants"`
	DefaultVariant string                     `json:"defaultVariant"`
	Conditions     []Condition                `json:"conditions"`
	Environments   map[string]EnvironmentRule `json:"environments"`
}

// EvalInput is one evaluation request.
type EvalInput struct {
	DistinctID       string
	Environment      string
	PersonProperties map[string]any
	Groups           map[string]map[string]any
}

// Reason explains how a flag value was chosen.
type Reason struct {
	Code           string `json:"code"`
	Description    string `json:"description,omitempty"`
	ConditionIndex *int   `json:"conditionIndex,omitempty"`
}

// Result is the evaluated value of one flag.
type Result struct {
	Key     string
	Enabled bool
	Value   any // bool for boolean flags, variant key string for multivariate
	Variant string
	Payload json.RawMessage
	Reason  Reason
}

var flagKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var variantKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// Validate checks a flag definition before it is stored.
func Validate(f Flag) error {
	if !flagKeyPattern.MatchString(f.Key) {
		return errors.New("flag key must be 1-64 lowercase letters, digits, dots, underscores or hyphens and start with a letter or digit")
	}
	if len([]rune(f.Name)) > 120 || len([]rune(f.Description)) > 500 {
		return errors.New("flag name must be at most 120 characters and description at most 500")
	}
	if f.Type != TypeBoolean && f.Type != TypeMultivariate {
		return errors.New("flag type must be boolean or multivariate")
	}
	if math.IsNaN(f.RolloutPercent) || f.RolloutPercent < 0 || f.RolloutPercent > 100 {
		return errors.New("rolloutPercent must be between 0 and 100")
	}
	if len(f.Conditions) > 20 {
		return errors.New("at most 20 conditions are allowed")
	}
	for i, cond := range f.Conditions {
		if err := validateCondition(cond); err != nil {
			return fmt.Errorf("conditions[%d]: %w", i, err)
		}
	}
	for env, rule := range f.Environments {
		if strings.TrimSpace(env) == "" || len(env) > 64 {
			return errors.New("environment names must be 1-64 characters")
		}
		if rule.RolloutPercent != nil && (math.IsNaN(*rule.RolloutPercent) || *rule.RolloutPercent < 0 || *rule.RolloutPercent > 100) {
			return fmt.Errorf("environments.%s.rolloutPercent must be between 0 and 100", env)
		}
		if rule.Conditions != nil {
			if len(*rule.Conditions) > 20 {
				return fmt.Errorf("environments.%s allows at most 20 conditions", env)
			}
			for i, cond := range *rule.Conditions {
				if err := validateCondition(cond); err != nil {
					return fmt.Errorf("environments.%s.conditions[%d]: %w", env, i, err)
				}
			}
		}
	}
	if f.Type == TypeBoolean {
		if f.DefaultVariant == "" {
			f.DefaultVariant = "false"
		}
		return nil
	}
	if len(f.Variants) < 2 || len(f.Variants) > 10 {
		return errors.New("multivariate flags need between 2 and 10 variants")
	}
	seen := map[string]bool{}
	total := 0.0
	for i, v := range f.Variants {
		if !variantKeyPattern.MatchString(v.Key) {
			return fmt.Errorf("variants[%d].key must be 1-64 letters, digits, dots, underscores or hyphens", i)
		}
		if seen[v.Key] {
			return fmt.Errorf("variant %q is duplicated", v.Key)
		}
		seen[v.Key] = true
		if math.IsNaN(v.RolloutPercent) || v.RolloutPercent < 0 || v.RolloutPercent > 100 {
			return fmt.Errorf("variants[%d].rolloutPercent must be between 0 and 100", i)
		}
		total += v.RolloutPercent
		if len(v.Payload) > 4096 {
			return fmt.Errorf("variants[%d].payload is too large", i)
		}
	}
	if total <= 0 {
		return errors.New("variant rollout weights must sum to more than 0")
	}
	if !seen[f.DefaultVariant] {
		return errors.New("defaultVariant must name one of the variants")
	}
	return nil
}

func validateCondition(c Condition) error {
	if strings.TrimSpace(c.Property) == "" || len(c.Property) > 200 {
		return errors.New("property must be 1-200 characters")
	}
	if !conditionOperators[c.Operator] {
		return fmt.Errorf("operator %q is not supported", c.Operator)
	}
	if c.Operator == "regex" {
		pattern, ok := c.Value.(string)
		if !ok {
			return errors.New("regex needs a string value")
		}
		if _, err := regexp.Compile(pattern); err != nil {
			return errors.New("regex value is invalid")
		}
	}
	if len(c.GroupType) > 64 {
		return errors.New("groupType must be at most 64 characters")
	}
	return nil
}

// HashPercent returns a stable 0-100 bucket for one flag and distinct id using
// PostHog's SHA-1 long-hash algorithm: sha1(key + "." + distinct_id), first 15
// hex digits divided by LONG_SCALE (0xFFFFFFFFFFFFFFF). The same distinct id
// always lands in the same bucket for a flag, and different flags are
// independent.
func HashPercent(flagKey, distinctID string) float64 {
	h := sha1.Sum([]byte(flagKey + "." + distinctID))
	hexHash := hex.EncodeToString(h[:])[:15]
	n, err := strconv.ParseInt(hexHash, 16, 64)
	if err != nil {
		return 0
	}
	const longScale = 0xFFFFFFFFFFFFFFF
	return (float64(n) / float64(longScale)) * 100
}

// Evaluate computes one flag value for input.
func Evaluate(f Flag, in EvalInput) Result {
	enabled := f.Enabled
	rollout := f.RolloutPercent
	conditions := f.Conditions
	env := strings.TrimSpace(in.Environment)
	if env != "" {
		if rule, ok := f.Environments[env]; ok {
			if rule.Enabled != nil {
				enabled = *rule.Enabled
			}
			if rule.RolloutPercent != nil {
				rollout = *rule.RolloutPercent
			}
			if rule.Conditions != nil {
				conditions = *rule.Conditions
			}
		}
	}
	defaultResult := func(code, description string) Result {
		if f.Type == TypeBoolean {
			value := f.DefaultVariant == "true"
			return Result{Key: f.Key, Value: value, Enabled: false, Reason: Reason{Code: code, Description: description}}
		}
		payload := payloadFor(f, f.DefaultVariant)
		return Result{Key: f.Key, Value: f.DefaultVariant, Variant: f.DefaultVariant, Enabled: false, Payload: payload, Reason: Reason{Code: code, Description: description}}
	}
	if !enabled {
		return defaultResult("disabled", "flag is disabled")
	}
	matched, failedIndex := matchConditions(conditions, in)
	if !matched {
		res := defaultResult("condition_no_match", "conditions did not match")
		res.Reason.ConditionIndex = failedIndex
		return res
	}
	bucket := HashPercent(f.Key, in.DistinctID)
	if bucket >= rollout {
		return defaultResult("out_of_rollout", "distinct id is outside the rollout percentage")
	}
	if f.Type == TypeBoolean {
		return Result{Key: f.Key, Enabled: true, Value: true, Reason: Reason{Code: "condition_match", Description: "rollout matched"}}
	}
	variant := pickVariant(f, in.DistinctID)
	return Result{
		Key: f.Key, Enabled: true, Value: variant.Key, Variant: variant.Key, Payload: variant.Payload,
		Reason: Reason{Code: "condition_match", Description: "rollout matched"},
	}
}

func payloadFor(f Flag, key string) json.RawMessage {
	for _, v := range f.Variants {
		if v.Key == key {
			return v.Payload
		}
	}
	return nil
}

func pickVariant(f Flag, distinctID string) Variant {
	total := 0.0
	for _, v := range f.Variants {
		total += v.RolloutPercent
	}
	if total <= 0 {
		return f.Variants[0]
	}
	bucket := HashPercent(f.Key+".variant", distinctID) / 100 * total
	acc := 0.0
	for _, v := range f.Variants {
		acc += v.RolloutPercent
		if bucket < acc {
			return v
		}
	}
	return f.Variants[len(f.Variants)-1]
}

func matchConditions(conditions []Condition, in EvalInput) (bool, *int) {
	for i, cond := range conditions {
		props := in.PersonProperties
		if cond.GroupType != "" {
			props = nil
			if in.Groups != nil {
				props = in.Groups[cond.GroupType]
			}
		}
		value, present := props[cond.Property]
		if !matchCondition(cond, value, present) {
			idx := i
			return false, &idx
		}
	}
	return true, nil
}

func matchCondition(cond Condition, value any, present bool) bool {
	switch cond.Operator {
	case "is_set":
		return present && value != nil && scalarString(value) != ""
	case "is_not_set":
		return !present || value == nil || scalarString(value) == ""
	}
	if !present {
		return cond.Operator == "not_equals" || cond.Operator == "not_contains"
	}
	actual := scalarString(value)
	expected := scalarString(cond.Value)
	switch cond.Operator {
	case "equals":
		if a, okA := numberValue(value); okA {
			if b, okB := numberValue(cond.Value); okB {
				return a == b
			}
		}
		return actual == expected
	case "not_equals":
		if a, okA := numberValue(value); okA {
			if b, okB := numberValue(cond.Value); okB {
				return a != b
			}
		}
		return actual != expected
	case "contains":
		return strings.Contains(actual, expected)
	case "not_contains":
		return !strings.Contains(actual, expected)
	case "regex":
		re, err := regexp.Compile(expected)
		return err == nil && re.MatchString(actual)
	case "gt", "gte", "lt", "lte":
		a, okA := numberValue(value)
		b, okB := numberValue(cond.Value)
		if !okA || !okB {
			return false
		}
		switch cond.Operator {
		case "gt":
			return a > b
		case "gte":
			return a >= b
		case "lt":
			return a < b
		default:
			return a <= b
		}
	}
	return false
}

func scalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return fmt.Sprint(x)
	}
}

func numberValue(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
