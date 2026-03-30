package analyst

import (
	"context"
	"testing"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestWaitApprovalDecision_Approve(t *testing.T) {
	ch := make(chan bool, 1)
	ch <- true

	got, err := waitApprovalDecision(context.Background(), ch, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !got {
		t.Fatal("expected proceed true on approve")
	}
}

func TestWaitApprovalDecision_Reject(t *testing.T) {
	ch := make(chan bool, 1)
	ch <- false

	got, err := waitApprovalDecision(context.Background(), ch, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if got {
		t.Fatal("expected proceed false on reject")
	}
}

func TestWaitApprovalDecision_TimeoutProceeds(t *testing.T) {
	ch := make(chan bool)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	got, err := waitApprovalDecision(ctx, ch, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !got {
		t.Fatal("expected proceed true on timeout")
	}
}

func TestWaitApprovalDecision_ContextCancel(t *testing.T) {
	ch := make(chan bool)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := waitApprovalDecision(ctx, ch, time.Minute)
	if err == nil {
		t.Fatal("expected context error")
	}
}

func TestFormatApprovalMessage(t *testing.T) {
	s := formatApprovalMessage("NVDA", Recommendation{
		Direction:  signal.BUY,
		Confidence: 0.84,
		Thesis:     "Strong momentum.",
	})
	if s == "" {
		t.Fatal("empty message")
	}
}
