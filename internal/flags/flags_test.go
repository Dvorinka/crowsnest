package flags

import (
	"crypto/sha1"
	"encoding/hex"
	"math"
	"strconv"
	"testing"
)

func testFlag() Flag {
	return Flag{
		Key: "new-checkout", Type: TypeBoolean, Enabled: true, RolloutPercent: 100, DefaultVariant: "false",
	}
}

func TestHashPercentIsDeterministicAndPostHogCompatible(t *testing.T) {
	sum := sha1.Sum([]byte("new-checkout.user-1"))
	hexHash := hex.EncodeToString(sum[:])[:15]
	n, err := strconv.ParseInt(hexHash, 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	want := float64(n) / float64(0xFFFFFFFFFFFFFFF) * 100
	if got := HashPercent("new-checkout", "user-1"); math.Abs(got-want) > 1e-9 {
		t.Fatalf("hash = %v, want %v", got, want)
	}
	if HashPercent("new-checkout", "user-1") != HashPercent("new-checkout", "user-1") {
		t.Fatal("hash not stable")
	}
	// Rollout boundaries: 0% never matches, 100% always matches.
	if res := Evaluate(Flag{Key: "k", Type: TypeBoolean, Enabled: true, RolloutPercent: 0}, EvalInput{DistinctID: "u"}); res.Enabled || res.Reason.Code != "out_of_rollout" {
		t.Fatalf("0%% rollout = %#v", res)
	}
	if res := Evaluate(Flag{Key: "k", Type: TypeBoolean, Enabled: true, RolloutPercent: 100}, EvalInput{DistinctID: "u"}); !res.Enabled || res.Value != true {
		t.Fatalf("100%% rollout = %#v", res)
	}
}

func TestRolloutDistributionAndDeterminism(t *testing.T) {
	f := Flag{Key: "rollout-50", Type: TypeBoolean, Enabled: true, RolloutPercent: 50}
	on := 0
	total := 4000
	for i := 0; i < total; i++ {
		id := "person-" + strconv.Itoa(i)
		first := Evaluate(f, EvalInput{DistinctID: id})
		second := Evaluate(f, EvalInput{DistinctID: id})
		if first.Enabled != second.Enabled {
			t.Fatalf("non-deterministic evaluation for %s", id)
		}
		if first.Enabled {
			on++
		}
	}
	ratio := float64(on) / float64(total)
	if ratio < 0.45 || ratio > 0.55 {
		t.Fatalf("50%% rollout ratio = %.3f out of tolerance", ratio)
	}
}

func TestConditionsAndEnvironmentOverrides(t *testing.T) {
	f := Flag{
		Key: "pro-only", Type: TypeBoolean, Enabled: true, RolloutPercent: 100, DefaultVariant: "false",
		Conditions: []Condition{
			{Property: "plan", Operator: "equals", Value: "pro"},
			{Property: "seats", Operator: "gte", Value: float64(5)},
			{Property: "email", Operator: "is_set"},
		},
		Environments: map[string]EnvironmentRule{
			"staging": {Enabled: boolPtr(false)},
			"beta":    {RolloutPercent: floatPtr(100), Conditions: &[]Condition{{Property: "plan", Operator: "equals", Value: "beta"}}},
		},
	}
	if err := Validate(f); err != nil {
		t.Fatal(err)
	}
	base := EvalInput{DistinctID: "u1", Environment: "production", PersonProperties: map[string]any{"plan": "pro", "seats": 8, "email": "a@b.c"}}
	if res := Evaluate(f, base); !res.Enabled || res.Value != true {
		t.Fatalf("matching conditions = %#v", res)
	}
	miss := EvalInput{DistinctID: "u1", PersonProperties: map[string]any{"plan": "free", "seats": 8, "email": "a@b.c"}}
	if res := Evaluate(f, miss); res.Enabled || res.Reason.Code != "condition_no_match" || res.Reason.ConditionIndex == nil || *res.Reason.ConditionIndex != 0 {
		t.Fatalf("non-matching plan = %#v", res)
	}
	if res := Evaluate(f, EvalInput{DistinctID: "u1"}); res.Enabled || res.Reason.Code != "condition_no_match" {
		t.Fatalf("missing properties = %#v", res)
	}
	staging := base
	staging.Environment = "staging"
	if res := Evaluate(f, staging); res.Enabled || res.Reason.Code != "disabled" {
		t.Fatalf("staging env disabled = %#v", res)
	}
	beta := EvalInput{DistinctID: "u1", Environment: "beta", PersonProperties: map[string]any{"plan": "beta"}}
	if res := Evaluate(f, beta); !res.Enabled {
		t.Fatalf("beta env override = %#v", res)
	}
	// Group property conditions.
	groupFlag := Flag{
		Key: "enterprise", Type: TypeBoolean, Enabled: true, RolloutPercent: 100,
		Conditions: []Condition{{Property: "tier", Operator: "equals", Value: "enterprise", GroupType: "company"}},
	}
	in := EvalInput{DistinctID: "u2", Groups: map[string]map[string]any{"company": {"tier": "enterprise"}}}
	if res := Evaluate(groupFlag, in); !res.Enabled {
		t.Fatalf("group condition = %#v", res)
	}
	in.Groups["company"]["tier"] = "free"
	if res := Evaluate(groupFlag, in); res.Enabled {
		t.Fatalf("group condition should fail = %#v", res)
	}
}

func TestConditionOperatorEdgeCases(t *testing.T) {
	cases := []struct {
		cond  Condition
		value any
		set   bool
		want  bool
	}{
		{Condition{Property: "x", Operator: "equals", Value: float64(10)}, "10", true, true},
		{Condition{Property: "x", Operator: "equals", Value: "10"}, 10, true, true},
		{Condition{Property: "x", Operator: "not_equals", Value: "a"}, nil, false, true},
		{Condition{Property: "x", Operator: "contains", Value: "pro"}, "enterprise-pro", true, true},
		{Condition{Property: "x", Operator: "not_contains", Value: "pro"}, "free", true, true},
		{Condition{Property: "x", Operator: "regex", Value: `^web-\d+$`}, "web-42", true, true},
		{Condition{Property: "x", Operator: "regex", Value: `^web-\d+$`}, "api-42", true, false},
		{Condition{Property: "x", Operator: "gt", Value: float64(5)}, 6, true, true},
		{Condition{Property: "x", Operator: "gt", Value: float64(5)}, 5, true, false},
		{Condition{Property: "x", Operator: "lt", Value: float64(5)}, "4.5", true, true},
		{Condition{Property: "x", Operator: "lte", Value: float64(5)}, 5, true, true},
		{Condition{Property: "x", Operator: "gt", Value: float64(5)}, "nope", true, false},
		{Condition{Property: "x", Operator: "is_set"}, "v", true, true},
		{Condition{Property: "x", Operator: "is_set"}, nil, false, false},
		{Condition{Property: "x", Operator: "is_not_set"}, nil, false, true},
		{Condition{Property: "x", Operator: "is_not_set"}, "", true, true},
	}
	for _, tc := range cases {
		props := map[string]any{}
		if tc.set {
			props[tc.cond.Property] = tc.value
		}
		flag := Flag{Key: "op", Type: TypeBoolean, Enabled: true, RolloutPercent: 100, Conditions: []Condition{tc.cond}}
		if got := Evaluate(flag, EvalInput{DistinctID: "u", PersonProperties: props}).Enabled; got != tc.want {
			t.Errorf("%+v on %v = %v, want %v", tc.cond, tc.value, got, tc.want)
		}
	}
}

func TestMultivariateVariantsAndWeights(t *testing.T) {
	f := Flag{
		Key: "pricing", Type: TypeMultivariate, Enabled: true, RolloutPercent: 100, DefaultVariant: "control",
		Variants: []Variant{
			{Key: "control", RolloutPercent: 50, Payload: []byte(`{"price":10}`)},
			{Key: "test", RolloutPercent: 50},
		},
	}
	if err := Validate(f); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for i := 0; i < 2000; i++ {
		res := Evaluate(f, EvalInput{DistinctID: "p-" + strconv.Itoa(i)})
		if !res.Enabled || res.Variant == "" {
			t.Fatalf("variant eval = %#v", res)
		}
		counts[res.Variant]++
		if res.Variant == "control" && string(res.Payload) != `{"price":10}` {
			t.Fatalf("payload = %s", res.Payload)
		}
	}
	if counts["control"] < 850 || counts["test"] < 850 {
		t.Fatalf("variant distribution = %v", counts)
	}
	// Disabled multivariate flags serve the default variant.
	f.Enabled = false
	if res := Evaluate(f, EvalInput{DistinctID: "p-1"}); res.Enabled || res.Variant != "control" || res.Value != "control" {
		t.Fatalf("disabled multivariate = %#v", res)
	}
}

func TestValidationRejectsBadFlags(t *testing.T) {
	cases := []Flag{
		{Key: "Bad Key", Type: TypeBoolean},
		{Key: "ok", Type: "other"},
		{Key: "ok", Type: TypeBoolean, RolloutPercent: 101},
		{Key: "ok", Type: TypeBoolean, Conditions: []Condition{{Property: "p", Operator: "nope"}}},
		{Key: "ok", Type: TypeBoolean, Conditions: []Condition{{Property: "p", Operator: "regex", Value: "("}}},
		{Key: "ok", Type: TypeMultivariate, Variants: []Variant{{Key: "a", RolloutPercent: 50}}, DefaultVariant: "a"},
		{Key: "ok", Type: TypeMultivariate, Variants: []Variant{{Key: "a", RolloutPercent: 50}, {Key: "b", RolloutPercent: 50}}, DefaultVariant: "missing"},
		{Key: "ok", Type: TypeMultivariate, Variants: []Variant{{Key: "a", RolloutPercent: 0}, {Key: "a", RolloutPercent: 0}}, DefaultVariant: "a"},
	}
	for i, f := range cases {
		if err := Validate(f); err == nil {
			t.Errorf("case %d accepted invalid flag %+v", i, f)
		}
	}
	if err := Validate(Flag{Key: "ok", Type: TypeBoolean, DefaultVariant: "false"}); err != nil {
		t.Fatalf("valid boolean rejected: %v", err)
	}
}

func boolPtr(v bool) *bool        { return &v }
func floatPtr(v float64) *float64 { return &v }
