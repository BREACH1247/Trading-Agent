package analyst

import (
	"testing"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestDistinctSourcesForDirection(t *testing.T) {
	sigs := []signal.Signal{
		{Source: signal.SourceNews, Direction: signal.BUY},
		{Source: signal.SourceNews, Direction: signal.BUY},
		{Source: signal.SourceTechnical, Direction: signal.BUY},
		{Source: signal.SourceMacro, Direction: signal.SELL},
	}
	if n := DistinctSourcesForDirection(sigs, signal.BUY); n != 2 {
		t.Fatalf("BUY sources: got %d want 2", n)
	}
	if n := DistinctSourcesForDirection(sigs, signal.SELL); n != 1 {
		t.Fatalf("SELL sources: got %d want 1", n)
	}
}

func TestHasSourceConvergence(t *testing.T) {
	sigs := []signal.Signal{
		{Source: signal.SourceNews, Direction: signal.BUY},
		{Source: signal.SourceTechnical, Direction: signal.BUY},
	}
	if !HasSourceConvergence(sigs, signal.BUY, 2) {
		t.Fatal("expected convergence")
	}
	if HasSourceConvergence(sigs[:1], signal.BUY, 2) {
		t.Fatal("expected no convergence with one signal")
	}
}
