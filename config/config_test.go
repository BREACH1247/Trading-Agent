package config

import (
	"os"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	os.Unsetenv("MIN_EDGE")
	os.Unsetenv("MAX_DRAWDOWN")
	os.Unsetenv("ANALYST_ENABLED")
	os.Unsetenv("ANALYST_APPROVAL_TIMEOUT_MINUTES")
	cfg := Load()
	if cfg.MinEdge != 0.15 {
		t.Errorf("expected MinEdge 0.15, got %f", cfg.MinEdge)
	}
	if cfg.KellyFraction != 0.25 {
		t.Errorf("expected KellyFraction 0.25, got %f", cfg.KellyFraction)
	}
	if cfg.MaxPositions != 5 {
		t.Errorf("expected MaxPositions 5, got %d", cfg.MaxPositions)
	}
	if cfg.VIXHaltThreshold != 30.0 {
		t.Errorf("expected VIXHaltThreshold 30.0, got %f", cfg.VIXHaltThreshold)
	}
	if cfg.AlpacaPaper != true {
		t.Errorf("expected AlpacaPaper true by default")
	}
	if cfg.AnalystEnabled {
		t.Errorf("expected AnalystEnabled false by default")
	}
	if cfg.HITLApprovalTimeoutMin != 15 {
		t.Errorf("expected default HITL timeout 15, got %d", cfg.HITLApprovalTimeoutMin)
	}
}

func TestLoad_EnvOverride(t *testing.T) {
	os.Setenv("ALPACA_API_KEY", "test-key")
	os.Setenv("TELEGRAM_CHAT_ID", "12345")
	defer os.Unsetenv("ALPACA_API_KEY")
	defer os.Unsetenv("TELEGRAM_CHAT_ID")
	cfg := Load()
	if cfg.AlpacaAPIKey != "test-key" {
		t.Errorf("expected AlpacaAPIKey test-key, got %s", cfg.AlpacaAPIKey)
	}
	if cfg.TelegramChatID != 12345 {
		t.Errorf("expected TelegramChatID 12345, got %d", cfg.TelegramChatID)
	}
}

func TestLoad_GeminiAPIKey(t *testing.T) {
	os.Setenv("GEMINI_API_KEY", "test-gemini-key")
	defer os.Unsetenv("GEMINI_API_KEY")
	cfg := Load()
	if cfg.GeminiAPIKey != "test-gemini-key" {
		t.Fatalf("expected GeminiAPIKey=test-gemini-key, got %q", cfg.GeminiAPIKey)
	}
}

func TestLoad_AnalystHITL(t *testing.T) {
	os.Setenv("ANALYST_ENABLED", "true")
	os.Setenv("ANALYST_APPROVAL_TIMEOUT_MINUTES", "7")
	defer os.Unsetenv("ANALYST_ENABLED")
	defer os.Unsetenv("ANALYST_APPROVAL_TIMEOUT_MINUTES")
	cfg := Load()
	if !cfg.AnalystEnabled {
		t.Fatal("expected AnalystEnabled")
	}
	if cfg.HITLApprovalTimeoutMin != 7 {
		t.Fatalf("expected HITLApprovalTimeoutMin 7, got %d", cfg.HITLApprovalTimeoutMin)
	}
}
