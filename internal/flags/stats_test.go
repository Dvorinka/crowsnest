package flags

import (
	"math"
	"testing"
)

func TestBayesFactorKnownValues(t *testing.T) {
	// Beta-binomial Bayes factor for 10/100 vs 20/100 is finite and near 1:
	// the modest lift pays an Occam penalty, so no verdict yet.
	if got := bayesFactor(10, 100, 20, 100); got <= 0 || got >= DefaultThreshold || math.IsInf(got, 0) {
		t.Fatalf("modest lift BF = %v, want finite below threshold", got)
	}
	// A large lift favors H1.
	if got := bayesFactor(10, 100, 50, 100); got <= 1 {
		t.Fatalf("large lift should favor H1, BF = %v", got)
	}
	// Identical counts favor the simpler pooled null (Bayesian Occam penalty),
	// so BF is finite and below 1 rather than a win for either arm.
	if got := bayesFactor(10, 100, 10, 100); got <= 0 || got >= 1 {
		t.Fatalf("identical arms BF = %v, want finite below 1", got)
	}
	// Zero conversions both arms stays finite and close to 1.
	if got := bayesFactor(0, 50, 0, 50); got <= 0 || math.IsInf(got, 0) || math.IsNaN(got) {
		t.Fatalf("zero conversion BF = %v", got)
	}
	// Strong difference should exceed the threshold.
	if got := bayesFactor(5, 100, 40, 100); got < DefaultThreshold {
		t.Fatalf("large difference BF = %v, want >= %v", got, DefaultThreshold)
	}
}

func TestAnalyzeVerdictsAAAndWinner(t *testing.T) {
	// A/A: identical exposures and conversions never reports a winner.
	aa := Analyze([]VariantCounts{
		{Key: "control", Exposures: 500, Conversions: 50},
		{Key: "treatment", Exposures: 500, Conversions: 50},
	}, 30)
	if aa.Verdict == "winner" {
		t.Fatalf("A/A fixture reported a winner: %#v", aa)
	}
	if aa.Method != MethodBetaBinomial || aa.Prior != PriorBeta11 {
		t.Fatalf("method = %q prior = %q", aa.Method, aa.Prior)
	}
	// Clear winner with adequate sample size.
	win := Analyze([]VariantCounts{
		{Key: "control", Exposures: 400, Conversions: 40},
		{Key: "treatment", Exposures: 400, Conversions: 100},
	}, 30)
	if win.Verdict != "winner" || win.Winner != "treatment" || win.BayesFactor < DefaultThreshold {
		t.Fatalf("winner fixture = %#v", win)
	}
	// Small sample guard: strong point estimate but too few exposures stays inconclusive.
	small := Analyze([]VariantCounts{
		{Key: "control", Exposures: 5, Conversions: 0},
		{Key: "treatment", Exposures: 5, Conversions: 4},
	}, 30)
	if small.Winner != "" {
		t.Fatalf("small sample declared winner: %#v", small)
	}
	// Fewer than two variants cannot compare.
	one := Analyze([]VariantCounts{{Key: "control", Exposures: 100, Conversions: 10}}, 30)
	if one.Verdict != "inconclusive" || len(one.Variants) != 1 {
		t.Fatalf("single variant = %#v", one)
	}
	// Wilson intervals stay inside [0,1] and bracket the observed rate.
	row := win.Variants[0]
	if row.IntervalLow < 0 || row.IntervalHigh > 1 || row.IntervalLow > row.ConversionRate || row.IntervalHigh < row.ConversionRate {
		t.Fatalf("interval = %#v", row)
	}
	if got, _ := wilsonInterval(0, 0); got != 0 {
		t.Fatalf("empty interval = %v", got)
	}
}

func TestAnalyzeMoreThanTwoVariants(t *testing.T) {
	res := Analyze([]VariantCounts{
		{Key: "control", Exposures: 300, Conversions: 30},
		{Key: "short", Exposures: 300, Conversions: 35},
		{Key: "long", Exposures: 300, Conversions: 120},
	}, 30)
	if res.Verdict != "winner" || res.Winner != "long" || res.Challenger != "long" || res.Baseline != "control" {
		t.Fatalf("multi-variant = %#v", res)
	}
}
