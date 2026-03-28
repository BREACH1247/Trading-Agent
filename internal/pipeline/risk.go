package pipeline

import "math"

// kellySize computes the recommended position size in $.
// edge: CalibratedProb - 0.5, odds: payout ratio (1.0 for stocks),
// kellyFraction: quarter-kelly = 0.25, portfolioValue: total equity.
// Result is capped at 20% of portfolioValue.
func kellySize(edge, odds, kellyFraction, portfolioValue float64) float64 {
	if odds == 0 {
		return 0
	}
	raw := (edge / odds) * kellyFraction * portfolioValue
	max := portfolioValue * 0.20
	return math.Min(raw, max)
}

// KellySize is the exported version used by the orchestrator.
func KellySize(edge, odds, kellyFraction, portfolioValue float64) float64 {
	return kellySize(edge, odds, kellyFraction, portfolioValue)
}
