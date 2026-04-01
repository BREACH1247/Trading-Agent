package queue

import (
	"testing"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestChannelQueue_PublishSubscribe(t *testing.T) {
	q := NewChannelQueue(10)
	defer q.Close()

	sig := signal.Signal{ID: "test-1", Ticker: "NVDA", Direction: signal.BUY}
	if err := q.Publish(sig); err != nil {
		t.Fatalf("publish failed: %v", err)
	}

	ch := q.Subscribe()
	select {
	case received := <-ch:
		if received.ID != "test-1" {
			t.Errorf("expected ID test-1, got %s", received.ID)
		}
		if received.Direction != signal.BUY {
			t.Errorf("expected BUY, got %s", received.Direction)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for signal")
	}
}

func TestChannelQueue_PublishAfterClose(t *testing.T) {
	q := NewChannelQueue(1)
	q.Close()
	if err := q.Publish(signal.Signal{}); err == nil {
		t.Fatal("expected error publishing to closed queue")
	}
}
