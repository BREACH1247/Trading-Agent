package news

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchNews_ParsesItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"id":1,"headline":"NVDA beats estimates","summary":"Strong demand for Blackwell chips","datetime":1700000000,"related":"NVDA"}]`))
	}))
	defer srv.Close()

	items, err := fetchNews(srv.URL, "NVDA", "test-key")
	if err != nil {
		t.Fatalf("fetchNews: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].Headline != "NVDA beats estimates" {
		t.Errorf("unexpected headline: %s", items[0].Headline)
	}
}

func TestDedup_FiltersSeenIDs(t *testing.T) {
	seen := map[int64]bool{1: true}
	items := []newsItem{{ID: 1}, {ID: 2}}
	filtered := dedup(items, seen)
	if len(filtered) != 1 {
		t.Errorf("expected 1 after dedup, got %d", len(filtered))
	}
	if filtered[0].ID != 2 {
		t.Errorf("expected ID 2, got %d", filtered[0].ID)
	}
}
