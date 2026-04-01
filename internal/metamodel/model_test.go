package metamodel

import (
	"testing"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestCombine_WeightedAverage(t *testing.T) {
	signals := []signal.Signal{
		{Source: signal.SourceNews, CalibratedProb: 0.72, Direction: signal.BUY},
		{Source: signal.SourceTechnical, CalibratedProb: 0.65, Direction: signal.BUY},
	}
	weights := map[string]float64{
		string(signal.SourceNews):      0.60,
		string(signal.SourceTechnical): 0.40,
	}
	metaProb := combine(signals, weights)
	expected := (0.72*0.60 + 0.65*0.40) / (0.60 + 0.40)
	if abs(metaProb-expected) > 0.001 {
		t.Errorf("expected metaProb %f, got %f", expected, metaProb)
	}
}

func TestCombine_ConflictingSignalsMidrange(t *testing.T) {
	signals := []signal.Signal{
		{Source: signal.SourceNews, CalibratedProb: 0.80, Direction: signal.BUY},
		{Source: signal.SourceTechnical, CalibratedProb: 0.20, Direction: signal.SELL},
	}
	weights := map[string]float64{
		string(signal.SourceNews):      0.5,
		string(signal.SourceTechnical): 0.5,
	}
	metaProb := combine(signals, weights)
	// Should be near 0.5 (no clear edge)
	if metaProb > 0.6 || metaProb < 0.4 {
		t.Errorf("conflicting signals should yield metaProb near 0.5, got %f", metaProb)
	}
}

func TestUpdateWeights_NormalizesToOne(t *testing.T) {
	accuracy := map[string]float64{
		"news":      0.65,
		"technical": 0.55,
		"social":    0.45,
	}
	weights := updateWeights(accuracy)
	total := 0.0
	for _, w := range weights {
		total += w
	}
	if abs(total-1.0) > 0.001 {
		t.Errorf("weights should sum to 1.0, got %f", total)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
