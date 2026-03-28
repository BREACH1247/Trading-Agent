package alpacaclient

import (
	"testing"
)

func TestNormalizePrice(t *testing.T) {
	tests := []struct {
		price    float64
		expected float64
	}{
		{100.0, 100.0},
		{0.0, 0.0},
		{-5.0, 0.0}, // negative price should clamp to 0
	}
	for _, tt := range tests {
		got := normalizePrice(tt.price)
		if got != tt.expected {
			t.Errorf("normalizePrice(%f) = %f, want %f", tt.price, got, tt.expected)
		}
	}
}

func TestMomentumScore(t *testing.T) {
	score := momentumScore(5.0, 2.5, 10)
	if score <= 0 {
		t.Errorf("expected positive momentum score, got %f", score)
	}
	// higher velocity = higher score
	score2 := momentumScore(10.0, 2.5, 10)
	if score2 <= score {
		t.Errorf("expected higher score for higher velocity")
	}
}
