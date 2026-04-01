package main

import (
	"context"
	"fmt"
	stdlog "log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"time"

	clog "github.com/charmbracelet/log"
	"github.com/muesli/termenv"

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

// charmWriter adapts stdlib log output to the charm logger.
type charmWriter struct{}

func (charmWriter) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\n")
	if msg != "" {
		logger.Info(msg)
	}
	return len(p), nil
}

// logger is the package-level charm logger used throughout main.
// CLICOLOR_FORCE=1 or NO_COLOR absent → charmbracelet emits ANSI colors.
var logger = func() *clog.Logger {
	l := clog.NewWithOptions(os.Stderr, clog.Options{
		ReportTimestamp: true,
		TimeFormat:      "15:04:05",
		Level:           clog.InfoLevel,
	})
	// Force colors on even when stderr is not a TTY (e.g. Docker / systemd).
	if os.Getenv("NO_COLOR") == "" {
		l.SetColorProfile(termenv.TrueColor)
	}
	return l
}()

func init() {
	// Load .env from cwd when present (no-op if missing).
	_ = godotenv.Load()

	// Redirect stdlib log (used by engine packages) → charm.
	stdlog.SetOutput(&charmWriter{})
	stdlog.SetFlags(0)
}

func main() {
	cfg := config.Load()
	if cfg.AnalystEnabled && cfg.GeminiAPIKey == "" {
		logger.Fatal("ANALYST_ENABLED requires GEMINI_API_KEY")
	}

	paper := "live"
	if cfg.AlpacaPaper {
		paper = "paper"
	}
	logger.Info("probo-agent starting",
		"mode", paper,
		"analyst", cfg.AnalystEnabled,
		"min_edge", cfg.MinEdge,
		"vix_halt", cfg.VIXHaltThreshold,
		"flush", "7m",
	)

	// Store
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		logger.Fatal("store open failed", "err", err)
	}
	defer db.Close()

	// Clients
	alpaca := alpacaclient.NewClient(cfg.AlpacaAPIKey, cfg.AlpacaSecretKey, cfg.AlpacaPaper)
	llmClassifier, err := llmwire.NewClassifier(cfg)
	if err != nil {
		logger.Fatal("llm init failed", "err", err)
	}

	// Context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Telegram
	tg, err := alert.NewTelegram(ctx, cfg.TelegramToken, cfg.TelegramChatID)
	if err != nil {
		logger.Fatal("telegram init failed", "err", err)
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
	socialEngine := social.NewEngine(cfg.FinnhubAPIKey, getWatchlist)

	macroSnapshot := func() string { return macroEngine.Cache().Get() }
	var analystAgent *analyst.Agent
	if cfg.AnalystEnabled {
		analystAgent = analyst.New(cfg.GeminiAPIKey, cfg.FinnhubAPIKey, macroSnapshot)
		logger.Info("analyst enabled", "model", "gemini-2.0-flash", "hitl_timeout", fmt.Sprintf("%dm", cfg.HITLApprovalTimeoutMin))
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
		logger.Info("engine starting", "name", e.Name())
		go func() {
			if err := e.Run(ctx, q); err != nil && ctx.Err() == nil {
				logger.Error("engine stopped", "name", e.Name(), "err", err)
			}
		}()
	}

	// Signal processor
	go processSignals(ctx, q, db, alpaca, model, tg, cfg, analystAgent)

	// Wait for interrupt
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	<-sigCh
	logger.Info("shutting down — waiting for goroutines...")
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
			logger.Info("signal",
				"ticker", sig.Ticker,
				"src", sig.Source,
				"dir", sig.Direction,
				"conf", fmt.Sprintf("%.2f", sig.RawConfidence),
				"edge", fmt.Sprintf("%+.3f", sig.Edge),
			)
			pending[sig.Ticker] = append(pending[sig.Ticker], sig)

		case <-flush.C:
			if len(pending) == 0 {
				continue
			}
			logger.Info("flush", "tickers", len(pending))

			analystIdx := 0
			for ticker, signals := range pending {
				delete(pending, ticker)
				if len(signals) == 0 {
					continue
				}

				metaProb, err := model.Combine(signals)
				if err != nil {
					logger.Error("meta-model combine", "ticker", ticker, "err", err)
					continue
				}

				dir := majorityDirection(signals)

				if analystAgent != nil {
					if !analyst.HasSourceConvergence(signals, dir, 2) {
						logger.Debug("convergence skip",
							"ticker", ticker,
							"need", 2,
							"got", analyst.DistinctSourcesForDirection(signals, dir),
							"dir", dir,
						)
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
					delay := time.Duration(analystIdx) * 13 * time.Second // 13s apart → ≤5/min free tier
					analystIdx++
					logger.Info("analyst queued",
						"ticker", ticker,
						"sources", countSources(signals),
						"dir", dir,
						"delay", delay,
					)
					go func() {
						if delay > 0 {
							select {
							case <-ctx.Done():
								return
							case <-time.After(delay):
							}
						}
						runAnalystTrade(ctx, runAnalystTradeArgs{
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
					}()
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
					logger.Warn("risk halt", "reason", "VIX", "vix", fmt.Sprintf("%.1f", vix), "threshold", cfg.VIXHaltThreshold)
					tg.RiskHalt(fmt.Sprintf("VIX=%.1f > %.1f", vix, cfg.VIXHaltThreshold))
					continue
				}

				drawdown, _ := alpaca.DailyPnLPct()
				if drawdown < -cfg.MaxDrawdown {
					logger.Warn("risk halt", "reason", "drawdown", "pct", fmt.Sprintf("%.1f%%", drawdown*100))
					tg.RiskHalt(fmt.Sprintf("daily drawdown %.1f%% exceeded", drawdown*100))
					continue
				}

				openPositions, _ := alpaca.OpenPositionCount()
				if openPositions >= cfg.MaxPositions {
					logger.Warn("risk skip", "reason", "max positions", "open", openPositions)
					continue
				}

				positionPct, _ := alpaca.PositionSizePct(ticker)
				if positionPct >= cfg.MaxPositionPct {
					logger.Warn("risk skip", "reason", "position size", "ticker", ticker, "pct", fmt.Sprintf("%.1f%%", positionPct*100))
					continue
				}

				// Kelly sizing
				portfolioValue, _ := alpaca.PortfolioValue()
				size := pipeline.KellySize(edge, 1.0, cfg.KellyFraction, portfolioValue)
				if size < 1.0 {
					logger.Debug("kelly skip", "ticker", ticker, "size", fmt.Sprintf("%.2f", size))
					continue
				}

				tg.Signal(ticker, string(dir), edge, signals[0].Reasoning)

				// Execute
				if dir == intsignal.BUY {
					order, err := alpaca.PlaceBuyOrder(ticker, size)
					if err != nil {
						logger.Error("buy order failed", "ticker", ticker, "err", err)
						continue
					}
					price, _ := alpaca.GetLatestPrice(ticker)
					logger.Info("trade BUY",
						"ticker", ticker,
						"shares", fmt.Sprintf("%.2f", size),
						"price", fmt.Sprintf("$%.2f", price),
						"order", order.ID,
					)
					tg.Trade(ticker, "BUY", size, price)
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
	logger.Info("analyst calling", "ticker", a.ticker)
	rec, err := a.analyst.Analyze(ctx, a.ticker, a.signals)
	if err != nil {
		logger.Error("analyst failed — fallback", "ticker", a.ticker, "err", err)
		rec = analyst.Recommendation{
			Direction:  a.majorityDir,
			Confidence: a.metaProb,
			Thesis:     "Analyst unavailable — signal-based recommendation.",
		}
	} else {
		logger.Info("analyst rec",
			"ticker", a.ticker,
			"dir", rec.Direction,
			"conf", fmt.Sprintf("%.2f", rec.Confidence),
			"thesis", rec.Thesis,
		)
	}

	if rec.Direction == intsignal.HOLD {
		logger.Info("analyst HOLD — no trade", "ticker", a.ticker)
		return
	}

	proceed, err := analyst.WaitForApproval(ctx, a.ticker, rec, a.tg, a.hitlTimeout)
	if err != nil {
		logger.Warn("hitl error — continuing", "ticker", a.ticker, "err", err)
	}
	if !proceed {
		logger.Warn("hitl rejected", "ticker", a.ticker)
		return
	}
	logger.Info("hitl approved", "ticker", a.ticker)

	vix, _ := a.alpaca.VIX()
	if vix > a.cfg.VIXHaltThreshold {
		logger.Warn("risk halt", "reason", "VIX", "vix", fmt.Sprintf("%.1f", vix), "threshold", a.cfg.VIXHaltThreshold)
		a.tg.RiskHalt(fmt.Sprintf("VIX=%.1f > %.1f", vix, a.cfg.VIXHaltThreshold))
		return
	}
	drawdown, _ := a.alpaca.DailyPnLPct()
	if drawdown < -a.cfg.MaxDrawdown {
		logger.Warn("risk halt", "reason", "drawdown", "pct", fmt.Sprintf("%.1f%%", drawdown*100))
		a.tg.RiskHalt(fmt.Sprintf("daily drawdown %.1f%% exceeded", drawdown*100))
		return
	}
	openPositions, _ := a.alpaca.OpenPositionCount()
	if openPositions >= a.cfg.MaxPositions {
		logger.Warn("risk skip", "reason", "max positions", "open", openPositions)
		return
	}
	positionPct, _ := a.alpaca.PositionSizePct(a.ticker)
	if positionPct >= a.cfg.MaxPositionPct && rec.Direction == intsignal.BUY {
		logger.Warn("risk skip", "reason", "position size", "ticker", a.ticker, "pct", fmt.Sprintf("%.1f%%", positionPct*100))
		return
	}
	if rec.Direction == intsignal.SELL && positionPct == 0 {
		logger.Info("SELL skip — no position held", "ticker", a.ticker)
		return
	}

	edge := rec.Confidence - 0.50 // use analyst confidence for sizing; meta-model has no history on cold start
	portfolioValue, _ := a.alpaca.PortfolioValue()
	size := pipeline.KellySize(edge, 1.0, a.cfg.KellyFraction, portfolioValue)

	switch rec.Direction {
	case intsignal.BUY:
		if size < 1.0 {
			logger.Debug("kelly skip", "ticker", a.ticker, "size", fmt.Sprintf("%.2f", size))
			return
		}
		a.tg.Signal(a.ticker, string(rec.Direction), edge, rec.Thesis)
		order, err := a.alpaca.PlaceBuyOrder(a.ticker, size)
		if err != nil {
			logger.Error("buy order failed", "ticker", a.ticker, "err", err)
			return
		}
		price, _ := a.alpaca.GetLatestPrice(a.ticker)
		logger.Info("trade BUY",
			"ticker", a.ticker,
			"shares", fmt.Sprintf("%.2f", size),
			"price", fmt.Sprintf("$%.2f", price),
			"order", order.ID,
		)
		a.tg.Trade(a.ticker, "BUY", size, price)

	case intsignal.SELL:
		a.tg.Signal(a.ticker, string(rec.Direction), edge, rec.Thesis)
		order, err := a.alpaca.PlaceSellOrder(a.ticker)
		if err != nil {
			logger.Error("sell order failed", "ticker", a.ticker, "err", err)
			return
		}
		price, _ := a.alpaca.GetLatestPrice(a.ticker)
		logger.Info("trade SELL",
			"ticker", a.ticker,
			"price", fmt.Sprintf("$%.2f", price),
			"order", order.ID,
		)
		a.tg.Trade(a.ticker, "SELL", 0, price)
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
