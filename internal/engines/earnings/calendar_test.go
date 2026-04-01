package earnings

import (
	"testing"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestPreEarningsSignal_ThreeDaysBefore(t *testing.T) {
	earningsDate := time.Now().AddDate(0, 0, 3) // 3 days from now
	sig, ok := preEarningsSignal("NVDA", earningsDate, 0.72, 0.68)
	if !ok {
		t.Fatal("expected signal 3 days before earnings")
	}
	if sig.Direction != signal.BUY {
		t.Errorf("expected BUY for pre-earnings, got %s", sig.Direction)
	}
	if sig.Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", sig.Ticker)
	}
}

func TestPreEarningsSignal_TooFarOut(t *testing.T) {
	earningsDate := time.Now().AddDate(0, 0, 10)
	_, ok := preEarningsSignal("AAPL", earningsDate, 0.5, 0.5)
	if ok {
		t.Fatal("expected no signal when earnings > 4 days away")
	}
}

func TestPostEarningsSignal_Beat(t *testing.T) {
	sig, ok := postEarningsSignal("TSLA", 2.50, 2.10) // actual beat estimate
	if !ok {
		t.Fatal("expected signal on earnings beat")
	}
	if sig.Direction != signal.BUY {
		t.Errorf("expected BUY on beat, got %s", sig.Direction)
	}
}

func TestPostEarningsSignal_Miss(t *testing.T) {
	sig, ok := postEarningsSignal("TSLA", 1.80, 2.10) // miss
	if !ok {
		t.Fatal("expected signal on earnings miss")
	}
	if sig.Direction != signal.SELL {
		t.Errorf("expected SELL on miss, got %s", sig.Direction)
	}
}
