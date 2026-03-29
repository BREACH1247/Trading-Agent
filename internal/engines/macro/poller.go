package macro

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
	"github.com/mmcdole/gofeed"
)

var macroFeeds = []string{
	"https://feeds.a.dj.com/rss/RSSMarketsMain.xml",
	"https://www.federalreserve.gov/feeds/press_all.xml",
	"https://www.semiconductors.org/rss/",
}

// sectorMap maps keywords to affected tickers
var sectorMap = map[string][]string{
	"semiconductor": {"NVDA", "AMD", "INTC", "AVGO", "QCOM", "MU", "AMAT", "LRCX", "TSMC"},
	"export control": {"NVDA", "AMD", "INTC", "AVGO", "QCOM", "MU"},
	"federal reserve": {"SPY", "QQQ", "AAPL", "MSFT", "GOOGL", "AMZN", "META", "NVDA"},
	"interest rate": {"SPY", "QQQ", "AAPL", "MSFT", "GOOGL", "AMZN", "META", "NVDA"},
	"ai": {"NVDA", "AMD", "MSFT", "GOOGL", "META", "AMZN", "ORCL", "CRM"},
	"china": {"NVDA", "AMD", "INTC", "AAPL", "TSMC"},
	"taiwan": {"TSMC", "NVDA", "AMD", "AVGO"},
	"capex": {"NVDA", "AMD", "MSFT", "GOOGL", "META", "AMZN"},
}

type Engine struct {
	groq *groq.Client
	seen map[string]bool
	fp   *gofeed.Parser
}

func NewEngine(groqClient *groq.Client) *Engine {
	return &Engine{
		groq: groqClient,
		seen: make(map[string]bool),
		fp:   gofeed.NewParser(),
	}
}

func (e *Engine) Name() string { return string(signal.SourceMacro) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(30 * time.Minute)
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
			time.Sleep(3 * time.Second) // share Groq 30 RPM budget with news engine
			dir, conf, reason, err := e.groq.Classify(text, "macro")
			if err != nil || dir == "HOLD" {
				continue
			}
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
