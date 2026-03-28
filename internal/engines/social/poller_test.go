package social

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchRedditMentions_ParsesPosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"children":[{"data":{"title":"NVDA to the moon","selftext":"Buying calls on NVDA","score":1500}},{"data":{"title":"Another NVDA post","selftext":"","score":200}}]}}`))
	}))
	defer srv.Close()

	posts, err := fetchRedditPosts(srv.URL+"/r/wallstreetbets/search.json", "NVDA")
	if err != nil {
		t.Fatalf("fetchRedditPosts: %v", err)
	}
	if len(posts) != 2 {
		t.Errorf("expected 2 posts, got %d", len(posts))
	}
}

func TestMentionVelocitySignal_HighMentions(t *testing.T) {
	sig, ok := mentionVelocitySignal("GME", 45, 8, "lots of bullish posts about GME squeeze")
	if !ok {
		t.Fatal("expected signal for high mention velocity")
	}
	if sig.Direction != "BUY" {
		t.Errorf("expected BUY, got %s", sig.Direction)
	}
}

func TestMentionVelocitySignal_LowMentions(t *testing.T) {
	_, ok := mentionVelocitySignal("AAPL", 3, 5, "some text")
	if ok {
		t.Fatal("expected no signal for low mention count")
	}
}
