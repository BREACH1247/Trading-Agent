package pipeline

import (
	"testing"
)

func TestKellySize_CalculatesCorrectly(t *testing.T) {
	// Edge=0.20, Odds=1.0 (even bet), Kelly=0.25, Portfolio=$1000
	size := kellySize(0.20, 1.0, 0.25, 1000.0)
	expected := 0.20 / 1.0 * 0.25 * 1000.0 // = $50
	if size != expected {
		t.Errorf("expected kelly size %f, got %f", expected, size)
	}
}

func TestKellySize_CapsAtMaxPosition(t *testing.T) {
	// Very high edge should still be capped at 20% of portfolio
	size := kellySize(0.90, 1.0, 0.25, 1000.0)
	if size > 1000.0*0.20 {
		t.Errorf("kelly size %f exceeds 20%% max position", size)
	}
}
