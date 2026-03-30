package macro

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/llm"
	"github.com/BREACH1247/AlpacaAgent/internal/queue"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/google/uuid"
	"github.com/mmcdole/gofeed"
)

var macroFeeds = []string{
	"https://feeds.a.dj.com/rss/RSSMarketsMain.xml",
	"https://www.federalreserve.gov/feeds/press_all.xml",
	// SIA /semiconductors.org feeds redirect non-browser clients to HTML; EE Times is reliable chip-industry RSS.
	"https://www.eetimes.com/feed/",
}

// sectorMap maps keywords to affected tickers
var sectorMap = map[string][]string{
	"semiconductor":   {"NVDA", "AMD", "INTC", "AVGO", "QCOM", "MU", "AMAT", "LRCX", "TSMC"},
	"export control":  {"NVDA", "AMD", "INTC", "AVGO", "QCOM", "MU"},
	"federal reserve": {"SPY", "QQQ", "AAPL", "MSFT", "GOOGL", "AMZN", "META", "NVDA"},
	"interest rate":   {"SPY", "QQQ", "AAPL", "MSFT", "GOOGL", "AMZN", "META", "NVDA"},
	"ai":              {"NVDA", "AMD", "MSFT", "GOOGL", "META", "AMZN", "ORCL", "CRM"},
	"china":           {"NVDA", "AMD", "INTC", "AAPL", "TSMC"},
	"taiwan":          {"TSMC", "NVDA", "AMD", "AVGO"},
	"capex":           {"NVDA", "AMD", "MSFT", "GOOGL", "META", "AMZN"},
}

type Engine struct {
	classifier llm.Classifier
	seen       map[string]bool
	fp         *gofeed.Parser
	cache      *Cache
}

func NewEngine(classifier llm.Classifier) *Engine {
	fp := gofeed.NewParser()
	fp.UserAgent = "Mozilla/5.0 (compatible; AlpacaAgent/1.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/122.0.0.0 Safari/537.36"
	fp.Client = &http.Client{Timeout: 45 * time.Second}
	return &Engine{
		classifier: classifier,
		seen:       make(map[string]bool),
		fp:         fp,
		cache:      NewCache(),
	}
}

func (e *Engine) Cache() *Cache { return e.cache }

func (e *Engine) Name() string { return string(signal.SourceMacro) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	// Stagger startup by 2 minutes so macro and news engines don't burst LLM calls together
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(2 * time.Minute):
	}
	e.poll(ctx, q)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			e.poll(ctx, q)
		}
	}
}

func (e *Engine) poll(ctx context.Context, q queue.Queue) {
	for _, feedURL := range macroFeeds {
		feed, err := e.fp.ParseURL(feedURL)
		if err != nil {
			log.Printf("macro: parse feed %s: %v", feedURL, err)
			continue
		}
		items := feed.Items
		if len(items) > 3 {
			items = items[:3] // cap at 3 items per feed per poll
		}
		for _, item := range items {
			if e.seen[item.GUID] {
				continue
			}
			e.seen[item.GUID] = true
			text := item.Title + ". " + item.Description
			tickers := affectedTickers(text)
			if len(tickers) == 0 {
				continue
			}
			time.Sleep(3 * time.Second) // throttle alongside news engine
			dir, conf, reason, err := e.classifier.Classify(ctx, text, "macro")
			if err != nil || dir == "HOLD" {
				continue
			}
			e.cache.Set(fmt.Sprintf("Macro signal: %s (confidence %.2f) — %s", dir, conf, reason))
			for _, ticker := range tickers {
				sig := signal.Signal{
					ID:            uuid.New().String(),
					Source:        signal.SourceMacro,
					Ticker:        ticker,
					Direction:     signal.Direction(dir),
					RawConfidence: conf,
					Reasoning:     reason,
					RawText:       text,
					CreatedAt:     time.Now(),
				}
				if err := q.Publish(sig); err != nil {
					log.Printf("macro: publish: %v", err)
				}
			}
		}
	}
}

func affectedTickers(text string) []string {
	lower := strings.ToLower(text)
	seen := map[string]bool{}
	var result []string
	for keyword, tickers := range sectorMap {
		if strings.Contains(lower, keyword) {
			for _, t := range tickers {
				if !seen[t] {
					seen[t] = true
					result = append(result, t)
				}
			}
		}
	}
	return result
}
