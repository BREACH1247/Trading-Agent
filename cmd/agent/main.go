package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/BREACH1247/AlpacaAgent/config"
	"github.com/BREACH1247/AlpacaAgent/internal/alert"
	alpacaclient "github.com/BREACH1247/AlpacaAgent/internal/alpaca"
	"github.com/BREACH1247/AlpacaAgent/internal/analyst"
	"github.com/BREACH1247/AlpacaAgent/internal/engines/earnings"
	"github.com/BREACH1247/AlpacaAgent/internal/engines/macro"
	"github.com/BREACH1247/AlpacaAgent/internal/engines/news"
	"github.com/BREACH1247/AlpacaAgent/internal/engines/social"
	"github.com/BREACH1247/AlpacaAgent/internal/engines/technical"
	"github.com/BREACH1247/AlpacaAgent/internal/llmwire"
	"github.com/BREACH1247/AlpacaAgent/internal/metamodel"
	"github.com/BREACH1247/AlpacaAgent/internal/pipeline"
	"github.com/BREACH1247/AlpacaAgent/internal/queue"
	intsignal "github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/BREACH1247/AlpacaAgent/internal/store"
	"github.com/joho/godotenv"
)

func init() {
	// Load .env from cwd when present (no-op if missing).
	_ = godotenv.Load()
}

func main() {
	cfg := config.Load()
	if cfg.AnalystEnabled && cfg.GeminiAPIKey == "" {
		log.Fatal("ANALYST_ENABLED requires GEMINI_API_KEY")
	}

	// Store
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer db.Close()

	// Clients
	alpaca := alpacaclient.NewClient(cfg.AlpacaAPIKey, cfg.AlpacaSecretKey, cfg.AlpacaPaper)
	llmClassifier, err := llmwire.NewClassifier(cfg)
	if err != nil {
		log.Fatalf("llm: %v", err)
	}

	// Context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Telegram
	tg, err := alert.NewTelegram(ctx, cfg.TelegramToken, cfg.TelegramChatID)
	if err != nil {
		log.Fatalf("telegram: %v", err)
	}

	// Queue
	q := queue.NewChannelQueue(500)
	defer q.Close()

	// Shared active watchlist (updated by technical engine)
	var watchlistMu sync.RWMutex
	watchlist := technical.SP500NasdaqSymbols[:10] // seed with first 10 (limits LLM classify volume)
	getWatchlist := func() []string {
		watchlistMu.RLock()
		defer watchlistMu.RUnlock()
		return watchlist
	}

	// Engines
	techEngine := technical.NewEngine(alpaca, cfg.ScreenerTopN)
	newsEngine := news.NewEngine(cfg.FinnhubAPIKey, llmClassifier, getWatchlist)
	earningsEngine := earnings.NewEngine(cfg.FinnhubAPIKey)
	macroEngine := macro.NewEngine(llmClassifier)
	socialEngine := social.NewEngine(llmClassifier, getWatchlist)

	macroSnapshot := func() string { return macroEngine.Cache().Get() }
	var analystAgent *analyst.Agent
	if cfg.AnalystEnabled {
		analystAgent = analyst.New(cfg.GeminiAPIKey, cfg.FinnhubAPIKey, macroSnapshot)
	}

	// Meta-model
	model := metamodel.NewModel(db)
	trainer := metamodel.NewTrainer(db)
	go trainer.Run()

	// Start engines
	for _, eng := range []interface {
		Run(context.Context, queue.Queue) error
		Name() string
	}{techEngine, newsEngine, earningsEngine, macroEngine, socialEngine} {
		e := eng
		go func() {
			if err := e.Run(ctx, q); err != nil && ctx.Err() == nil {
				log.Printf("engine %s stopped: %v", e.Name(), err)
			}
		}()
	}

	// Signal processor
	go processSignals(ctx, q, db, alpaca, model, tg, cfg, analystAgent)

	// Wait for interrupt
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	<-sigCh
	log.Println("shutting down...")
	cancel()
}

func processSignals(
	ctx context.Context,
	q *queue.ChannelQueue,
	db *store.DB,
	alpaca *alpacaclient.Client,
	model *metamodel.Model,
	tg *alert.Telegram,
	cfg *config.Config,
	analystAgent *analyst.Agent,
) {
	// Buffer signals per ticker for meta-model aggregation
	pending := make(map[string][]intsignal.Signal)
	flush := time.NewTicker(7 * time.Minute)
	defer flush.Stop()
	sigCh := q.Subscribe() // capture channel once — do not call Subscribe() in the loop

	for {
		select {
		case <-ctx.Done():
			return

		case sig := <-sigCh:
			// Calibrate
			acc, _ := db.GetEngineAccuracy(string(sig.Source))
			if acc == 0 {
				acc = 0.5
			}
			sig.CalibratedProb = sig.RawConfidence * acc
			sig.Edge = sig.CalibratedProb - 0.50

			if !pipeline.PassesEdgeFilter(sig, cfg.MinEdge) {
				continue
			}
			pending[sig.Ticker] = append(pending[sig.Ticker], sig)

		case <-flush.C:
			for ticker, signals := range pending {
				delete(pending, ticker)
				if len(signals) == 0 {
					continue
				}

				metaProb, err := model.Combine(signals)
				if err != nil {
					log.Printf("meta-model combine: %v", err)
					continue
				}

				dir := majorityDirection(signals)

				if analystAgent != nil {
					if !analyst.HasSourceConvergence(signals, dir, 2) {
						log.Printf("analyst: skip %s — need ≥2 distinct sources agreeing on %s", ticker, dir)
						continue
					}
					hitlMin := cfg.HITLApprovalTimeoutMin
					if hitlMin <= 0 {
						hitlMin = 15
					}
					sigCopy := append([]intsignal.Signal(nil), signals...)
					mp := metaProb
					d := dir
					to := time.Duration(hitlMin) * time.Minute
					go runAnalystTrade(ctx, runAnalystTradeArgs{
						ticker:      ticker,
						signals:     sigCopy,
						metaProb:    mp,
						majorityDir: d,
						analyst:     analystAgent,
						alpaca:      alpaca,
						db:          db,
						tg:          tg,
						cfg:         cfg,
						hitlTimeout: to,
					})
					continue
				}

				// Legacy path (analyst disabled): apply edge filter and execute directly.
				edge := metaProb - 0.50
				if edge < cfg.MinEdge {
					continue
				}

				// Risk checks (legacy path when analyst/HITL disabled)
				vix, _ := alpaca.VIX()
				if vix > cfg.VIXHaltThreshold {
					tg.RiskHalt(fmt.Sprintf("VIX=%.1f > %.1f", vix, cfg.VIXHaltThreshold))
					continue
				}

				drawdown, _ := alpaca.DailyPnLPct()
				if drawdown < -cfg.MaxDrawdown {
					tg.RiskHalt(fmt.Sprintf("daily drawdown %.1f%% exceeded", drawdown*100))
					continue
				}

				openPositions, _ := alpaca.OpenPositionCount()
				if openPositions >= cfg.MaxPositions {
					continue
				}

				positionPct, _ := alpaca.PositionSizePct(ticker)
				if positionPct >= cfg.MaxPositionPct {
					continue
				}

				// Kelly sizing
				portfolioValue, _ := alpaca.PortfolioValue()
				size := pipeline.KellySize(edge, 1.0, cfg.KellyFraction, portfolioValue)
				if size < 1.0 {
					continue
				}

				tg.Signal(ticker, string(dir), edge, signals[0].Reasoning)

				// Execute
				if dir == intsignal.BUY {
					order, err := alpaca.PlaceBuyOrder(ticker, size)
					if err != nil {
						log.Printf("buy order %s: %v", ticker, err)
						continue
					}
					price, _ := alpaca.GetLatestPrice(ticker)
					tg.Trade(ticker, "BUY", size, price)
					log.Printf("bought %s order=%s", ticker, order.ID)
				}

				// Store signal
				for _, sig := range signals {
					sig.MetaProb = metaProb
					sig.KellySize = size
					_ = db.InsertSignal(sig)
				}
			}
		}
	}
}

type runAnalystTradeArgs struct {
	ticker      string
	signals     []intsignal.Signal
	metaProb    float64
	majorityDir intsignal.Direction
	analyst     *analyst.Agent
	alpaca      *alpacaclient.Client
	db          *store.DB
	tg          *alert.Telegram
	cfg         *config.Config
	hitlTimeout time.Duration
}

// runAnalystTrade runs Gemini analyst tools, HITL approval, risk checks, and execution.
func runAnalystTrade(ctx context.Context, a runAnalystTradeArgs) {
	rec, err := a.analyst.Analyze(ctx, a.ticker, a.signals)
	if err != nil {
		log.Printf("analyst %s: %v — fallback to majority", a.ticker, err)
		rec = analyst.Recommendation{
			Direction:  a.majorityDir,
			Confidence: a.metaProb,
			Thesis:     "Analyst unavailable — signal-based recommendation.",
		}
	}
	if rec.Direction == intsignal.HOLD {
		log.Printf("analyst %s: HOLD — no trade", a.ticker)
		return
	}

	proceed, err := analyst.WaitForApproval(ctx, a.ticker, rec, a.tg, a.hitlTimeout)
	if err != nil {
		log.Printf("hitl %s: %v (continuing to risk checks)", a.ticker, err)
	}
	if !proceed {
		log.Printf("hitl %s: user rejected", a.ticker)
		return
	}

	vix, _ := a.alpaca.VIX()
	if vix > a.cfg.VIXHaltThreshold {
		a.tg.RiskHalt(fmt.Sprintf("VIX=%.1f > %.1f", vix, a.cfg.VIXHaltThreshold))
		return
	}
	drawdown, _ := a.alpaca.DailyPnLPct()
	if drawdown < -a.cfg.MaxDrawdown {
		a.tg.RiskHalt(fmt.Sprintf("daily drawdown %.1f%% exceeded", drawdown*100))
		return
	}
	openPositions, _ := a.alpaca.OpenPositionCount()
	if openPositions >= a.cfg.MaxPositions {
		return
	}
	positionPct, _ := a.alpaca.PositionSizePct(a.ticker)
	if positionPct >= a.cfg.MaxPositionPct && rec.Direction == intsignal.BUY {
		return
	}

	edge := rec.Confidence - 0.50 // use analyst confidence for sizing; meta-model has no history on cold start
	portfolioValue, _ := a.alpaca.PortfolioValue()
	size := pipeline.KellySize(edge, 1.0, a.cfg.KellyFraction, portfolioValue)

	switch rec.Direction {
	case intsignal.BUY:
		if size < 1.0 {
			return
		}
		a.tg.Signal(a.ticker, string(rec.Direction), edge, rec.Thesis)
		order, err := a.alpaca.PlaceBuyOrder(a.ticker, size)
		if err != nil {
			log.Printf("buy order %s: %v", a.ticker, err)
			return
		}
		price, _ := a.alpaca.GetLatestPrice(a.ticker)
		a.tg.Trade(a.ticker, "BUY", size, price)
		log.Printf("bought %s order=%s", a.ticker, order.ID)
	case intsignal.SELL:
		a.tg.Signal(a.ticker, string(rec.Direction), edge, rec.Thesis)
		order, err := a.alpaca.PlaceSellOrder(a.ticker)
		if err != nil {
			log.Printf("sell order %s: %v", a.ticker, err)
			return
		}
		price, _ := a.alpaca.GetLatestPrice(a.ticker)
		a.tg.Trade(a.ticker, "SELL", 0, price)
		log.Printf("sold %s order=%s", a.ticker, order.ID)
		size = 0
	default:
		return
	}

	for _, sig := range a.signals {
		sig.MetaProb = a.metaProb
		sig.KellySize = size
		_ = a.db.InsertSignal(sig)
	}
}

// countSources returns the number of distinct engine sources in a signal slice.
func countSources(signals []intsignal.Signal) int {
	seen := make(map[intsignal.Source]bool)
	for _, s := range signals {
		seen[s.Source] = true
	}
	return len(seen)
}

func majorityDirection(signals []intsignal.Signal) intsignal.Direction {
	votes := map[intsignal.Direction]float64{}
	for _, sig := range signals {
		votes[sig.Direction] += sig.CalibratedProb
	}
	best := intsignal.HOLD
	bestScore := 0.0
	for dir, score := range votes {
		if score > bestScore {
			bestScore = score
			best = dir
		}
	}
	return best
}
