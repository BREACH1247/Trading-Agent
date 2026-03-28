package groq

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassify_ParsesResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"BUY|0.75|Jensen Huang signals strong Blackwell demand"}}]}`))
	}))
	defer srv.Close()

	c := &Client{
		apiKey:  "test",
		baseURL: srv.URL,
		http:    &http.Client{},
	}

	dir, conf, reason, err := c.Classify("NVDA rallies on AI chip demand", "NVDA")
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if dir != "BUY" {
		t.Errorf("expected BUY, got %s", dir)
	}
	if conf != 0.75 {
		t.Errorf("expected 0.75, got %f", conf)
	}
	if reason != "Jensen Huang signals strong Blackwell demand" {
		t.Errorf("unexpected reason: %s", reason)
	}
}

func TestClassify_HandlesInvalidResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()

	c := &Client{apiKey: "test", baseURL: srv.URL, http: &http.Client{}}
	_, _, _, err := c.Classify("some text", "AAPL")
	if err == nil {
		t.Fatal("expected error on empty choices")
	}
}
