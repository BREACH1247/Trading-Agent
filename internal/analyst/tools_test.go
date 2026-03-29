// internal/analyst/tools_test.go
package analyst

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRecentNews(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]interface{}{
			{"id": 1, "headline": "NVDA beats earnings", "summary": "Beat by 12%"},
			{"id": 2, "headline": "NVDA raises guidance", "summary": "FY2026 up 20%"},
		})
	}))
	defer srv.Close()

	result, err := fetchRecentNews(context.Background(), "testkey", "NVDA", srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "NVDA beats earnings") {
		t.Fatalf("expected headline in result, got: %s", result)
	}
}

func TestCheckEarnings_Upcoming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"earningsCalendar": []map[string]interface{}{
				{"symbol": "NVDA", "date": "2026-04-15", "epsEstimate": 1.45, "epsActual": 0},
			},
		})
	}))
	defer srv.Close()

	result, err := checkEarnings(context.Background(), "testkey", "NVDA", srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "2026-04-15") {
		t.Fatalf("expected date in result, got: %s", result)
	}
}

func TestGetMacroContext(t *testing.T) {
	result := getMacroContext(func() string { return "Fed held rates, risk-on" })
	if result != "Fed held rates, risk-on" {
		t.Fatalf("unexpected: %s", result)
	}
}
