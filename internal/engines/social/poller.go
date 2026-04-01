package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/queue"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	finnhubSentimentURL = "https://finnhub.io/api/v1/news-sentiment"
	pollInterval        = 30 * time.Minute

	// Minimum bullish/bearish percent to fire a signal.
	sentimentThreshold = 0.60
	// Minimum buzz ratio (articles this week vs weekly average) to confirm conviction.
	minBuzz = 1.0
)

type finnhubSentimentResponse struct {
	Buzz struct {
		ArticlesInLastWeek int     `json:"articlesInLastWeek"`
		Buzz               float64 `json:"buzz"`
		WeeklyAverage      float64 `json:"weeklyAverage"`
	} `json:"buzz"`
	Sentiment struct {
		BullishPercent float64 `json:"bullishPercent"`
		BearishPercent float64 `json:"bearishPercent"`
	} `json:"sentiment"`
	Symbol string `json:"symbol"`
}

type Engine struct {
	finnhubKey string
	httpClient *http.Client
	watchlist  func() []string
}

func NewEngine(finnhubKey string, watchlist func() []string) *Engine {
	return &Engine{
		finnhubKey: finnhubKey,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		watchlist:  watchlist,
	}
}

func (e *Engine) Name() string { return string(signal.SourceSocial) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	// Finnhub news-sentiment endpoint requires a premium plan.
	// Social engine is disabled until a free sentiment source is available.
	log.Println("social: engine disabled (Finnhub news-sentiment requires premium)")
	<-ctx.Done()
	return ctx.Err()
}

func (e *Engine) poll(ctx context.Context, q queue.Queue) {
	tickers := e.watchlist()
	for _, sym := range tickers {
		select {
		case <-ctx.Done():
			return
		default:
		}
		resp, err := e.fetchSentiment(sym)
		if err != nil {
			log.Printf("social: finnhub sentiment %s: %v", sym, err)
			time.Sleep(2 * time.Second)
			continue
		}
		sig, ok := toSignal(resp)
		if !ok {
			time.Sleep(time.Second)
			continue
		}
		if err := q.Publish(sig); err != nil {
			log.Printf("social: publish %s: %v", sym, err)
		}
		time.Sleep(2 * time.Second) // stay well under 60 req/min
	}
}

func (e *Engine) fetchSentiment(symbol string) (finnhubSentimentResponse, error) {
	url := fmt.Sprintf("%s?symbol=%s&token=%s", finnhubSentimentURL, symbol, e.finnhubKey)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return finnhubSentimentResponse{}, err
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return finnhubSentimentResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return finnhubSentimentResponse{}, fmt.Errorf("status %d", resp.StatusCode)
	}
	var r finnhubSentimentResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return finnhubSentimentResponse{}, err
	}
	return r, nil
}

// toSignal converts a Finnhub sentiment response into a trading signal.
// Returns false when sentiment is neutral or buzz is too low to be meaningful.
func toSignal(r finnhubSentimentResponse) (signal.Signal, bool) {
	if r.Buzz.Buzz < minBuzz {
		return signal.Signal{}, false // not enough article activity
	}

	bull := r.Sentiment.BullishPercent
	bear := r.Sentiment.BearishPercent

	var dir signal.Direction
	var conf float64

	switch {
	case bull >= sentimentThreshold && bull > bear:
		dir = signal.BUY
		conf = bull
	case bear >= sentimentThreshold && bear > bull:
		dir = signal.SELL
		conf = bear
	default:
		return signal.Signal{}, false
	}

	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceSocial,
		Ticker:        r.Symbol,
		Direction:     dir,
		RawConfidence: conf,
		Reasoning: fmt.Sprintf(
			"Finnhub sentiment: %.0f%% bullish / %.0f%% bearish (buzz %.2f×)",
			bull*100, bear*100, r.Buzz.Buzz,
		),
		CreatedAt: time.Now(),
	}, true
}
