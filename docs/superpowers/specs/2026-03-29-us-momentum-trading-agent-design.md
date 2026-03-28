# US Momentum Trading Agent — Design Spec
> Date: 2026-03-29

## Overview

A Go-based automated trading agent that scans the S&P 500 + NASDAQ 100 universe for momentum opportunities, generates buy/sell signals via multiple engines, and executes fractional share trades automatically on Alpaca (paper trading initially, live via IBKR later). Alerts are delivered via Telegram. The system is a direct evolution of the Probo agent architecture with US stock engines replacing prediction market engines.

---

## Goals

- Automatically identify and trade high-momentum US stocks across S&P 500 + NASDAQ 100
- Combine signals from 5 independent engines into a single meta-probability estimate
- Execute fractional share trades on Alpaca paper trading with no manual intervention
- Notify the user via Telegram on every signal, trade, and risk event
- Get smarter over time via weekly meta-model weight updates based on resolved trade accuracy

---

## Architecture

```
Momentum Screener (every 15min)
    ├── Scans S&P 500 + NASDAQ 100 (~600 stocks via Alpaca snapshot API)
    ├── Ranks by: price velocity + volume spike + news volume
    └── Outputs active watchlist (top momentum stocks)
          │
          ▼
Signal Engines (run on active watchlist)
    ├── News Engine          (Finnhub news + analyst upgrades/downgrades)
    ├── Technical Engine     (price velocity, volume ratio, pre-market movers)
    ├── Earnings Engine      (pre/post earnings calendar signals)
    ├── Macro Engine         (Fed, semiconductor export controls, AI capex RSS)
    └── Social Engine        (Reddit WSB + StockTwits sentiment)
          │
          ▼
     Channel Queue
          │
          ▼
      Pipeline
    ├── Calibration          (adjust confidence by historical engine accuracy)
    ├── Edge calculation     (CalibratedProb - NeutralBaseline, threshold > 0.15)
    ├── Kelly sizing         (quarter-Kelly position size in $)
    └── Risk gate            (position limits, VIX filter, daily drawdown halt)
          │
          ▼
    Meta-Model
    └── Weighted average of engine signals → MetaProb
          │
       ┌──┴──┐
       ▼     ▼
   Alpaca  Telegram
   Execute  Alert
          │
          ▼
       SQLite
    (trade log, P&L, engine accuracy, meta-model weights)
```

---

## Components

### Momentum Screener (`internal/engines/technical/screener.go`)

Runs every 15 minutes. Uses Alpaca's snapshot API to fetch price + volume data for all ~600 S&P 500 + NASDAQ 100 stocks in a single call. Ranks stocks by a composite momentum score:

- **Price velocity**: % price change over 5min, 15min, 60min windows
- **Volume ratio**: current volume vs 20-day average volume
- **News volume**: number of news items in the last hour (from Finnhub)

Outputs the top 50 stocks by composite momentum score as the active watchlist fed into all signal engines.

### Signal Engines (`internal/engines/`)

All engines implement the `Engine` interface and publish `Signal` structs to the channel queue.

**News Engine** (`news/poller.go`)
- Polls Finnhub news API every 5 minutes for each stock on the active watchlist
- Includes analyst upgrades/downgrades from Finnhub
- Sends headline + summary to Groq LLM for direction (BUY/SELL/HOLD) + reasoning
- Deduplicates stories to avoid repeat signals on the same article

**Technical Engine** (`technical/screener.go`)
- Pure math, no LLM
- Generates signals from price velocity and volume ratio thresholds
- Also flags pre-market movers (stocks gapping >2% before open)

**Earnings Engine** (`earnings/calendar.go`)
- Fetches earnings calendar daily from Finnhub
- Generates BUY signal 3 days before earnings (IV typically rises, pre-earnings drift)
- Generates signal 1 day after earnings based on actual vs estimated EPS gap
- Confidence derived from analyst estimate vs whisper number divergence

**Macro Engine** (`macro/poller.go`)
- Watches a curated set of RSS/news feeds: Fed statements, semiconductor export news, AI capex announcements (MSFT, GOOGL, META earnings calls)
- When triggered, applies the signal across all affected stocks in the watchlist (e.g. export controls → SELL signal on all semis)
- Uses Groq LLM to classify macro event impact

**Social Engine** (`social/poller.go`)
- Polls Reddit WSB (via Reddit API) and StockTwits for ticker mentions
- Measures mention velocity (mentions per hour vs 24h average)
- Uses Groq LLM to classify sentiment from top posts

### Signal (`internal/signal/signal.go`)

Core data unit flowing through the entire pipeline. Unchanged from the original design:

```go
type Signal struct {
    ID              string
    Source          Source
    Ticker          string
    Direction       Direction    // BUY / SELL / HOLD
    RawConfidence   float64      // 0.0–1.0, engine estimate
    CalibratedProb  float64      // after historical accuracy adjustment
    Edge            float64      // CalibratedProb - 0.5 (neutral baseline)
    KellySize       float64      // recommended $ position size
    MetaProb        float64      // final combined probability
    Reasoning       string
    RawText         string
    CreatedAt       time.Time
    Resolved        bool
    PnL             *float64
}
```

### Pipeline (`internal/pipeline/`)

**edge.go** — Calibration + edge calculation:
- Loads per-engine historical accuracy from SQLite
- Calibrates raw confidence: `CalibratedProb = RawConfidence * EngineAccuracy`
- Calculates edge: `Edge = CalibratedProb - 0.5`
- Filters signals with `Edge < 0.15`

**risk.go** — Kelly sizing + risk gate:
- Kelly position size: `Size = (Edge / Odds) * 0.25 * PortfolioValue`
- Hard limits:
  - Max 5 open positions simultaneously
  - Max 20% of portfolio in any single stock
  - Halt all trading if VIX > 30 (fetched from CBOE free API)
  - Pause 24h if daily portfolio drawdown exceeds 5%

### Meta-Model (`internal/metamodel/`)

**model.go** — Combines signals from all engines firing on the same ticker:

```
MetaProb = Σ (engine_weight[i] × calibrated_prob[i])
```

If engines conflict (e.g. News=BUY, Technical=SELL), MetaProb lands near 0.5 and edge falls below threshold — the signal is filtered out automatically. The bot only acts on strong multi-engine consensus.

**trainer.go** — Runs every Sunday:
- Reviews past week's resolved trades
- Calculates per-engine accuracy (correct direction calls / total calls)
- Updates engine weights in SQLite
- Engines that were wrong lose weight; engines that were right gain weight

### Alpaca Client (`internal/alpaca/client.go`)

Wraps the Alpaca Go SDK. Supports both paper trading and live trading via a single config flag.

Order lifecycle:
1. Signal passes pipeline → check if position already open (skip if yes)
2. Place fractional market buy order
3. Store in SQLite: ticker, entry price, size, triggering engine, signal ID
4. Monitor for exit signal or stop-loss (-8% from entry)
5. Close position → record P&L in SQLite

### Telegram Alerts (`internal/alert/telegram.go`)

Sends a message for every meaningful event:
- Signal fired: ticker, direction, edge, engine reasoning
- Order placed: ticker, $ amount, price
- Position closed: ticker, P&L in $ and %
- Risk halt: reason (VIX spike, drawdown limit hit)

### Store (`internal/store/`)

SQLite via `go-sqlite3`. Tables:
- `signals` — all signals, resolved or not
- `positions` — open and closed positions with P&L
- `engine_accuracy` — per-engine weekly accuracy scores
- `meta_weights` — current meta-model engine weights

---

## Configuration (`config/config.go`)

```go
type Config struct {
    AlpacaAPIKey     string
    AlpacaSecretKey  string
    AlpacaPaper      bool    // true = paper trading, false = live (IBKR via Alpaca broker)
    GroqAPIKey       string
    FinnhubAPIKey    string
    TelegramToken    string
    TelegramChatID   int64
    RedditClientID   string
    RedditSecret     string
    DBPath           string

    // thresholds
    MinEdge          float64  // default 0.15
    MaxDrawdown      float64  // default 0.05 (5% daily)
    MaxPositions     int      // default 5
    MaxPositionPct   float64  // default 0.20 (20% per stock)
    KellyFraction    float64  // default 0.25 (quarter-kelly)
    VIXHaltThreshold float64  // default 30.0
}
```

---

## Directory Structure

```
probo-agent/
├── cmd/
│   └── agent/
│       └── main.go
├── internal/
│   ├── signal/
│   │   └── signal.go
│   ├── queue/
│   │   ├── queue.go
│   │   └── channel.go
│   ├── alpaca/
│   │   └── client.go
│   ├── engines/
│   │   ├── engine.go
│   │   ├── news/
│   │   │   └── poller.go
│   │   ├── technical/
│   │   │   └── screener.go
│   │   ├── earnings/
│   │   │   └── calendar.go
│   │   ├── macro/
│   │   │   └── poller.go
│   │   └── social/
│   │       └── poller.go
│   ├── groq/
│   │   └── client.go
│   ├── metamodel/
│   │   ├── model.go
│   │   └── trainer.go
│   ├── pipeline/
│   │   ├── edge.go
│   │   └── risk.go
│   ├── alert/
│   │   └── telegram.go
│   └── store/
│       ├── db.go
│       └── schema.sql
├── config/
│   └── config.go
├── docs/
│   └── superpowers/
│       └── specs/
│           └── 2026-03-29-us-momentum-trading-agent-design.md
└── go.mod
```

---

## External APIs

| API | Purpose | Cost |
|---|---|---|
| Alpaca Markets | Trade execution + market data snapshots | Free (paper) |
| Finnhub | News, analyst upgrades, earnings calendar | Free tier |
| Groq | LLM for news/macro/social classification | Free tier |
| Reddit API | WSB mentions + sentiment | Free |
| StockTwits API | Social sentiment | Free |
| CBOE (VIX) | VIX level for risk gate | Free |

---

## Paper → Live Migration

The system is built paper-first. To go live:
1. Open Interactive Brokers account (accepts Indian residents)
2. Connect IBKR to Alpaca broker (Alpaca supports this)
3. Set `ALPACA_PAPER=false` in config
4. No code changes required

---

## Risk Considerations

- Quarter-Kelly sizing keeps position sizes conservative
- Max 5 simultaneous positions limits concentration risk
- VIX > 30 halt prevents trading in extreme market conditions
- 5% daily drawdown pause prevents runaway loss days
- Stop-loss at -8% per position caps individual trade losses
- Paper trading phase validates strategy before real capital is at risk
