// internal/analyst/agent_test.go
package analyst

import (
	"os"
	"testing"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestSummarizeSignals(t *testing.T) {
	sigs := []signal.Signal{
		{Source: signal.SourceNews, Direction: signal.BUY, RawConfidence: 0.80},
		{Source: signal.SourceEarnings, Direction: signal.BUY, RawConfidence: 0.75},
	}
	result := summarizeSignals(sigs)
	if result == "" {
		t.Fatal("expected non-empty summary")
	}
}

func TestParseRecommendation_Valid(t *testing.T) {
	tests := []struct {
		input string
		dir   signal.Direction
		conf  float64
	}{
		{"BUY|0.82|Strong earnings momentum.", signal.BUY, 0.82},
		{"SELL|0.70|Bearish macro environment.", signal.SELL, 0.70},
		{"HOLD|0.51|Insufficient conviction.", signal.HOLD, 0.51},
	}
	for _, tt := range tests {
		rec, err := parseRecommendation(tt.input)
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", tt.input, err)
		}
		if rec.Direction != tt.dir {
			t.Fatalf("input %q: expected dir %s got %s", tt.input, tt.dir, rec.Direction)
		}
		if rec.Confidence != tt.conf {
			t.Fatalf("input %q: expected conf %f got %f", tt.input, tt.conf, rec.Confidence)
		}
		if rec.Thesis == "" {
			t.Fatalf("input %q: expected non-empty thesis", tt.input)
		}
	}
}

func TestParseRecommendation_Invalid(t *testing.T) {
	_, err := parseRecommendation("NOTVALID")
	if err == nil {
		t.Fatal("expected error for invalid format")
	}
}

func TestParseRecommendation_InvalidDirection(t *testing.T) {
	_, err := parseRecommendation("LONG|0.5|unsupported direction")
	if err == nil {
		t.Fatal("expected error for invalid direction")
	}
}

// TestAnalyze_Integration calls the real Gemini API. Skip if key is not set.
func TestAnalyze_Integration(t *testing.T) {
	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		t.Skip("GEMINI_API_KEY not set — skipping integration test")
	}
	a := New(key, os.Getenv("FINNHUB_API_KEY"), func() string { return "Fed held rates, risk-on" })
	sigs := []signal.Signal{
		{Source: signal.SourceNews, Direction: signal.BUY, RawConfidence: 0.80},
		{Source: signal.SourceEarnings, Direction: signal.BUY, RawConfidence: 0.75},
	}
	rec, err := a.Analyze(t.Context(), "NVDA", sigs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Direction == "" {
		t.Fatal("expected non-empty direction")
	}
	if rec.Thesis == "" {
		t.Fatal("expected non-empty thesis")
	}
	t.Logf("recommendation: %s|%.2f|%s", rec.Direction, rec.Confidence, rec.Thesis)
}
