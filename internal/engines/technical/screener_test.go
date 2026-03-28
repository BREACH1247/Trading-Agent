package technical

import (
	"testing"
)

func TestVelocitySignal_BuyOnRise(t *testing.T) {
	sig, ok := velocitySignal("NVDA", 3.5, 2.8)
	if !ok {
		t.Fatal("expected signal for high velocity")
	}
	if sig.Direction != "BUY" {
		t.Errorf("expected BUY for positive velocity, got %s", sig.Direction)
	}
	if sig.Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", sig.Ticker)
	}
}

func TestVelocitySignal_SellOnFall(t *testing.T) {
	sig, ok := velocitySignal("TSMC", -4.0, 3.2)
	if !ok {
		t.Fatal("expected signal for high negative velocity")
	}
	if sig.Direction != "SELL" {
		t.Errorf("expected SELL for negative velocity, got %s", sig.Direction)
	}
}

func TestVelocitySignal_NoSignalBelowThreshold(t *testing.T) {
	_, ok := velocitySignal("AAPL", 0.5, 1.1)
	if ok {
		t.Fatal("expected no signal for low velocity and volume")
	}
}
