package pipeline

import (
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

// calibrate adjusts a signal's raw confidence by the engine's historical accuracy.
func calibrate(sig signal.Signal, engineAccuracy float64) signal.Signal {
	sig.CalibratedProb = sig.RawConfidence * engineAccuracy
	return sig
}

// withEdge computes Edge = CalibratedProb - 0.5 (neutral baseline).
func withEdge(sig signal.Signal) signal.Signal {
	sig.Edge = sig.CalibratedProb - 0.50
	return sig
}

// passesEdgeFilter returns true if signal edge exceeds the minimum threshold.
func passesEdgeFilter(sig signal.Signal, minEdge float64) bool {
	if sig.Edge < 0 {
		return sig.Edge < -minEdge // also pass strong SELL signals
	}
	return sig.Edge >= minEdge
}

// PassesEdgeFilter is the exported version used by the orchestrator.
func PassesEdgeFilter(sig signal.Signal, minEdge float64) bool {
	return passesEdgeFilter(sig, minEdge)
}
