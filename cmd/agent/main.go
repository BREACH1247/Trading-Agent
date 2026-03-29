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
)

func main() {
	cfg := config.Load()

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
	go processSignals(ctx, q, db, alpaca, model, tg, cfg)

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
) {
	// Buffer signals per ticker for meta-model aggregation
	pending := make(map[string][]intsignal.Signal)
	flush := time.NewTicker(2 * time.Minute)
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

				edge := metaProb - 0.50
				if edge < cfg.MinEdge {
					continue
				}

				// Risk checks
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

				// Determine direction from majority of signals
				dir := majorityDirection(signals)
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
