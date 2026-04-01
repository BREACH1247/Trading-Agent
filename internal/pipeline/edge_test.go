package pipeline

import (
	"testing"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestCalibrate_ScalesConfidence(t *testing.T) {
	sig := signal.Signal{RawConfidence: 0.80}
	result := calibrate(sig, 0.60) // engine was right 60% of the time
	expected := 0.80 * 0.60
	if result.CalibratedProb != expected {
		t.Errorf("expected CalibratedProb %f, got %f", expected, result.CalibratedProb)
	}
}

func TestEdge_CalculatedCorrectly(t *testing.T) {
	sig := signal.Signal{CalibratedProb: 0.72}
	result := withEdge(sig)
	expected := sig.CalibratedProb - 0.50 // Use same expression as implementation
	if result.Edge != expected {
		t.Errorf("expected Edge %f, got %f", expected, result.Edge)
	}
}

func TestFilter_RejectsBelowThreshold(t *testing.T) {
	sig := signal.Signal{Edge: 0.10}
	if passesEdgeFilter(sig, 0.15) {
		t.Error("expected signal with Edge 0.10 to be rejected at threshold 0.15")
	}
}

func TestFilter_AcceptsAboveThreshold(t *testing.T) {
	sig := signal.Signal{Edge: 0.20}
	if !passesEdgeFilter(sig, 0.15) {
		t.Error("expected signal with Edge 0.20 to pass at threshold 0.15")
	}
}
