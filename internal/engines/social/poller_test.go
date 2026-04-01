package social

// import (
// 	"net/http"
// 	"net/http/httptest"
// 	"testing"
// )

// func TestFetchStocktwitsMessages_ParsesMessages(t *testing.T) {
// 	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
// 		w.Header().Set("Content-Type", "application/json")
// 		w.Write([]byte(`{"messages":[
// 			{"body":"NVDA to the moon","entities":{"sentiment":{"basic":"Bullish"}}},
// 			{"body":"Buying more NVDA","entities":{"sentiment":{"basic":"Bullish"}}},
// 			{"body":"NVDA overvalued","entities":{"sentiment":{"basic":"Bearish"}}}
// 		]}`))
// 	}))
// 	defer srv.Close()

// 	messages, err := fetchStocktwitsMessages(srv.URL, "NVDA")
// 	if err != nil {
// 		t.Fatalf("fetchStocktwitsMessages: %v", err)
// 	}
// 	if len(messages) != 3 {
// 		t.Errorf("expected 3 messages, got %d", len(messages))
// 	}
// }

// func TestCountSentiment(t *testing.T) {
// 	messages := []stocktwitsMessage{
// 		{Entities: struct {
// 			Sentiment *struct{ Basic string `json:"basic"` } `json:"sentiment"`
// 		}{Sentiment: &struct{ Basic string `json:"basic"` }{"Bullish"}}},
// 		{Entities: struct {
// 			Sentiment *struct{ Basic string `json:"basic"` } `json:"sentiment"`
// 		}{Sentiment: &struct{ Basic string `json:"basic"` }{"Bullish"}}},
// 		{Entities: struct {
// 			Sentiment *struct{ Basic string `json:"basic"` } `json:"sentiment"`
// 		}{Sentiment: &struct{ Basic string `json:"basic"` }{"Bearish"}}},
// 	}
// 	bull, bear := countSentiment(messages)
// 	if bull != 2 {
// 		t.Errorf("expected 2 bullish, got %d", bull)
// 	}
// 	if bear != 1 {
// 		t.Errorf("expected 1 bearish, got %d", bear)
// 	}
// }

// func TestSentimentSignal_BullishMajority(t *testing.T) {
// 	sig, ok := sentimentSignal("NVDA", 12, 3)
// 	if !ok {
// 		t.Fatal("expected signal for bullish majority")
// 	}
// 	if sig.Direction != "BUY" {
// 		t.Errorf("expected BUY, got %s", sig.Direction)
// 	}
// }

// func TestSentimentSignal_BearishMajority(t *testing.T) {
// 	sig, ok := sentimentSignal("NVDA", 2, 10)
// 	if !ok {
// 		t.Fatal("expected signal for bearish majority")
// 	}
// 	if sig.Direction != "SELL" {
// 		t.Errorf("expected SELL, got %s", sig.Direction)
// 	}
// }

// func TestSentimentSignal_NoSignalBelowThreshold(t *testing.T) {
// 	_, ok := sentimentSignal("AAPL", 2, 1)
// 	if ok {
// 		t.Fatal("expected no signal below threshold")
// 	}
// }
