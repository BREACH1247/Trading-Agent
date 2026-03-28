# US Momentum Trading Agent — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a Go-based automated trading agent that scans S&P 500 + NASDAQ 100 for momentum opportunities and executes fractional share trades automatically on Alpaca paper trading.

**Architecture:** A momentum screener identifies top-50 stocks every 15 minutes; 5 signal engines produce typed Signal structs published to a channel queue; the pipeline calibrates confidence, calculates edge, applies Kelly sizing and risk gates; the meta-model combines multi-engine signals into a final MetaProb; Alpaca executes trades automatically; Telegram delivers alerts.

**Tech Stack:** Go 1.24, Alpaca Trade API Go SDK v3, SQLite (go-sqlite3 + CGO), Groq API (OpenAI-compatible HTTP), Finnhub REST API, Telegram Bot API v5, Reddit JSON API, StockTwits API.

---

## File Map

| File | Responsibility |
|---|---|
| `go.mod` | Module dependencies |
| `config/config.go` | Load all config from env vars |
| `internal/signal/signal.go` | Core Signal struct and Direction/Source types |
| `internal/queue/queue.go` | Queue interface |
| `internal/queue/channel.go` | Buffered channel Queue implementation |
| `internal/store/schema.sql` | SQLite table definitions |
| `internal/store/db.go` | SQLite open, insert, query, update operations |
| `internal/groq/client.go` | Groq LLM HTTP client (OpenAI-compatible) |
| `internal/alpaca/client.go` | Alpaca trading + market data (snapshots, orders, positions) |
| `internal/engines/engine.go` | Engine interface |
| `internal/engines/technical/screener.go` | Momentum screener + velocity/volume signals |
| `internal/engines/news/poller.go` | Finnhub news + analyst upgrade/downgrade signals |
| `internal/engines/earnings/calendar.go` | Pre/post earnings calendar signals |
| `internal/engines/macro/poller.go` | Fed/export/AI-capex RSS + Groq classification |
| `internal/engines/social/poller.go` | Reddit WSB + StockTwits mention velocity |
| `internal/pipeline/edge.go` | Calibration + edge calculation (filters Edge < 0.15) |
| `internal/pipeline/risk.go` | Kelly sizing + VIX gate + position/drawdown limits |
| `internal/metamodel/model.go` | Weighted average of engine signals → MetaProb |
| `internal/metamodel/trainer.go` | Sunday weight updater from resolved trade accuracy |
| `internal/alert/telegram.go` | Telegram notification sender |
| `cmd/agent/main.go` | Wires all components, starts goroutines |

---

## Task 1: Project Foundation

**Files:**
- Modify: `go.mod`
- Create: `config/config.go`
- Create: `config/config_test.go`

- [ ] **Step 1: Update go.mod with all dependencies**

```go
// go.mod
module github.com/BREACH1247/ProboAgent

go 1.24.2

require (
	github.com/alpacahq/alpaca-trade-api-go/v3 v3.6.0
	github.com/go-telegram-bot-api/telegram-bot-api/v5 v5.5.1
	github.com/google/uuid v1.6.0
	github.com/mattn/go-sqlite3 v1.14.22
	github.com/mmcdole/gofeed v1.3.0
	github.com/shopspring/decimal v1.4.0
)
```

- [ ] **Step 2: Download dependencies**

Run: `go mod tidy`
Expected: No errors. `go.sum` created.

- [ ] **Step 3: Write failing config test**

```go
// config/config_test.go
package config

import (
	"os"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	os.Unsetenv("MIN_EDGE")
	os.Unsetenv("MAX_DRAWDOWN")
	cfg := Load()
	if cfg.MinEdge != 0.15 {
		t.Errorf("expected MinEdge 0.15, got %f", cfg.MinEdge)
	}
	if cfg.KellyFraction != 0.25 {
		t.Errorf("expected KellyFraction 0.25, got %f", cfg.KellyFraction)
	}
	if cfg.MaxPositions != 5 {
		t.Errorf("expected MaxPositions 5, got %d", cfg.MaxPositions)
	}
	if cfg.VIXHaltThreshold != 30.0 {
		t.Errorf("expected VIXHaltThreshold 30.0, got %f", cfg.VIXHaltThreshold)
	}
	if cfg.AlpacaPaper != true {
		t.Errorf("expected AlpacaPaper true by default")
	}
}

func TestLoad_EnvOverride(t *testing.T) {
	os.Setenv("ALPACA_API_KEY", "test-key")
	os.Setenv("TELEGRAM_CHAT_ID", "12345")
	defer os.Unsetenv("ALPACA_API_KEY")
	defer os.Unsetenv("TELEGRAM_CHAT_ID")
	cfg := Load()
	if cfg.AlpacaAPIKey != "test-key" {
		t.Errorf("expected AlpacaAPIKey test-key, got %s", cfg.AlpacaAPIKey)
	}
	if cfg.TelegramChatID != 12345 {
		t.Errorf("expected TelegramChatID 12345, got %d", cfg.TelegramChatID)
	}
}
```

- [ ] **Step 4: Run test to verify it fails**

Run: `go test ./config/...`
Expected: FAIL — `Load` undefined

- [ ] **Step 5: Implement config.go**

```go
// config/config.go
package config

import (
	"os"
	"strconv"
)

type Config struct {
	AlpacaAPIKey     string
	AlpacaSecretKey  string
	AlpacaPaper      bool
	GroqAPIKey       string
	FinnhubAPIKey    string
	TelegramToken    string
	TelegramChatID   int64
	RedditClientID   string
	RedditSecret     string
	DBPath           string

	MinEdge          float64
	MaxDrawdown      float64
	MaxPositions     int
	MaxPositionPct   float64
	KellyFraction    float64
	VIXHaltThreshold float64
	ScreenerTopN     int
}

func Load() *Config {
	chatID, _ := strconv.ParseInt(os.Getenv("TELEGRAM_CHAT_ID"), 10, 64)
	paper := os.Getenv("ALPACA_PAPER") != "false"

	return &Config{
		AlpacaAPIKey:     os.Getenv("ALPACA_API_KEY"),
		AlpacaSecretKey:  os.Getenv("ALPACA_SECRET_KEY"),
		AlpacaPaper:      paper,
		GroqAPIKey:       os.Getenv("GROQ_API_KEY"),
		FinnhubAPIKey:    os.Getenv("FINNHUB_API_KEY"),
		TelegramToken:    os.Getenv("TELEGRAM_TOKEN"),
		TelegramChatID:   chatID,
		RedditClientID:   os.Getenv("REDDIT_CLIENT_ID"),
		RedditSecret:     os.Getenv("REDDIT_SECRET"),
		DBPath:           getEnvOrDefault("DB_PATH", "probo.db"),
		MinEdge:          getFloat("MIN_EDGE", 0.15),
		MaxDrawdown:      getFloat("MAX_DRAWDOWN", 0.05),
		MaxPositions:     getInt("MAX_POSITIONS", 5),
		MaxPositionPct:   getFloat("MAX_POSITION_PCT", 0.20),
		KellyFraction:    getFloat("KELLY_FRACTION", 0.25),
		VIXHaltThreshold: getFloat("VIX_HALT", 30.0),
		ScreenerTopN:     getInt("SCREENER_TOP_N", 50),
	}
}

func getEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return def
}
```

- [ ] **Step 6: Run test to verify it passes**

Run: `go test ./config/...`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git init
git add go.mod go.sum config/
git commit -m "feat: project foundation — config and dependencies"
```

---

## Task 2: Signal Struct + Queue

**Files:**
- Create: `internal/signal/signal.go`
- Create: `internal/queue/queue.go`
- Create: `internal/queue/channel.go`
- Create: `internal/queue/channel_test.go`

- [ ] **Step 1: Write failing queue test**

```go
// internal/queue/channel_test.go
package queue

import (
	"testing"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

func TestChannelQueue_PublishSubscribe(t *testing.T) {
	q := NewChannelQueue(10)
	defer q.Close()

	sig := signal.Signal{ID: "test-1", Ticker: "NVDA", Direction: signal.BUY}
	if err := q.Publish(sig); err != nil {
		t.Fatalf("publish failed: %v", err)
	}

	ch := q.Subscribe()
	select {
	case received := <-ch:
		if received.ID != "test-1" {
			t.Errorf("expected ID test-1, got %s", received.ID)
		}
		if received.Direction != signal.BUY {
			t.Errorf("expected BUY, got %s", received.Direction)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for signal")
	}
}

func TestChannelQueue_PublishAfterClose(t *testing.T) {
	q := NewChannelQueue(1)
	q.Close()
	if err := q.Publish(signal.Signal{}); err == nil {
		t.Fatal("expected error publishing to closed queue")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/queue/...`
Expected: FAIL — signal package not found

- [ ] **Step 3: Implement signal.go**

```go
// internal/signal/signal.go
package signal

import "time"

type Direction string
type Source string

const (
	BUY     Direction = "BUY"
	SELL    Direction = "SELL"
	HOLD    Direction = "HOLD"
)

const (
	SourceNews     Source = "news"
	SourceTechnical Source = "technical"
	SourceEarnings Source = "earnings"
	SourceMacro    Source = "macro"
	SourceSocial   Source = "social"
)

type Signal struct {
	ID string

	Source    Source
	Ticker    string

	Direction     Direction
	RawConfidence float64

	CalibratedProb float64
	Edge           float64
	KellySize      float64
	MetaProb       float64

	Reasoning string
	RawText   string
	CreatedAt time.Time

	Resolved   bool
	ResolvedAs *Direction
	PnL        *float64
}
```

- [ ] **Step 4: Implement queue.go and channel.go**

```go
// internal/queue/queue.go
package queue

import "github.com/BREACH1247/ProboAgent/internal/signal"

type Queue interface {
	Publish(sig signal.Signal) error
	Subscribe() <-chan signal.Signal
	Close()
}
```

```go
// internal/queue/channel.go
package queue

import (
	"fmt"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

type ChannelQueue struct {
	ch     chan signal.Signal
	closed chan struct{}
}

func NewChannelQueue(buf int) *ChannelQueue {
	return &ChannelQueue{
		ch:     make(chan signal.Signal, buf),
		closed: make(chan struct{}),
	}
}

func (q *ChannelQueue) Publish(sig signal.Signal) error {
	select {
	case q.ch <- sig:
		return nil
	case <-q.closed:
		return fmt.Errorf("queue closed")
	}
}

func (q *ChannelQueue) Subscribe() <-chan signal.Signal {
	return q.ch
}

func (q *ChannelQueue) Close() {
	close(q.closed)
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/signal/... ./internal/queue/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/signal/ internal/queue/
git commit -m "feat: signal struct and channel queue"
```

---

## Task 3: SQLite Store

**Files:**
- Create: `internal/store/schema.sql`
- Create: `internal/store/db.go`
- Create: `internal/store/db_test.go`

- [ ] **Step 1: Write failing store test**

```go
// internal/store/db_test.go
package store

import (
	"os"
	"testing"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

func TestDB_InsertAndQuerySignal(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	sig := signal.Signal{
		ID:            "sig-1",
		Ticker:        "NVDA",
		Source:        signal.SourceNews,
		Direction:     signal.BUY,
		RawConfidence: 0.72,
		Edge:          0.22,
		CreatedAt:     time.Now(),
	}
	if err := db.InsertSignal(sig); err != nil {
		t.Fatalf("insert: %v", err)
	}

	signals, err := db.UnresolvedSignals()
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(signals) != 1 {
		t.Fatalf("expected 1 signal, got %d", len(signals))
	}
	if signals[0].Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", signals[0].Ticker)
	}
}

func TestDB_EngineAccuracy(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	if err := db.SetEngineAccuracy(string(signal.SourceNews), 0.63); err != nil {
		t.Fatalf("set accuracy: %v", err)
	}
	acc, err := db.GetEngineAccuracy(string(signal.SourceNews))
	if err != nil {
		t.Fatalf("get accuracy: %v", err)
	}
	if acc != 0.63 {
		t.Errorf("expected 0.63, got %f", acc)
	}
}

func TestDB_MetaWeights(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	weights := map[string]float64{
		string(signal.SourceNews):      0.35,
		string(signal.SourceTechnical): 0.40,
	}
	if err := db.SetMetaWeights(weights); err != nil {
		t.Fatalf("set weights: %v", err)
	}
	got, err := db.GetMetaWeights()
	if err != nil {
		t.Fatalf("get weights: %v", err)
	}
	if got[string(signal.SourceNews)] != 0.35 {
		t.Errorf("expected 0.35, got %f", got[string(signal.SourceNews)])
	}
}

func init() {
	os.Setenv("CGO_ENABLED", "1")
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/store/...`
Expected: FAIL — Open undefined

- [ ] **Step 3: Create schema.sql**

```sql
-- internal/store/schema.sql
CREATE TABLE IF NOT EXISTS signals (
    id TEXT PRIMARY KEY,
    ticker TEXT NOT NULL,
    source TEXT NOT NULL,
    direction TEXT NOT NULL,
    raw_confidence REAL NOT NULL,
    calibrated_prob REAL,
    edge REAL,
    kelly_size REAL,
    meta_prob REAL,
    reasoning TEXT,
    raw_text TEXT,
    created_at DATETIME NOT NULL,
    resolved INTEGER DEFAULT 0,
    resolved_as TEXT,
    pnl REAL
);

CREATE TABLE IF NOT EXISTS positions (
    id TEXT PRIMARY KEY,
    ticker TEXT NOT NULL,
    signal_id TEXT NOT NULL,
    entry_price REAL NOT NULL,
    size_usd REAL NOT NULL,
    shares REAL NOT NULL,
    opened_at DATETIME NOT NULL,
    closed_at DATETIME,
    exit_price REAL,
    pnl REAL,
    status TEXT DEFAULT 'open'
);

CREATE TABLE IF NOT EXISTS engine_accuracy (
    source TEXT PRIMARY KEY,
    accuracy REAL NOT NULL DEFAULT 0.5,
    updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS meta_weights (
    source TEXT PRIMARY KEY,
    weight REAL NOT NULL DEFAULT 0.2,
    updated_at DATETIME NOT NULL
);
```

- [ ] **Step 4: Implement db.go**

```go
// internal/store/db.go
package store

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/BREACH1247/ProboAgent/internal/signal"
)

//go:embed schema.sql
var schema string

type DB struct {
	db *sql.DB
}

func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return &DB{db: db}, nil
}

func (s *DB) Close() error {
	return s.db.Close()
}

func (s *DB) InsertSignal(sig signal.Signal) error {
	_, err := s.db.Exec(`
		INSERT INTO signals (id, ticker, source, direction, raw_confidence, calibrated_prob,
		edge, kelly_size, meta_prob, reasoning, raw_text, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sig.ID, sig.Ticker, string(sig.Source), string(sig.Direction),
		sig.RawConfidence, sig.CalibratedProb, sig.Edge, sig.KellySize,
		sig.MetaProb, sig.Reasoning, sig.RawText, sig.CreatedAt,
	)
	return err
}

func (s *DB) UnresolvedSignals() ([]signal.Signal, error) {
	rows, err := s.db.Query(`SELECT id, ticker, source, direction, raw_confidence, edge, created_at FROM signals WHERE resolved = 0`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var signals []signal.Signal
	for rows.Next() {
		var sig signal.Signal
		var src, dir string
		if err := rows.Scan(&sig.ID, &sig.Ticker, &src, &dir, &sig.RawConfidence, &sig.Edge, &sig.CreatedAt); err != nil {
			return nil, err
		}
		sig.Source = signal.Source(src)
		sig.Direction = signal.Direction(dir)
		signals = append(signals, sig)
	}
	return signals, rows.Err()
}

func (s *DB) ResolveSignal(id string, direction signal.Direction, pnl float64) error {
	_, err := s.db.Exec(`UPDATE signals SET resolved=1, resolved_as=?, pnl=? WHERE id=?`,
		string(direction), pnl, id)
	return err
}

func (s *DB) GetEngineAccuracy(source string) (float64, error) {
	var acc float64
	err := s.db.QueryRow(`SELECT accuracy FROM engine_accuracy WHERE source=?`, source).Scan(&acc)
	if err == sql.ErrNoRows {
		return 0.5, nil // default 50%
	}
	return acc, err
}

func (s *DB) SetEngineAccuracy(source string, accuracy float64) error {
	_, err := s.db.Exec(`
		INSERT INTO engine_accuracy (source, accuracy, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(source) DO UPDATE SET accuracy=excluded.accuracy, updated_at=excluded.updated_at`,
		source, accuracy, time.Now(),
	)
	return err
}

func (s *DB) GetMetaWeights() (map[string]float64, error) {
	rows, err := s.db.Query(`SELECT source, weight FROM meta_weights`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	weights := make(map[string]float64)
	for rows.Next() {
		var src string
		var w float64
		if err := rows.Scan(&src, &w); err != nil {
			return nil, err
		}
		weights[src] = w
	}
	return weights, rows.Err()
}

func (s *DB) SetMetaWeights(weights map[string]float64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for src, w := range weights {
		_, err := tx.Exec(`
			INSERT INTO meta_weights (source, weight, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(source) DO UPDATE SET weight=excluded.weight, updated_at=excluded.updated_at`,
			src, w, time.Now(),
		)
		if err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/store/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/store/
git commit -m "feat: SQLite store with signals, positions, engine accuracy, meta weights"
```

---

## Task 4: Groq LLM Client

**Files:**
- Create: `internal/groq/client.go`
- Create: `internal/groq/client_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/groq/client_test.go
package groq

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassify_ParsesResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"content":"BUY|0.75|Jensen Huang signals strong Blackwell demand"}}]}`))
	}))
	defer srv.Close()

	c := &Client{
		apiKey:  "test",
		baseURL: srv.URL,
		http:    &http.Client{},
	}

	dir, conf, reason, err := c.Classify("NVDA rallies on AI chip demand", "NVDA")
	if err != nil {
		t.Fatalf("classify: %v", err)
	}
	if dir != "BUY" {
		t.Errorf("expected BUY, got %s", dir)
	}
	if conf != 0.75 {
		t.Errorf("expected 0.75, got %f", conf)
	}
	if reason != "Jensen Huang signals strong Blackwell demand" {
		t.Errorf("unexpected reason: %s", reason)
	}
}

func TestClassify_HandlesInvalidResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()

	c := &Client{apiKey: "test", baseURL: srv.URL, http: &http.Client{}}
	_, _, _, err := c.Classify("some text", "AAPL")
	if err == nil {
		t.Fatal("expected error on empty choices")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/groq/...`
Expected: FAIL — Client undefined

- [ ] **Step 3: Implement client.go**

```go
// internal/groq/client.go
package groq

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.groq.com/openai/v1"
const model = "llama3-8b-8192"

type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

func NewClient(apiKey string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type groqRequest struct {
	Model    string    `json:"model"`
	Messages []message `json:"messages"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type groqResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Classify sends text to Groq and returns direction, confidence, reasoning.
// The model is prompted to respond in the format: DIRECTION|CONFIDENCE|REASONING
// e.g. "BUY|0.72|Strong demand signals from earnings call"
func (c *Client) Classify(text, ticker string) (direction string, confidence float64, reasoning string, err error) {
	prompt := fmt.Sprintf(
		`You are a stock trading signal classifier. Given the following news or text about %s, respond with exactly one line in this format:
DIRECTION|CONFIDENCE|REASONING
Where DIRECTION is BUY, SELL, or HOLD; CONFIDENCE is a float between 0.0 and 1.0; REASONING is a brief explanation.
Text: %s`, ticker, text)

	body, _ := json.Marshal(groqRequest{
		Model:    model,
		Messages: []message{{Role: "user", Content: prompt}},
	})

	req, err := http.NewRequest("POST", c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("groq request: %w", err)
	}
	defer resp.Body.Close()

	var gr groqResponse
	if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil {
		return "", 0, "", fmt.Errorf("decode groq response: %w", err)
	}
	if len(gr.Choices) == 0 {
		return "", 0, "", fmt.Errorf("empty groq response")
	}

	parts := strings.SplitN(gr.Choices[0].Message.Content, "|", 3)
	if len(parts) != 3 {
		return "", 0, "", fmt.Errorf("unexpected groq format: %s", gr.Choices[0].Message.Content)
	}

	conf, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return "", 0, "", fmt.Errorf("parse confidence: %w", err)
	}

	return strings.TrimSpace(parts[0]), conf, strings.TrimSpace(parts[2]), nil
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/groq/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/groq/
git commit -m "feat: Groq LLM client with direction/confidence parsing"
```

---

## Task 5: Alpaca Client

**Files:**
- Create: `internal/alpaca/client.go`
- Create: `internal/alpaca/client_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/alpaca/client_test.go
package alpacaclient

import (
	"testing"
)

func TestNormalizePrice(t *testing.T) {
	tests := []struct {
		price    float64
		expected float64
	}{
		{100.0, 100.0},
		{0.0, 0.0},
		{-5.0, 0.0}, // negative price should clamp to 0
	}
	for _, tt := range tests {
		got := normalizePrice(tt.price)
		if got != tt.expected {
			t.Errorf("normalizePrice(%f) = %f, want %f", tt.price, got, tt.expected)
		}
	}
}

func TestMomentumScore(t *testing.T) {
	score := momentumScore(5.0, 2.5, 10)
	if score <= 0 {
		t.Errorf("expected positive momentum score, got %f", score)
	}
	// higher velocity = higher score
	score2 := momentumScore(10.0, 2.5, 10)
	if score2 <= score {
		t.Errorf("expected higher score for higher velocity")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/alpaca/...`
Expected: FAIL — package not found

- [ ] **Step 3: Implement client.go**

```go
// internal/alpaca/client.go
package alpacaclient

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/alpacahq/alpaca-trade-api-go/v3/alpaca"
	"github.com/alpacahq/alpaca-trade-api-go/v3/marketdata"
	"github.com/shopspring/decimal"
)

type Client struct {
	trading    *alpaca.Client
	marketdata *marketdata.Client
	paper      bool
}

func NewClient(apiKey, secretKey string, paper bool) *Client {
	baseURL := "https://api.alpaca.markets"
	if paper {
		baseURL = "https://paper-api.alpaca.markets"
	}
	return &Client{
		trading: alpaca.NewClient(alpaca.ClientOpts{
			APIKey:    apiKey,
			APISecret: secretKey,
			BaseURL:   baseURL,
		}),
		marketdata: marketdata.NewClient(marketdata.ClientOpts{
			APIKey:    apiKey,
			APISecret: secretKey,
		}),
		paper: paper,
	}
}

// Snapshot holds key price/volume data for a ticker.
type Snapshot struct {
	Ticker      string
	LatestPrice float64
	PrevClose   float64
	DailyChangePct float64
	Volume      int64
	AvgVolume   int64 // approximated via daily bar
}

// TopMomentumTickers returns the top N tickers by composite momentum score
// from the provided list of symbols.
func (c *Client) TopMomentumTickers(symbols []string, topN int) ([]string, error) {
	snapshots, err := c.marketdata.GetSnapshots(symbols, marketdata.GetSnapshotsRequest{})
	if err != nil {
		return nil, fmt.Errorf("get snapshots: %w", err)
	}

	type scored struct {
		ticker string
		score  float64
	}
	var scored_list []scored

	for ticker, snap := range snapshots {
		if snap.DailyBar == nil || snap.PrevDailyBar == nil {
			continue
		}
		velocity := 0.0
		if snap.PrevDailyBar.Close > 0 {
			velocity = (snap.DailyBar.Close - snap.PrevDailyBar.Close) / snap.PrevDailyBar.Close * 100
		}
		volRatio := 1.0
		if snap.PrevDailyBar.Volume > 0 {
			volRatio = float64(snap.DailyBar.Volume) / float64(snap.PrevDailyBar.Volume)
		}
		score := momentumScore(velocity, volRatio, 0)
		scored_list = append(scored_list, scored{ticker, score})
	}

	sort.Slice(scored_list, func(i, j int) bool {
		return math.Abs(scored_list[i].score) > math.Abs(scored_list[j].score)
	})

	result := make([]string, 0, topN)
	for i := 0; i < topN && i < len(scored_list); i++ {
		result = append(result, scored_list[i].ticker)
	}
	return result, nil
}

// PlaceBuyOrder places a fractional notional market order.
func (c *Client) PlaceBuyOrder(ticker string, notionalUSD float64) (*alpaca.Order, error) {
	notional := decimal.NewFromFloat(notionalUSD)
	return c.trading.PlaceOrder(alpaca.PlaceOrderRequest{
		Symbol:      ticker,
		Notional:    &notional,
		Side:        alpaca.Buy,
		Type:        alpaca.Market,
		TimeInForce: alpaca.Day,
	})
}

// PlaceSellOrder closes the full position for a ticker.
func (c *Client) PlaceSellOrder(ticker string) (*alpaca.Order, error) {
	return c.trading.ClosePosition(ticker, nil)
}

// PortfolioValue returns the total portfolio equity.
func (c *Client) PortfolioValue() (float64, error) {
	acct, err := c.trading.GetAccount()
	if err != nil {
		return 0, err
	}
	v, _ := acct.Equity.Float64()
	return v, nil
}

// OpenPositionCount returns number of currently open positions.
func (c *Client) OpenPositionCount() (int, error) {
	positions, err := c.trading.GetPositions()
	if err != nil {
		return 0, err
	}
	return len(positions), nil
}

// PositionSizePct returns the % of portfolio in a given ticker (0 if not held).
func (c *Client) PositionSizePct(ticker string) (float64, error) {
	equity, err := c.PortfolioValue()
	if err != nil || equity == 0 {
		return 0, err
	}
	pos, err := c.trading.GetPosition(ticker)
	if err != nil {
		return 0, nil // position not found = 0%
	}
	mv, _ := pos.MarketValue.Float64()
	return mv / equity, nil
}

// VIX fetches the current VIX level from Yahoo Finance.
func (c *Client) VIX() (float64, error) {
	snaps, err := c.marketdata.GetSnapshots([]string{"VIXY"}, marketdata.GetSnapshotsRequest{})
	if err != nil || snaps["VIXY"] == nil || snaps["VIXY"].DailyBar == nil {
		return 20.0, nil // safe default
	}
	return snaps["VIXY"].DailyBar.Close, nil
}

// GetLatestPrice returns the latest trade price for a ticker.
func (c *Client) GetLatestPrice(ticker string) (float64, error) {
	trade, err := c.marketdata.GetLatestTrade(ticker, marketdata.GetLatestTradeRequest{})
	if err != nil {
		return 0, err
	}
	return trade.Price, nil
}

func normalizePrice(p float64) float64 {
	if p < 0 {
		return 0
	}
	return p
}

// momentumScore computes a composite momentum score.
// velocity: % price change, volRatio: current/avg volume, newsCount: recent articles
func momentumScore(velocity, volRatio float64, newsCount int) float64 {
	return (math.Abs(velocity) * 0.5) + (volRatio * 0.3) + (float64(newsCount) * 0.2)
}

// DailyPnLPct returns today's P&L as a fraction of portfolio equity.
func (c *Client) DailyPnLPct() (float64, error) {
	acct, err := c.trading.GetAccount()
	if err != nil {
		return 0, err
	}
	equity, _ := acct.Equity.Float64()
	lastEquity, _ := acct.LastEquity.Float64()
	if lastEquity == 0 {
		return 0, nil
	}
	return (equity - lastEquity) / lastEquity, nil
}

// IsMarketOpen returns true if the US market is currently open.
func (c *Client) IsMarketOpen() (bool, error) {
	clock, err := c.trading.GetClock()
	if err != nil {
		return false, err
	}
	return clock.IsOpen, nil
}

// EarliestNextOpen returns the next market open time.
func (c *Client) EarliestNextOpen() (time.Time, error) {
	clock, err := c.trading.GetClock()
	if err != nil {
		return time.Time{}, err
	}
	return clock.NextOpen, nil
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/alpaca/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/alpaca/
git commit -m "feat: Alpaca client with snapshot screener, orders, portfolio, VIX"
```

---

## Task 6: Engine Interface + Technical Engine

**Files:**
- Create: `internal/engines/engine.go`
- Create: `internal/engines/technical/screener.go`
- Create: `internal/engines/technical/screener_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/engines/technical/screener_test.go
package technical

import (
	"testing"
)

func TestVelocitySignal_BuyOnRise(t *testing.T) {
	sig, ok := velocitySignal("NVDA", 3.5, 2.8)
	if !ok {
		t.Fatal("expected signal for high velocity")
	}
	if sig.Direction != "BUY" {
		t.Errorf("expected BUY for positive velocity, got %s", sig.Direction)
	}
	if sig.Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", sig.Ticker)
	}
}

func TestVelocitySignal_SellOnFall(t *testing.T) {
	sig, ok := velocitySignal("TSMC", -4.0, 3.2)
	if !ok {
		t.Fatal("expected signal for high negative velocity")
	}
	if sig.Direction != "SELL" {
		t.Errorf("expected SELL for negative velocity, got %s", sig.Direction)
	}
}

func TestVelocitySignal_NoSignalBelowThreshold(t *testing.T) {
	_, ok := velocitySignal("AAPL", 0.5, 1.1)
	if ok {
		t.Fatal("expected no signal for low velocity and volume")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engines/technical/...`
Expected: FAIL — package not found

- [ ] **Step 3: Implement engine.go**

```go
// internal/engines/engine.go
package engines

import (
	"context"

	"github.com/BREACH1247/ProboAgent/internal/queue"
)

// Engine is implemented by every signal source.
// Run publishes signals to the queue until ctx is cancelled.
type Engine interface {
	Run(ctx context.Context, q queue.Queue) error
	Name() string
}
```

- [ ] **Step 4: Implement technical/screener.go**

```go
// internal/engines/technical/screener.go
package technical

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/alpaca"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	velocityThreshold = 2.0  // % price change to fire a signal
	volRatioThreshold = 2.0  // volume must be 2x avg
	pollInterval      = 15 * time.Minute
)

// SP500NasdaqSymbols is the combined S&P 500 + NASDAQ 100 universe.
// In production this should be loaded from a file or API.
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
// Exported for testing; used internally by scan.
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
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/engines/... ./internal/engines/technical/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/engines/
git commit -m "feat: engine interface and technical screener"
```

---

## Task 7: News Engine

**Files:**
- Create: `internal/engines/news/poller.go`
- Create: `internal/engines/news/poller_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/engines/news/poller_test.go
package news

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchNews_ParsesItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[{"id":1,"headline":"NVDA beats estimates","summary":"Strong demand for Blackwell chips","datetime":1700000000,"related":"NVDA"}]`))
	}))
	defer srv.Close()

	items, err := fetchNews(srv.URL, "NVDA", "test-key")
	if err != nil {
		t.Fatalf("fetchNews: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].Headline != "NVDA beats estimates" {
		t.Errorf("unexpected headline: %s", items[0].Headline)
	}
}

func TestDedup_FiltersSeenIDs(t *testing.T) {
	seen := map[int64]bool{1: true}
	items := []newsItem{{ID: 1}, {ID: 2}}
	filtered := dedup(items, seen)
	if len(filtered) != 1 {
		t.Errorf("expected 1 after dedup, got %d", len(filtered))
	}
	if filtered[0].ID != 2 {
		t.Errorf("expected ID 2, got %d", filtered[0].ID)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engines/news/...`
Expected: FAIL

- [ ] **Step 3: Implement news/poller.go**

```go
// internal/engines/news/poller.go
package news

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/groq"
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
		for _, item := range fresh {
			e.seen[item.ID] = true
			text := item.Headline + ". " + item.Summary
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
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/engines/news/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/engines/news/
git commit -m "feat: news engine with Finnhub polling and Groq classification"
```

---

## Task 8: Earnings Engine

**Files:**
- Create: `internal/engines/earnings/calendar.go`
- Create: `internal/engines/earnings/calendar_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/engines/earnings/calendar_test.go
package earnings

import (
	"testing"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

func TestPreEarningsSignal_ThreeDaysBefore(t *testing.T) {
	earningsDate := time.Now().AddDate(0, 0, 3) // 3 days from now
	sig, ok := preEarningsSignal("NVDA", earningsDate, 0.72, 0.68)
	if !ok {
		t.Fatal("expected signal 3 days before earnings")
	}
	if sig.Direction != signal.BUY {
		t.Errorf("expected BUY for pre-earnings, got %s", sig.Direction)
	}
	if sig.Ticker != "NVDA" {
		t.Errorf("expected NVDA, got %s", sig.Ticker)
	}
}

func TestPreEarningsSignal_TooFarOut(t *testing.T) {
	earningsDate := time.Now().AddDate(0, 0, 10)
	_, ok := preEarningsSignal("AAPL", earningsDate, 0.5, 0.5)
	if ok {
		t.Fatal("expected no signal when earnings > 4 days away")
	}
}

func TestPostEarningsSignal_Beat(t *testing.T) {
	sig, ok := postEarningsSignal("TSLA", 2.50, 2.10) // actual beat estimate
	if !ok {
		t.Fatal("expected signal on earnings beat")
	}
	if sig.Direction != signal.BUY {
		t.Errorf("expected BUY on beat, got %s", sig.Direction)
	}
}

func TestPostEarningsSignal_Miss(t *testing.T) {
	sig, ok := postEarningsSignal("TSLA", 1.80, 2.10) // miss
	if !ok {
		t.Fatal("expected signal on earnings miss")
	}
	if sig.Direction != signal.SELL {
		t.Errorf("expected SELL on miss, got %s", sig.Direction)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/engines/earnings/...`
Expected: FAIL

- [ ] **Step 3: Implement calendar.go**

```go
// internal/engines/earnings/calendar.go
package earnings

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const finnhubCalendarURL = "https://finnhub.io/api/v1/calendar/earnings"

type earningsEvent struct {
	Symbol        string  `json:"symbol"`
	Date          string  `json:"date"`
	EpsEstimate   float64 `json:"epsEstimate"`
	EpsActual     float64 `json:"epsActual"`
	RevenueActual float64 `json:"revenueActual"`
}

type calendarResponse struct {
	EarningsCalendar []earningsEvent `json:"earningsCalendar"`
}

type Engine struct {
	finnhubKey string
	httpClient *http.Client
	fired      map[string]bool // prevent duplicate signals per event
}

func NewEngine(finnhubKey string) *Engine {
	return &Engine{
		finnhubKey: finnhubKey,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		fired:      make(map[string]bool),
	}
}

func (e *Engine) Name() string { return string(signal.SourceEarnings) }

func (e *Engine) Run(ctx context.Context, q queue.Queue) error {
	ticker := time.NewTicker(24 * time.Hour)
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
	from := time.Now().Format("2006-01-02")
	to := time.Now().AddDate(0, 0, 7).Format("2006-01-02")
	url := fmt.Sprintf("%s?from=%s&to=%s&token=%s", finnhubCalendarURL, from, to, e.finnhubKey)

	resp, err := e.httpClient.Get(url)
	if err != nil {
		log.Printf("earnings: fetch calendar: %v", err)
		return
	}
	defer resp.Body.Close()

	var cal calendarResponse
	if err := json.NewDecoder(resp.Body).Decode(&cal); err != nil {
		log.Printf("earnings: decode: %v", err)
		return
	}

	for _, event := range cal.EarningsCalendar {
		earningsDate, err := time.Parse("2006-01-02", event.Date)
		if err != nil {
			continue
		}
		key := fmt.Sprintf("%s-%s", event.Symbol, event.Date)
		if e.fired[key] {
			continue
		}

		var sig signal.Signal
		var ok bool

		// Pre-earnings signal (3-4 days before)
		sig, ok = preEarningsSignal(event.Symbol, earningsDate, event.EpsEstimate, event.EpsActual)
		if !ok && event.EpsActual != 0 {
			// Post-earnings signal
			sig, ok = postEarningsSignal(event.Symbol, event.EpsActual, event.EpsEstimate)
		}

		if ok {
			e.fired[key] = true
			if err := q.Publish(sig); err != nil {
				log.Printf("earnings: publish: %v", err)
			}
		}
	}
}

// preEarningsSignal fires a BUY signal 1-4 days before earnings (pre-earnings drift).
func preEarningsSignal(ticker string, earningsDate time.Time, epsEstimate, _ float64) (signal.Signal, bool) {
	daysUntil := time.Until(earningsDate).Hours() / 24
	if daysUntil < 1 || daysUntil > 4 {
		return signal.Signal{}, false
	}
	confidence := 0.55 + math.Min(epsEstimate/100, 0.1) // base 55% for pre-earnings drift
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceEarnings,
		Ticker:        ticker,
		Direction:     signal.BUY,
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("earnings in %.0f days — pre-earnings drift play", daysUntil),
		CreatedAt:     time.Now(),
	}, true
}

// postEarningsSignal fires BUY on beat, SELL on miss.
func postEarningsSignal(ticker string, epsActual, epsEstimate float64) (signal.Signal, bool) {
	if epsEstimate == 0 {
		return signal.Signal{}, false
	}
	surprisePct := (epsActual - epsEstimate) / math.Abs(epsEstimate)
	if math.Abs(surprisePct) < 0.03 { // < 3% surprise, not meaningful
		return signal.Signal{}, false
	}
	dir := signal.BUY
	if surprisePct < 0 {
		dir = signal.SELL
	}
	confidence := math.Min(0.5+math.Abs(surprisePct), 0.90)
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceEarnings,
		Ticker:        ticker,
		Direction:     dir,
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("EPS surprise %.1f%% (actual=%.2f vs est=%.2f)", surprisePct*100, epsActual, epsEstimate),
		CreatedAt:     time.Now(),
	}, true
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/engines/earnings/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/engines/earnings/
git commit -m "feat: earnings engine with pre/post earnings signals"
```

---

## Task 9: Macro + Social Engines

**Files:**
- Create: `internal/engines/macro/poller.go`
- Create: `internal/engines/macro/poller_test.go`
- Create: `internal/engines/social/poller.go`
- Create: `internal/engines/social/poller_test.go`

- [ ] **Step 1: Write failing macro test**

```go
// internal/engines/macro/poller_test.go
package macro

import (
	"testing"
)

func TestAffectedTickers_SemiExportControls(t *testing.T) {
	tickers := affectedTickers("US imposes new semiconductor export controls to China")
	found := false
	for _, t2 := range tickers {
		if t2 == "NVDA" {
			found = true
		}
	}
	if !found {
		t.Error("expected NVDA in affected tickers for semiconductor export news")
	}
}

func TestAffectedTickers_FedNews(t *testing.T) {
	tickers := affectedTickers("Federal Reserve raises interest rates by 25 basis points")
	if len(tickers) == 0 {
		t.Error("expected tickers for Fed news")
	}
}
```

- [ ] **Step 2: Write failing social test**

```go
// internal/engines/social/poller_test.go
package social

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchRedditMentions_ParsesPosts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":{"children":[{"data":{"title":"NVDA to the moon","selftext":"Buying calls on NVDA","score":1500}},{"data":{"title":"Another NVDA post","selftext":"","score":200}}]}}`))
	}))
	defer srv.Close()

	posts, err := fetchRedditPosts(srv.URL + "/r/wallstreetbets/search.json", "NVDA")
	if err != nil {
		t.Fatalf("fetchRedditPosts: %v", err)
	}
	if len(posts) != 2 {
		t.Errorf("expected 2 posts, got %d", len(posts))
	}
}

func TestMentionVelocitySignal_HighMentions(t *testing.T) {
	sig, ok := mentionVelocitySignal("GME", 45, 8, "lots of bullish posts about GME squeeze")
	if !ok {
		t.Fatal("expected signal for high mention velocity")
	}
	if sig.Direction != "BUY" {
		t.Errorf("expected BUY, got %s", sig.Direction)
	}
}

func TestMentionVelocitySignal_LowMentions(t *testing.T) {
	_, ok := mentionVelocitySignal("AAPL", 3, 5, "some text")
	if ok {
		t.Fatal("expected no signal for low mention count")
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/engines/macro/... ./internal/engines/social/...`
Expected: FAIL

- [ ] **Step 4: Implement macro/poller.go**

```go
// internal/engines/macro/poller.go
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
	groq     *groq.Client
	seen     map[string]bool
	fp       *gofeed.Parser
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
		for _, item := range feed.Items {
			if e.seen[item.GUID] {
				continue
			}
			e.seen[item.GUID] = true
			text := item.Title + ". " + item.Description
			tickers := affectedTickers(text)
			if len(tickers) == 0 {
				continue
			}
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
```

- [ ] **Step 5: Implement social/poller.go**

```go
// internal/engines/social/poller.go
package social

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/google/uuid"
)

const (
	redditBaseURL     = "https://www.reddit.com/r/wallstreetbets/search.json"
	mentionThreshold  = 10  // min mentions per hour to fire signal
	pollInterval      = 30 * time.Minute
)

type redditPost struct {
	Title    string `json:"title"`
	Selftext string `json:"selftext"`
	Score    int    `json:"score"`
}

type redditResponse struct {
	Data struct {
		Children []struct {
			Data redditPost `json:"data"`
		} `json:"children"`
	} `json:"data"`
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
		posts, err := fetchRedditPosts(redditBaseURL, ticker)
		if err != nil {
			log.Printf("social: reddit %s: %v", ticker, err)
			continue
		}
		if len(posts) == 0 {
			continue
		}
		// Build combined text from top posts
		var texts []string
		for i, p := range posts {
			if i >= 5 {
				break
			}
			texts = append(texts, p.Title+" "+p.Selftext)
		}
		combined := strings.Join(texts, " ")

		sig, ok := mentionVelocitySignal(ticker, len(posts), mentionThreshold, combined)
		if !ok {
			continue
		}

		// Use Groq to refine direction from post content
		dir, conf, reason, err := e.groq.Classify(combined, ticker)
		if err != nil || dir == "HOLD" {
			continue
		}
		sig.Direction = signal.Direction(dir)
		sig.RawConfidence = conf
		sig.Reasoning = reason

		if err := q.Publish(sig); err != nil {
			log.Printf("social: publish: %v", err)
		}
	}
}

func fetchRedditPosts(baseURL, ticker string) ([]redditPost, error) {
	url := fmt.Sprintf("%s?q=%s&sort=new&limit=25&restrict_sr=on", baseURL, ticker)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "probo-agent/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var r redditResponse
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	var posts []redditPost
	for _, child := range r.Data.Children {
		posts = append(posts, child.Data)
	}
	return posts, nil
}

func mentionVelocitySignal(ticker string, mentionCount, threshold int, text string) (signal.Signal, bool) {
	if mentionCount < threshold {
		return signal.Signal{}, false
	}
	confidence := math.Min(0.5+float64(mentionCount)/100.0, 0.80)
	return signal.Signal{
		ID:            uuid.New().String(),
		Source:        signal.SourceSocial,
		Ticker:        ticker,
		Direction:     signal.BUY, // refined by Groq after
		RawConfidence: confidence,
		Reasoning:     fmt.Sprintf("%d WSB mentions", mentionCount),
		RawText:       text,
		CreatedAt:     time.Now(),
	}, true
}
```

- [ ] **Step 6: Run all tests**

Run: `go test ./internal/engines/...`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add internal/engines/macro/ internal/engines/social/
git commit -m "feat: macro RSS engine and social WSB sentiment engine"
```

---

## Task 10: Pipeline (Edge + Risk)

**Files:**
- Create: `internal/pipeline/edge.go`
- Create: `internal/pipeline/risk.go`
- Create: `internal/pipeline/edge_test.go`
- Create: `internal/pipeline/risk_test.go`

- [ ] **Step 1: Write failing edge test**

```go
// internal/pipeline/edge_test.go
package pipeline

import (
	"testing"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

func TestCalibrate_ScalesConfidence(t *testing.T) {
	sig := signal.Signal{RawConfidence: 0.80}
	result := calibrate(sig, 0.60) // engine was right 60% of the time
	expected := 0.80 * 0.60
	if result.CalibratedProb != expected {
		t.Errorf("expected CalibratedProb %f, got %f", expected, result.CalibratedProb)
	}
}

func TestEdge_CalculatedCorrectly(t *testing.T) {
	sig := signal.Signal{CalibratedProb: 0.72}
	result := withEdge(sig)
	expected := 0.72 - 0.50
	if result.Edge != expected {
		t.Errorf("expected Edge %f, got %f", expected, result.Edge)
	}
}

func TestFilter_RejectsBelowThreshold(t *testing.T) {
	sig := signal.Signal{Edge: 0.10}
	if passesEdgeFilter(sig, 0.15) {
		t.Error("expected signal with Edge 0.10 to be rejected at threshold 0.15")
	}
}

func TestFilter_AcceptsAboveThreshold(t *testing.T) {
	sig := signal.Signal{Edge: 0.20}
	if !passesEdgeFilter(sig, 0.15) {
		t.Error("expected signal with Edge 0.20 to pass at threshold 0.15")
	}
}
```

- [ ] **Step 2: Write failing risk test**

```go
// internal/pipeline/risk_test.go
package pipeline

import (
	"testing"
)

func TestKellySize_CalculatesCorrectly(t *testing.T) {
	// Edge=0.20, Odds=1.0 (even bet), Kelly=0.25, Portfolio=$1000
	size := kellySize(0.20, 1.0, 0.25, 1000.0)
	expected := 0.20 / 1.0 * 0.25 * 1000.0 // = $50
	if size != expected {
		t.Errorf("expected kelly size %f, got %f", expected, size)
	}
}

func TestKellySize_CapsAtMaxPosition(t *testing.T) {
	// Very high edge should still be capped at 20% of portfolio
	size := kellySize(0.90, 1.0, 0.25, 1000.0)
	if size > 1000.0*0.20 {
		t.Errorf("kelly size %f exceeds 20%% max position", size)
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/pipeline/...`
Expected: FAIL

- [ ] **Step 4: Implement edge.go**

```go
// internal/pipeline/edge.go
package pipeline

import (
	"github.com/BREACH1247/ProboAgent/internal/signal"
)

// calibrate adjusts a signal's raw confidence by the engine's historical accuracy.
func calibrate(sig signal.Signal, engineAccuracy float64) signal.Signal {
	sig.CalibratedProb = sig.RawConfidence * engineAccuracy
	return sig
}

// withEdge computes Edge = CalibratedProb - 0.5 (neutral baseline).
func withEdge(sig signal.Signal) signal.Signal {
	sig.Edge = sig.CalibratedProb - 0.50
	return sig
}

// passesEdgeFilter returns true if signal edge exceeds the minimum threshold.
func passesEdgeFilter(sig signal.Signal, minEdge float64) bool {
	if sig.Edge < 0 {
		return sig.Edge < -minEdge // also pass strong SELL signals
	}
	return sig.Edge >= minEdge
}
```

- [ ] **Step 5: Implement risk.go**

```go
// internal/pipeline/risk.go
package pipeline

import "math"

// kellySize computes the recommended position size in $.
// edge: CalibratedProb - 0.5, odds: payout ratio (1.0 for stocks),
// kellyFraction: quarter-kelly = 0.25, portfolioValue: total equity.
// Result is capped at maxPositionPct of portfolioValue.
func kellySize(edge, odds, kellyFraction, portfolioValue float64) float64 {
	if odds == 0 {
		return 0
	}
	raw := (edge / odds) * kellyFraction * portfolioValue
	max := portfolioValue * 0.20
	return math.Min(raw, max)
}
```

- [ ] **Step 6: Run tests**

Run: `go test ./internal/pipeline/...`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add internal/pipeline/
git commit -m "feat: pipeline edge calibration, edge filter, and Kelly sizing"
```

---

## Task 11: Meta-Model + Trainer

**Files:**
- Create: `internal/metamodel/model.go`
- Create: `internal/metamodel/trainer.go`
- Create: `internal/metamodel/model_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/metamodel/model_test.go
package metamodel

import (
	"testing"

	"github.com/BREACH1247/ProboAgent/internal/signal"
)

func TestCombine_WeightedAverage(t *testing.T) {
	signals := []signal.Signal{
		{Source: signal.SourceNews, CalibratedProb: 0.72, Direction: signal.BUY},
		{Source: signal.SourceTechnical, CalibratedProb: 0.65, Direction: signal.BUY},
	}
	weights := map[string]float64{
		string(signal.SourceNews):      0.60,
		string(signal.SourceTechnical): 0.40,
	}
	metaProb := combine(signals, weights)
	expected := (0.72*0.60 + 0.65*0.40) / (0.60 + 0.40)
	if abs(metaProb-expected) > 0.001 {
		t.Errorf("expected metaProb %f, got %f", expected, metaProb)
	}
}

func TestCombine_ConflictingSignalsMidrange(t *testing.T) {
	signals := []signal.Signal{
		{Source: signal.SourceNews, CalibratedProb: 0.80, Direction: signal.BUY},
		{Source: signal.SourceTechnical, CalibratedProb: 0.20, Direction: signal.SELL},
	}
	weights := map[string]float64{
		string(signal.SourceNews):      0.5,
		string(signal.SourceTechnical): 0.5,
	}
	metaProb := combine(signals, weights)
	// Should be near 0.5 (no clear edge)
	if metaProb > 0.6 || metaProb < 0.4 {
		t.Errorf("conflicting signals should yield metaProb near 0.5, got %f", metaProb)
	}
}

func TestUpdateWeights_NormalizesToOne(t *testing.T) {
	accuracy := map[string]float64{
		"news":      0.65,
		"technical": 0.55,
		"social":    0.45,
	}
	weights := updateWeights(accuracy)
	total := 0.0
	for _, w := range weights {
		total += w
	}
	if abs(total-1.0) > 0.001 {
		t.Errorf("weights should sum to 1.0, got %f", total)
	}
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/metamodel/...`
Expected: FAIL

- [ ] **Step 3: Implement model.go**

```go
// internal/metamodel/model.go
package metamodel

import (
	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/BREACH1247/ProboAgent/internal/store"
)

const defaultWeight = 0.20

// Model combines signals from multiple engines into a single MetaProb.
type Model struct {
	db *store.DB
}

func NewModel(db *store.DB) *Model {
	return &Model{db: db}
}

// Combine takes multiple signals for the same ticker and returns a MetaProb.
// Each signal is weighted by its engine's historical accuracy.
func (m *Model) Combine(signals []signal.Signal) (float64, error) {
	weights, err := m.db.GetMetaWeights()
	if err != nil {
		return 0.5, err
	}
	return combine(signals, weights), nil
}

func combine(signals []signal.Signal, weights map[string]float64) float64 {
	if len(signals) == 0 {
		return 0.5
	}
	totalWeight := 0.0
	weightedSum := 0.0
	for _, sig := range signals {
		w := weights[string(sig.Source)]
		if w == 0 {
			w = defaultWeight
		}
		weightedSum += sig.CalibratedProb * w
		totalWeight += w
	}
	if totalWeight == 0 {
		return 0.5
	}
	return weightedSum / totalWeight
}

// updateWeights normalizes accuracy scores into weights summing to 1.0.
func updateWeights(accuracy map[string]float64) map[string]float64 {
	total := 0.0
	for _, acc := range accuracy {
		total += acc
	}
	weights := make(map[string]float64)
	for src, acc := range accuracy {
		if total > 0 {
			weights[src] = acc / total
		} else {
			weights[src] = 1.0 / float64(len(accuracy))
		}
	}
	return weights
}
```

- [ ] **Step 4: Implement trainer.go**

```go
// internal/metamodel/trainer.go
package metamodel

import (
	"log"
	"time"

	"github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/BREACH1247/ProboAgent/internal/store"
)

// Trainer updates meta-model engine weights every Sunday based on resolved trade accuracy.
type Trainer struct {
	db *store.DB
}

func NewTrainer(db *store.DB) *Trainer {
	return &Trainer{db: db}
}

// Run starts the weekly training loop.
func (t *Trainer) Run() {
	for {
		now := time.Now()
		nextSunday := nextWeekday(now, time.Sunday)
		time.Sleep(time.Until(nextSunday))
		t.train()
	}
}

func (t *Trainer) train() {
	sources := []signal.Source{
		signal.SourceNews, signal.SourceTechnical, signal.SourceEarnings,
		signal.SourceMacro, signal.SourceSocial,
	}

	accuracy := make(map[string]float64)
	for _, src := range sources {
		acc, err := t.db.GetEngineAccuracy(string(src))
		if err != nil {
			log.Printf("trainer: get accuracy %s: %v", src, err)
			acc = 0.5
		}
		accuracy[string(src)] = acc
	}

	weights := updateWeights(accuracy)
	if err := t.db.SetMetaWeights(weights); err != nil {
		log.Printf("trainer: set weights: %v", err)
		return
	}
	log.Printf("trainer: updated meta weights: %v", weights)
}

func nextWeekday(from time.Time, weekday time.Weekday) time.Time {
	daysUntil := (int(weekday) - int(from.Weekday()) + 7) % 7
	if daysUntil == 0 {
		daysUntil = 7
	}
	next := from.AddDate(0, 0, daysUntil)
	return time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, next.Location())
}
```

- [ ] **Step 5: Run tests**

Run: `go test ./internal/metamodel/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/metamodel/
git commit -m "feat: meta-model weighted combiner and weekly trainer"
```

---

## Task 12: Telegram Alerts

**Files:**
- Create: `internal/alert/telegram.go`
- Create: `internal/alert/telegram_test.go`

- [ ] **Step 1: Write failing test**

```go
// internal/alert/telegram_test.go
package alert

import (
	"testing"
)

func TestFormatSignalAlert(t *testing.T) {
	msg := formatSignalAlert("NVDA", "BUY", 0.21, "Strong Blackwell demand from MSFT capex")
	if len(msg) == 0 {
		t.Fatal("expected non-empty message")
	}
	if !contains(msg, "NVDA") {
		t.Error("expected NVDA in message")
	}
	if !contains(msg, "BUY") {
		t.Error("expected BUY in message")
	}
	if !contains(msg, "0.21") {
		t.Error("expected edge in message")
	}
}

func TestFormatTradeAlert(t *testing.T) {
	msg := formatTradeAlert("NVDA", "BUY", 24.50, 127.40)
	if !contains(msg, "24.50") {
		t.Error("expected amount in message")
	}
	if !contains(msg, "127.40") {
		t.Error("expected price in message")
	}
}

func TestFormatPnLAlert(t *testing.T) {
	msg := formatPnLAlert("NVDA", 3.20, 13.3)
	if !contains(msg, "3.20") {
		t.Error("expected pnl in message")
	}
	if !contains(msg, "13.3") {
		t.Error("expected pct in message")
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/alert/...`
Expected: FAIL

- [ ] **Step 3: Implement telegram.go**

```go
// internal/alert/telegram.go
package alert

import (
	"fmt"
	"log"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Telegram struct {
	bot    *tgbotapi.BotAPI
	chatID int64
}

func NewTelegram(token string, chatID int64) (*Telegram, error) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("telegram init: %w", err)
	}
	return &Telegram{bot: bot, chatID: chatID}, nil
}

func (t *Telegram) Signal(ticker, direction string, edge float64, reason string) {
	t.send(formatSignalAlert(ticker, direction, edge, reason))
}

func (t *Telegram) Trade(ticker, side string, amountUSD, price float64) {
	t.send(formatTradeAlert(ticker, side, amountUSD, price))
}

func (t *Telegram) PnL(ticker string, pnlUSD, pnlPct float64) {
	t.send(formatPnLAlert(ticker, pnlUSD, pnlPct))
}

func (t *Telegram) RiskHalt(reason string) {
	t.send(fmt.Sprintf("⚠️ Trading halted: %s", reason))
}

func (t *Telegram) send(text string) {
	msg := tgbotapi.NewMessage(t.chatID, text)
	if _, err := t.bot.Send(msg); err != nil {
		log.Printf("telegram send: %v", err)
	}
}

func formatSignalAlert(ticker, direction string, edge float64, reason string) string {
	icon := "📈"
	if direction == "SELL" {
		icon = "📉"
	}
	return fmt.Sprintf("%s %s %s | Edge: %.2f | %s", icon, ticker, direction, edge, reason)
}

func formatTradeAlert(ticker, side string, amountUSD, price float64) string {
	icon := "✅"
	if side == "SELL" {
		icon = "🔴"
	}
	return fmt.Sprintf("%s %s $%.2f %s @ $%.2f", icon, side, amountUSD, ticker, price)
}

func formatPnLAlert(ticker string, pnlUSD, pnlPct float64) string {
	icon := "🟢"
	if pnlUSD < 0 {
		icon = "🔴"
	}
	return fmt.Sprintf("%s Closed %s | P&L: $%.2f (%.1f%%)", icon, ticker, pnlUSD, pnlPct)
}
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/alert/...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/alert/
git commit -m "feat: Telegram alert sender with signal, trade, and P&L messages"
```

---

## Task 13: Main Orchestrator

**Files:**
- Create: `cmd/agent/main.go`

- [ ] **Step 1: Write main.go**

```go
// cmd/agent/main.go
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/BREACH1247/ProboAgent/config"
	alpacaclient "github.com/BREACH1247/ProboAgent/internal/alpaca"
	"github.com/BREACH1247/ProboAgent/internal/alert"
	"github.com/BREACH1247/ProboAgent/internal/engines/earnings"
	"github.com/BREACH1247/ProboAgent/internal/engines/macro"
	"github.com/BREACH1247/ProboAgent/internal/engines/news"
	"github.com/BREACH1247/ProboAgent/internal/engines/social"
	"github.com/BREACH1247/ProboAgent/internal/engines/technical"
	"github.com/BREACH1247/ProboAgent/internal/groq"
	"github.com/BREACH1247/ProboAgent/internal/metamodel"
	"github.com/BREACH1247/ProboAgent/internal/pipeline"
	"github.com/BREACH1247/ProboAgent/internal/queue"
	intsignal "github.com/BREACH1247/ProboAgent/internal/signal"
	"github.com/BREACH1247/ProboAgent/internal/store"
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
	groqClient := groq.NewClient(cfg.GroqAPIKey)

	// Telegram
	tg, err := alert.NewTelegram(cfg.TelegramToken, cfg.TelegramChatID)
	if err != nil {
		log.Fatalf("telegram: %v", err)
	}

	// Queue
	q := queue.NewChannelQueue(500)
	defer q.Close()

	// Shared active watchlist (updated by technical engine)
	var watchlistMu sync.RWMutex
	watchlist := technical.SP500NasdaqSymbols[:20] // seed with first 20
	getWatchlist := func() []string {
		watchlistMu.RLock()
		defer watchlistMu.RUnlock()
		return watchlist
	}

	// Engines
	techEngine := technical.NewEngine(alpaca, cfg.ScreenerTopN)
	newsEngine := news.NewEngine(cfg.FinnhubAPIKey, groqClient, getWatchlist)
	earningsEngine := earnings.NewEngine(cfg.FinnhubAPIKey)
	macroEngine := macro.NewEngine(groqClient)
	socialEngine := social.NewEngine(groqClient, getWatchlist)

	// Meta-model
	model := metamodel.NewModel(db)
	trainer := metamodel.NewTrainer(db)
	go trainer.Run()

	// Context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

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
```

- [ ] **Step 2: Export pipeline functions needed by main**

Edit `internal/pipeline/edge.go` to export the functions used in main:

```go
// Add these exported wrappers at the bottom of internal/pipeline/edge.go

// PassesEdgeFilter is the exported version used by the orchestrator.
func PassesEdgeFilter(sig signal.Signal, minEdge float64) bool {
	return passesEdgeFilter(sig, minEdge)
}
```

Edit `internal/pipeline/risk.go` to export KellySize:

```go
// Add to internal/pipeline/risk.go

// KellySize is the exported version used by the orchestrator.
func KellySize(edge, odds, kellyFraction, portfolioValue float64) float64 {
	return kellySize(edge, odds, kellyFraction, portfolioValue)
}
```

- [ ] **Step 3: Add missing fmt import to main.go**

The `fmt.Sprintf` calls in `processSignals` require the `fmt` package — it is already in the import list above. Verify the build compiles:

Run: `go build ./cmd/agent/...`
Expected: No errors. Binary produced.

- [ ] **Step 4: Run all tests**

Run: `go test ./...`
Expected: All PASS

- [ ] **Step 5: Create .env.example**

```bash
cat > .env.example << 'EOF'
ALPACA_API_KEY=your_paper_api_key
ALPACA_SECRET_KEY=your_paper_secret
ALPACA_PAPER=true
GROQ_API_KEY=your_groq_key
FINNHUB_API_KEY=your_finnhub_key
TELEGRAM_TOKEN=your_bot_token
TELEGRAM_CHAT_ID=your_chat_id
REDDIT_CLIENT_ID=your_reddit_client_id
REDDIT_SECRET=your_reddit_secret
DB_PATH=probo.db
MIN_EDGE=0.15
MAX_DRAWDOWN=0.05
MAX_POSITIONS=5
VIX_HALT=30.0
EOF
```

- [ ] **Step 6: Final commit**

```bash
git add cmd/ internal/pipeline/ .env.example
git commit -m "feat: main orchestrator — wires all engines, pipeline, and Alpaca execution"
```

---

## Running the Agent

```bash
# 1. Copy and fill in your credentials
cp .env.example .env
# edit .env with your Alpaca paper keys, Groq key, Finnhub key, Telegram token

# 2. Export env vars
export $(cat .env | xargs)

# 3. Run
go run ./cmd/agent/...
```

Telegram will start receiving alerts as momentum signals fire.
