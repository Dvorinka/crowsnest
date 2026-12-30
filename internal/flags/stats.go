package flags

import (
	"math"
	"sort"
)

// Experiment analysis uses the beta-binomial Bayes factor with independent
// Beta(1,1) priors on the two conversion rates against a pooled null:
//
//	BF10 = B(xA+1, nA-xA+1) * B(xB+1, nB-xB+1) / B(xA+xB+1, nA+nB-xA-xB+1)
//
// Under the null the mixture likelihood ratio is a martingale, so the Bayes
// factor stays valid at any read time (optional stopping / peeking is allowed
// without alpha inflation). Verdicts require BF10 >= 10 and at least minSample
// exposures in both arms; BF10 <= 0.1 is reported as evidence for no winner.
// Conversion rate intervals are Wilson score intervals at 95%.

const (
	MethodBetaBinomial = "beta-binomial-bayes-factor"
	PriorBeta11        = "beta(1,1)"
	DefaultThreshold   = 10.0
	DefaultMinSample   = 30
	wilsonZ            = 1.959963984540054
)

// VariantCounts is aggregate exposure/conversion data for one variant.
type VariantCounts struct {
	Key         string `json:"key"`
	Exposures   int    `json:"exposures"`
	Conversions int    `json:"conversions"`
}

// VariantStats is one variant's result row.
type VariantStats struct {
	Key            string  `json:"key"`
	Exposures      int     `json:"exposures"`
	Conversions    int     `json:"conversions"`
	ConversionRate float64 `json:"conversionRate"`
	IntervalLow    float64 `json:"intervalLow"`
	IntervalHigh   float64 `json:"intervalHigh"`
}

// ExperimentResult is the read-time sequential analysis.
type ExperimentResult struct {
	Method         string         `json:"method"`
	Prior          string         `json:"prior"`
	BayesFactor    float64        `json:"bayesFactor"`
	Threshold      float64        `json:"threshold"`
	MinSample      int            `json:"minSample"`
	Verdict        string         `json:"verdict"`
	Winner         string         `json:"winner,omitempty"`
	Baseline       string         `json:"baseline"`
	Challenger     string         `json:"challenger,omitempty"`
	Variants       []VariantStats `json:"variants"`
	TotalExposures int            `json:"totalExposures"`
	Notes          string         `json:"notes"`
}

// Analyze computes sequential experiment statistics. The first supplied
// variant is the baseline (control); every other variant is compared to it.
func Analyze(counts []VariantCounts, minSample int) ExperimentResult {
	if minSample < 1 {
		minSample = DefaultMinSample
	}
	sorted := append([]VariantCounts(nil), counts...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Key < sorted[j].Key })
	stats := make([]VariantStats, 0, len(sorted))
	total := 0
	for _, c := range sorted {
		if c.Conversions < 0 {
			c.Conversions = 0
		}
		if c.Exposures < c.Conversions {
			c.Exposures = c.Conversions
		}
		rate := 0.0
		if c.Exposures > 0 {
			rate = float64(c.Conversions) / float64(c.Exposures)
		}
		low, high := wilsonInterval(c.Conversions, c.Exposures)
		stats = append(stats, VariantStats{
			Key: c.Key, Exposures: c.Exposures, Conversions: c.Conversions,
			ConversionRate: rate, IntervalLow: low, IntervalHigh: high,
		})
		total += c.Exposures
	}
	result := ExperimentResult{
		Method: MethodBetaBinomial, Prior: PriorBeta11, Threshold: DefaultThreshold, MinSample: minSample,
		Verdict: "inconclusive", BayesFactor: 1, Variants: stats, TotalExposures: total,
		Notes: "Sequential Bayes factor (beta-binomial, Beta(1,1) priors); safe to read at any time without peeking adjustment. Verdict needs BF >= 10 and at least minSample exposures per arm.",
	}
	if len(stats) < 2 {
		result.Notes = "At least two variants with exposures are needed for a comparison."
		return result
	}
	baseline := stats[0]
	result.Baseline = baseline.Key
	bestBF := 0.0
	bestChallenger := ""
	bestWinner := ""
	sufficient := baseline.Exposures >= minSample
	for _, arm := range stats[1:] {
		if arm.Exposures == 0 || baseline.Exposures == 0 {
			continue
		}
		bf := bayesFactor(baseline.Conversions, baseline.Exposures, arm.Conversions, arm.Exposures)
		if bf > bestBF {
			bestBF = bf
			bestChallenger = arm.Key
			if arm.ConversionRate >= baseline.ConversionRate {
				bestWinner = arm.Key
			} else {
				bestWinner = baseline.Key
			}
		}
		if arm.Exposures < minSample {
			sufficient = false
		}
	}
	if bestBF > 0 {
		result.BayesFactor = bestBF
		result.Challenger = bestChallenger
	}
	if bestBF >= DefaultThreshold && sufficient {
		result.Verdict = "winner"
		result.Winner = bestWinner
	} else if bestBF > 0 && bestBF <= 1/DefaultThreshold && sufficient {
		result.Verdict = "no_winner"
		result.Notes = "Evidence favors no difference (BF <= 0.1) with adequate sample size."
	} else if !sufficient {
		result.Notes = "Sample size is below minSample for an arm; keep collecting before deciding."
	}
	return result
}

// bayesFactor returns the beta-binomial Bayes factor for H1 (independent
// rates) against H0 (equal rates) with Beta(1,1) priors.
func bayesFactor(xA, nA, xB, nB int) float64 {
	if nA <= 0 || nB <= 0 || xA < 0 || xB < 0 || xA > nA || xB > nB {
		return 0
	}
	logBF := logBeta(float64(xA+1), float64(nA-xA+1)) + logBeta(float64(xB+1), float64(nB-xB+1)) -
		logBeta(float64(xA+xB+1), float64(nA+nB-xA-xB+1))
	bf := math.Exp(logBF)
	if math.IsInf(bf, 0) || math.IsNaN(bf) {
		return 0
	}
	return bf
}

func logBeta(a, b float64) float64 {
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	lab, _ := math.Lgamma(a + b)
	return la + lb - lab
}

func wilsonInterval(successes, n int) (float64, float64) {
	if n <= 0 {
		return 0, 0
	}
	p := float64(successes) / float64(n)
	z := wilsonZ
	denom := 1 + z*z/float64(n)
	center := (p + z*z/(2*float64(n))) / denom
	half := z * math.Sqrt(p*(1-p)/float64(n)+z*z/(4*float64(n)*float64(n))) / denom
	low := center - half
	high := center + half
	if low < 0 {
		low = 0
	}
	if high > 1 {
		high = 1
	}
	return low, high
}
