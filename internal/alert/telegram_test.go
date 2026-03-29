package alert

import (
	"testing"
)

func TestFormatSignalAlert(t *testing.T) {
	msg := formatSignalAlert("NVDA", "BUY", 0.21, "Strong Blackwell demand from MSFT capex")
	if len(msg) == 0 {
		t.Fatal("expected non-empty message")
	}
	if !contains(msg, "NVDA") {
		t.Error("expected NVDA in message")
	}
	if !contains(msg, "BUY") {
		t.Error("expected BUY in message")
	}
	if !contains(msg, "0.21") {
		t.Error("expected edge in message")
	}
}

func TestFormatTradeAlert(t *testing.T) {
	msg := formatTradeAlert("NVDA", "BUY", 24.50, 127.40)
	if !contains(msg, "24.50") {
		t.Error("expected amount in message")
	}
	if !contains(msg, "127.40") {
		t.Error("expected price in message")
	}
}

func TestFormatPnLAlert(t *testing.T) {
	msg := formatPnLAlert("NVDA", 3.20, 13.3)
	if !contains(msg, "3.20") {
		t.Error("expected pnl in message")
	}
	if !contains(msg, "13.3") {
		t.Error("expected pct in message")
	}
}

func TestCallbackRouter_RouteApprove(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	ch := make(chan bool, 1)
	r.pending["abc123"] = ch

	r.route("approve:abc123")

	select {
	case result := <-ch:
		if !result {
			t.Fatal("expected true for approve")
		}
	default:
		t.Fatal("no value sent to channel")
	}
}

func TestCallbackRouter_RouteReject(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	ch := make(chan bool, 1)
	r.pending["xyz789"] = ch

	r.route("reject:xyz789")

	select {
	case result := <-ch:
		if result {
			t.Fatal("expected false for reject")
		}
	default:
		t.Fatal("no value sent to channel")
	}
}

func TestCallbackRouter_RouteUnknownID(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	// Must not panic when ID is not found
	r.route("approve:nonexistent")
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
