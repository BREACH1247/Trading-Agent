package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	stocktwitsBaseURL  = "https://api.stocktwits.com/api/2/streams/symbol"
	bullishThreshold   = 5 // min bullish messages to fire a BUY signal
	bearishThreshold   = 5 // min bearish messages to fire a SELL signal
	pollInterval       = 30 * time.Minute
)

type stocktwitsMessage struct {
	Body     string `json:"body"`
	Entities struct {
		Sentiment *struct {
			Basic string `json:"basic"` // "Bullish" or "Bearish"
		} `json:"sentiment"`
	} `json:"entities"`
}

type stocktwitsResponse struct {
	Messages []stocktwitsMessage `json:"messages"`
}

type Engine struct {
	groq       *groq.Client
	httpClient *http.Client
	watchlist  func() []string
}

func NewEngine(groqClient *groq.Client, watchlist func() []string) *Engine {
	return &Engine{
		groq:       groqClient,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		watchlist:  watchlist,
	}
}

func (e *Engine) Name() string { return string(signal.SourceSocial) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	// StockTwits public API is behind Cloudflare and requires auth.
	// Social engine is disabled until a free API is available.
	log.Println("social: engine disabled (no free public API available)")
	<-ctx.Done()
	return ctx.Err()
}

func (e *Engine) poll(q queue.Queue) {
	for _, ticker := range e.watchlist() {
		messages, err := fetchStocktwitsMessages(stocktwitsBaseURL, ticker)
		if err != nil {
			log.Printf("social: stocktwits %s: %v", ticker, err)
			continue
		}
		bullish, bearish := countSentiment(messages)

		sig, ok := sentimentSignal(ticker, bullish, bearish)
		if !ok {
			continue
		}
		if err := q.Publish(sig); err != nil {
			log.Printf("social: publish: %v", err)
		}
	}
}

func fetchStocktwitsMessages(baseURL, ticker string) ([]stocktwitsMessage, error) {
	url := fmt.Sprintf("%s/%s.json", baseURL, ticker)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "probo-agent/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r stocktwitsResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	return r.Messages, nil
}

func countSentiment(messages []stocktwitsMessage) (bullish, bearish int) {
	for _, m := range messages {
		if m.Entities.Sentiment == nil {
			continue
		}
		switch m.Entities.Sentiment.Basic {
		case "Bullish":
			bullish++
		case "Bearish":
			bearish++
		}
	}
	return
}

// sentimentSignal fires BUY on bullish majority, SELL on bearish majority.
func sentimentSignal(ticker string, bullish, bearish int) (signal.Signal, bool) {
	total := bullish + bearish
	if total == 0 {
		return signal.Signal{}, false
	}

	var dir signal.Direction
	var dominant int

	if bullish >= bearishThreshold && bullish > bearish {
		dir = signal.BUY
		dominant = bullish
	} else if bearish >= bearishThreshold && bearish > bullish {
		dir = signal.SELL
		dominant = bearish
	} else {
		return signal.Signal{}, false
	}

	confidence := math.Min(0.5+float64(dominant)/float64(total)*0.3, 0.80)
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceSocial,
		Ticker:        ticker,
		Direction:     dir,
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("StockTwits: %d bullish / %d bearish", bullish, bearish),
		CreatedAt:     time.Now(),
	}, true
}
