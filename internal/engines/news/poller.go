package news

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const finnhubNewsURL = "https://finnhub.io/api/v1/company-news"
const pollInterval = 5 * time.Minute

type newsItem struct {
	ID       int64  `json:"id"`
	Headline string `json:"headline"`
	Summary  string `json:"summary"`
	DateTime int64  `json:"datetime"`
	Related  string `json:"related"`
}

type Engine struct {
	finnhubKey string
	groq       *groq.Client
	httpClient *http.Client
	seen       map[int64]bool
	watchlist  func() []string // returns current active tickers
}

func NewEngine(finnhubKey string, groqClient *groq.Client, watchlist func() []string) *Engine {
	return &Engine{
		finnhubKey: finnhubKey,
		groq:       groqClient,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		seen:       make(map[int64]bool),
		watchlist:  watchlist,
	}
}

func (e *Engine) Name() string { return string(signal.SourceNews) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	e.poll(q)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			e.poll(q)
		}
	}
}

func (e *Engine) poll(q queue.Queue) {
	for _, ticker := range e.watchlist() {
		items, err := fetchNews(finnhubNewsURL, ticker, e.finnhubKey)
		if err != nil {
			log.Printf("news: fetch %s: %v", ticker, err)
			continue
		}
		fresh := dedup(items, e.seen)
		if len(fresh) > 3 {
			fresh = fresh[:3] // max 3 articles per ticker per poll to stay under Groq RPM
		}
		for _, item := range fresh {
			e.seen[item.ID] = true
			text := item.Headline + ". " + item.Summary
			time.Sleep(3 * time.Second) // 30 RPM free tier, stay safely under at ~20 req/min
			dir, conf, reason, err := e.groq.Classify(text, ticker)
			if err != nil {
				log.Printf("news: groq classify %s: %v", ticker, err)
				continue
			}
			if dir == "HOLD" {
				continue
			}
			sig := signal.Signal{
				ID:            uuid.New().String(),
				Source:        signal.SourceNews,
				Ticker:        ticker,
				Direction:     signal.Direction(dir),
				RawConfidence: conf,
				Reasoning:     reason,
				RawText:       text,
				CreatedAt:     time.Now(),
			}
			if err := q.Publish(sig); err != nil {
				log.Printf("news: publish: %v", err)
			}
		}
	}
}

func fetchNews(baseURL, ticker, apiKey string) ([]newsItem, error) {
	from := time.Now().Add(-24 * time.Hour).Format("2006-01-02")
	to := time.Now().Format("2006-01-02")
	url := fmt.Sprintf("%s?symbol=%s&from=%s&to=%s&token=%s", baseURL, ticker, from, to, apiKey)

	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var items []newsItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}
	return items, nil
}

func dedup(items []newsItem, seen map[int64]bool) []newsItem {
	var fresh []newsItem
	for _, item := range items {
		if !seen[item.ID] {
			fresh = append(fresh, item)
		}
	}
	return fresh
}
