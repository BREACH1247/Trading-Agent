package ollama

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassifier_Classify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"message":{"role":"assistant","content":"SELL|0.6|Risk off"}}`))
	}))
	defer srv.Close()

	c := NewClassifier(srv.URL, "llama3.2:3b")
	dir, conf, reason, err := c.Classify(context.Background(), "Fed hikes", "macro")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "SELL" || conf != 0.6 || reason != "Risk off" {
		t.Errorf("got %s %f %q", dir, conf, reason)
	}
}
