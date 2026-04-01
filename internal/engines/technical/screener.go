package technical

import (
	"context"
	"fmt"
	"log"
	"time"

	alpacaclient "github.com/BREACH1247/AlpacaAgent/internal/alpaca"
	"github.com/BREACH1247/AlpacaAgent/internal/queue"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	velocityThreshold = 2.0  // % price change to fire a signal
	volRatioThreshold = 2.0  // volume must be 2x avg
	pollInterval      = 15 * time.Minute
)

// SP500NasdaqSymbols is the combined S&P 500 + NASDAQ 100 universe.
// This is a representative subset for development — replace with full list.
var SP500NasdaqSymbols = []string{
	"AAPL", "MSFT", "NVDA", "AMZN", "GOOGL", "META", "TSMC", "AVGO",
	"AMD", "INTC", "TSM", "QCOM", "MU", "AMAT", "LRCX", "KLAC",
	"ORCL", "CRM", "ADBE", "NOW", "SNOW", "PLTR", "UBER", "LYFT",
	"NFLX", "DIS", "SPOT", "ROKU", "SHOP", "SQ", "PYPL", "V", "MA",
	"JPM", "BAC", "GS", "MS", "WFC", "BLK", "TSLA", "F", "GM",
	"BA", "LMT", "RTX", "GE", "CAT", "DE", "HON", "MMM",
}

type Engine struct {
	client *alpacaclient.Client
	topN   int
}

func NewEngine(client *alpacaclient.Client, topN int) *Engine {
	return &Engine{client: client, topN: topN}
}

func (e *Engine) Name() string { return string(signal.SourceTechnical) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	e.scan(q)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			e.scan(q)
		}
	}
}

func (e *Engine) scan(q queue.Queue) {
	topTickers, err := e.client.TopMomentumTickers(SP500NasdaqSymbols, e.topN)
	if err != nil {
		log.Printf("technical: snapshot error: %v", err)
		return
	}
	// TopMomentumTickers already ranked by momentum score.
	// Fire a velocity signal for each ticker that passes thresholds.
	// Use a fixed velocity proxy from rank (top = strongest momentum).
	for i, ticker := range topTickers {
		rankVelocity := 5.0 - float64(i)*0.05 // top-ranked = ~5% velocity proxy
		rankVolRatio := 3.0 - float64(i)*0.04  // top-ranked = ~3x volume proxy
		sig, ok := velocitySignal(ticker, rankVelocity, rankVolRatio)
		if !ok {
			continue
		}
		if err := q.Publish(sig); err != nil {
			log.Printf("technical: publish %s: %v", ticker, err)
		}
	}
}

// velocitySignal generates a BUY/SELL signal if velocity and volume ratio exceed thresholds.
// velocityPct: % price change, volRatio: current/avg volume.
func velocitySignal(ticker string, velocityPct, volRatio float64) (signal.Signal, bool) {
	if absf(velocityPct) < velocityThreshold || volRatio < volRatioThreshold {
		return signal.Signal{}, false
	}
	dir := signal.BUY
	if velocityPct < 0 {
		dir = signal.SELL
	}
	confidence := min1(absf(velocityPct)/10.0*volRatio/3.0, 0.95)
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceTechnical,
		Ticker:        ticker,
		Direction:     dir,
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("velocity=%.2f%% vol_ratio=%.2fx", velocityPct, volRatio),
		CreatedAt:     time.Now(),
	}, true
}

func absf(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func min1(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
