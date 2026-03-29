# Agentic Analyst + HITL Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace auto-execution with a convergence-triggered Groq analyst agent that investigates a ticker via tools, then sends a Telegram YES/NO approval request before executing — auto-executing after 15 minutes if no response.

**Architecture:** When ≥2 engine sources agree on a ticker after the 2-minute buffer flush, a goroutine spawns an analyst agent. The agent runs a ReAct tool-calling loop via Groq's OpenAI-compatible API (`llama-3.3-70b-versatile`), gathering news/earnings/macro context, then produces a plain-English thesis. A HITL gate sends the thesis to Telegram with YES/NO buttons and waits up to 15 minutes; silence auto-executes.

**Tech Stack:** Go 1.24, Groq API (OpenAI-compatible tool calling), `go-telegram-bot-api/v5` inline keyboards, Finnhub API, existing Ollama classifier (unchanged).

> **Note on ADK Go:** After investigation, `google.golang.org/adk` v1.0.0 supports only Gemini/Apigee model backends and has no HITL implementation for Go. The ReAct loop and HITL gate are implemented natively (~350 lines total) using Groq's OpenAI-compatible function-calling API. This gives full control and zero extra dependencies.

---

## File Map

**New files:**
- `internal/analyst/groq.go` — HTTP types + `groqChat()` for Groq's OpenAI-compatible API
- `internal/analyst/agent.go` — `Agent`, `Recommendation`, ReAct loop, tool dispatch
- `internal/analyst/agent_test.go` — tests for `Analyze()` with mock chat function
- `internal/analyst/tools.go` — `fetchRecentNews`, `checkEarnings`, `getMacroContext` implementations
- `internal/analyst/tools_test.go` — tests for each tool using `httptest`
- `internal/analyst/hitl.go` — `TelegramApprover` interface + `WaitForApproval()`
- `internal/analyst/hitl_test.go` — YES/NO/timeout path tests
- `internal/engines/macro/cache.go` — thread-safe `Cache` for latest macro context string

**Modified files:**
- `config/config.go` — add `GroqAPIKey string`
- `.env.example` — add `GROQ_API_KEY=`
- `internal/engines/macro/poller.go` — write classified text to `Cache`
- `internal/alert/telegram.go` — add inline keyboard, callback router goroutine, `RegisterApproval`, `UnregisterApproval`, `SendApprovalRequest`
- `cmd/agent/main.go` — add convergence check, construct `analyst.Agent`, spawn analyst goroutines

---

## Task 1: Add GroqAPIKey to config

**Files:**
- Modify: `config/config.go`
- Modify: `.env.example`

- [ ] **Step 1: Write the failing test**

```go
// config/config_test.go  (new file — add to existing if it exists)
package config

import (
	"os"
	"testing"
)

func TestLoad_GroqAPIKey(t *testing.T) {
	os.Setenv("GROQ_API_KEY", "test-groq-key")
	defer os.Unsetenv("GROQ_API_KEY")
	cfg := Load()
	if cfg.GroqAPIKey != "test-groq-key" {
		t.Fatalf("expected GroqAPIKey=test-groq-key, got %q", cfg.GroqAPIKey)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd /Users/skidos/Coding/probo-agent
go test ./config/... -run TestLoad_GroqAPIKey -v
```

Expected: `FAIL` — `cfg.GroqAPIKey` field does not exist yet.

- [ ] **Step 3: Add GroqAPIKey to Config struct and Load()**

In `config/config.go`, add the field to the struct after `OllamaModel`:

```go
type Config struct {
	AlpacaAPIKey    string
	AlpacaSecretKey string
	AlpacaPaper     bool
	OllamaHost      string
	OllamaModel     string
	GroqAPIKey      string  // ← add this line
	FinnhubAPIKey   string
	TelegramToken   string
	TelegramChatID  int64
	DBPath          string

	MinEdge          float64
	MaxDrawdown      float64
	MaxPositions     int
	MaxPositionPct   float64
	KellyFraction    float64
	VIXHaltThreshold float64
	ScreenerTopN     int
}
```

In `Load()`, add after `OllamaModel` line:

```go
GroqAPIKey:       os.Getenv("GROQ_API_KEY"),
```

- [ ] **Step 4: Update .env.example**

Add after `FINNHUB_API_KEY` line:

```
GROQ_API_KEY=
```

- [ ] **Step 5: Run test to verify it passes**

```bash
go test ./config/... -run TestLoad_GroqAPIKey -v
```

Expected: `PASS`

- [ ] **Step 6: Commit**

```bash
git add config/config.go .env.example config/config_test.go
git commit -m "feat: add GroqAPIKey to config for analyst agent"
```

---

## Task 2: MacroCache — shared macro context for analyst

**Files:**
- Create: `internal/engines/macro/cache.go`
- Modify: `internal/engines/macro/poller.go`

- [ ] **Step 1: Write the failing test**

```go
// internal/engines/macro/cache_test.go
package macro

import "testing"

func TestCache_GetDefault(t *testing.T) {
	c := NewCache()
	if c.Get() != "No macro context available yet." {
		t.Fatalf("unexpected default: %q", c.Get())
	}
}

func TestCache_SetGet(t *testing.T) {
	c := NewCache()
	c.Set("Fed held rates, risk-on sentiment")
	if c.Get() != "Fed held rates, risk-on sentiment" {
		t.Fatalf("unexpected value: %q", c.Get())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
go test ./internal/engines/macro/... -run TestCache -v
```

Expected: `FAIL` — `NewCache` undefined.

- [ ] **Step 3: Create cache.go**

```go
// internal/engines/macro/cache.go
package macro

import "sync"

// Cache stores the most recent macro context string for the analyst agent.
type Cache struct {
	mu      sync.RWMutex
	summary string
}

func NewCache() *Cache { return &Cache{} }

func (c *Cache) Set(summary string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.summary = summary
}

func (c *Cache) Get() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.summary == "" {
		return "No macro context available yet."
	}
	return c.summary
}
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
go test ./internal/engines/macro/... -run TestCache -v
```

Expected: `PASS`

- [ ] **Step 5: Wire Cache into macro Engine**

In `internal/engines/macro/poller.go`, add `cache *Cache` to the `Engine` struct and update `NewEngine`:

```go
type Engine struct {
	groq   *groq.Client
	cache  *Cache         // ← add this field
}

func NewEngine(classifier llm.Classifier) *Engine {
	return &Engine{
		// existing fields...
		cache: NewCache(),
	}
}

// Add an exported getter so main.go can pass it to the analyst:
func (e *Engine) Cache() *Cache { return e.cache }
```

In the `poll` method of `poller.go`, after a successful Groq classify call, add a cache write. Find the block where `dir, conf, reason, err := e.groq.Classify(...)` is called and add immediately after `if err != nil { ... continue }`:

```go
e.cache.Set(fmt.Sprintf("Macro signal: %s (confidence %.2f) — %s", dir, conf, reason))
```

- [ ] **Step 6: Verify the project still compiles**

```bash
go build ./...
```

Expected: no errors.

- [ ] **Step 7: Commit**

```bash
git add internal/engines/macro/cache.go internal/engines/macro/cache_test.go internal/engines/macro/poller.go
git commit -m "feat: add MacroCache to macro engine for analyst context"
```

---

## Task 3: Telegram inline keyboard + callback router

**Files:**
- Modify: `internal/alert/telegram.go`

- [ ] **Step 1: Write the failing test**

```go
// internal/alert/telegram_test.go
package alert

import (
	"testing"
)

func TestCallbackRouter_RouteApprove(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	ch := make(chan bool, 1)
	r.pending["abc123"] = ch

	r.route("approve:abc123")

	select {
	case result := <-ch:
		if !result {
			t.Fatal("expected true for approve")
		}
	default:
		t.Fatal("no value sent to channel")
	}
}

func TestCallbackRouter_RouteReject(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	ch := make(chan bool, 1)
	r.pending["xyz789"] = ch

	r.route("reject:xyz789")

	select {
	case result := <-ch:
		if result {
			t.Fatal("expected false for reject")
		}
	default:
		t.Fatal("no value sent to channel")
	}
}

func TestCallbackRouter_RouteUnknownID(t *testing.T) {
	r := &callbackRouter{pending: make(map[string]chan bool)}
	// Should not panic when ID not found
	r.route("approve:nonexistent")
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
go test ./internal/alert/... -run TestCallbackRouter -v
```

Expected: `FAIL` — `callbackRouter` undefined.

- [ ] **Step 3: Add callback router, inline keyboard, and approval methods to telegram.go**

Replace the entire `internal/alert/telegram.go` with:

```go
package alert

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type callbackRouter struct {
	mu      sync.Mutex
	pending map[string]chan bool // callbackID → result channel
}

// route parses "approve:<id>" or "reject:<id>" and sends to the waiting channel.
func (r *callbackRouter) route(data string) {
	var approved bool
	var id string
	switch {
	case strings.HasPrefix(data, "approve:"):
		approved = true
		id = strings.TrimPrefix(data, "approve:")
	case strings.HasPrefix(data, "reject:"):
		approved = false
		id = strings.TrimPrefix(data, "reject:")
	default:
		return
	}
	r.mu.Lock()
	ch, ok := r.pending[id]
	if ok {
		ch <- approved
		delete(r.pending, id)
	}
	r.mu.Unlock()
}

type Telegram struct {
	bot    *tgbotapi.BotAPI
	chatID int64
	router *callbackRouter
}

func NewTelegram(ctx context.Context, token string, chatID int64) (*Telegram, error) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("telegram init: %w", err)
	}
	t := &Telegram{
		bot:    bot,
		chatID: chatID,
		router: &callbackRouter{pending: make(map[string]chan bool)},
	}
	go t.listenUpdates(ctx)
	return t, nil
}

// listenUpdates runs in the background and routes callback queries to pending approvals.
func (t *Telegram) listenUpdates(ctx context.Context) {
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := t.bot.GetUpdatesChan(u)
	for {
		select {
		case <-ctx.Done():
			t.bot.StopReceivingUpdates()
			return
		case update, ok := <-updates:
			if !ok {
				return
			}
			if update.CallbackQuery == nil {
				continue
			}
			// Acknowledge the button tap (removes the loading spinner in Telegram)
			t.bot.Request(tgbotapi.NewCallback(update.CallbackQuery.ID, ""))
			t.router.route(update.CallbackQuery.Data)
		}
	}
}

// RegisterApproval registers a pending approval and returns a channel that receives the result.
func (t *Telegram) RegisterApproval(id string) chan bool {
	ch := make(chan bool, 1)
	t.router.mu.Lock()
	t.router.pending[id] = ch
	t.router.mu.Unlock()
	return ch
}

// UnregisterApproval removes a pending approval (called on timeout or after receipt).
func (t *Telegram) UnregisterApproval(id string) {
	t.router.mu.Lock()
	delete(t.router.pending, id)
	t.router.mu.Unlock()
}

// SendApprovalRequest sends a message with YES/NO inline keyboard buttons.
func (t *Telegram) SendApprovalRequest(id, text string) error {
	msg := tgbotapi.NewMessage(t.chatID, text)
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("✅ YES", "approve:"+id),
			tgbotapi.NewInlineKeyboardButtonData("❌ NO", "reject:"+id),
		),
	)
	_, err := t.bot.Send(msg)
	return err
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

- [ ] **Step 4: Fix NewTelegram call in main.go** (it now requires a `context.Context` first arg)

In `cmd/agent/main.go`, find:
```go
tg, err := alert.NewTelegram(cfg.TelegramToken, cfg.TelegramChatID)
```
Replace with:
```go
tg, err := alert.NewTelegram(ctx, cfg.TelegramToken, cfg.TelegramChatID)
```

- [ ] **Step 5: Run tests**

```bash
go test ./internal/alert/... -run TestCallbackRouter -v
go build ./...
```

Expected: tests `PASS`, binary compiles.

- [ ] **Step 6: Commit**

```bash
git add internal/alert/telegram.go internal/alert/telegram_test.go cmd/agent/main.go
git commit -m "feat: add Telegram inline keyboard and callback router for HITL"
```

---

## Task 4: Analyst tools

**Files:**
- Create: `internal/analyst/tools.go`
- Create: `internal/analyst/tools_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// internal/analyst/tools_test.go
package analyst

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchRecentNews(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]interface{}{
			{"id": 1, "headline": "NVDA beats earnings", "summary": "Beat by 12%", "datetime": 1700000000},
			{"id": 2, "headline": "NVDA raises guidance", "summary": "FY2026 up 20%", "datetime": 1700000001},
		})
	}))
	defer srv.Close()

	result, err := fetchRecentNews(context.Background(), "testkey", "NVDA", srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "NVDA beats earnings") {
		t.Fatalf("expected headline in result, got: %s", result)
	}
	if !strings.Contains(result, "NVDA raises guidance") {
		t.Fatalf("expected second headline in result, got: %s", result)
	}
}

func TestCheckEarnings_Upcoming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]interface{}{
			"earningsCalendar": []map[string]interface{}{
				{"symbol": "NVDA", "date": "2026-04-15", "epsEstimate": 1.45, "epsActual": 0},
			},
		})
	}))
	defer srv.Close()

	result, err := checkEarnings(context.Background(), "testkey", "NVDA", srv.URL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "2026-04-15") {
		t.Fatalf("expected date in result, got: %s", result)
	}
}

func TestGetMacroContext(t *testing.T) {
	result := getMacroContext(func() string { return "Fed held rates, risk-on" })
	if result != "Fed held rates, risk-on" {
		t.Fatalf("unexpected result: %s", result)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
go test ./internal/analyst/... -run "TestFetchRecentNews|TestCheckEarnings|TestGetMacroContext" -v
```

Expected: `FAIL` — package `analyst` does not exist yet.

- [ ] **Step 3: Create tools.go**

```go
// internal/analyst/tools.go
package analyst

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// fetchRecentNews returns the 5 most recent headlines for ticker from Finnhub.
// baseURL is injectable for tests; pass "" to use the real Finnhub URL.
func fetchRecentNews(ctx context.Context, finnhubKey, ticker, baseURL string) (string, error) {
	if baseURL == "" {
		baseURL = "https://finnhub.io/api/v1/company-news"
	}
	from := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	to := time.Now().Format("2006-01-02")
	url := fmt.Sprintf("%s?symbol=%s&from=%s&to=%s&token=%s", baseURL, ticker, from, to, finnhubKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("finnhub news request: %w", err)
	}
	defer resp.Body.Close()

	var items []struct {
		Headline string `json:"headline"`
		Summary  string `json:"summary"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return "", fmt.Errorf("decode news: %w", err)
	}
	if len(items) == 0 {
		return fmt.Sprintf("No recent news found for %s.", ticker), nil
	}
	if len(items) > 5 {
		items = items[:5]
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Recent news for %s:\n", ticker)
	for i, item := range items {
		fmt.Fprintf(&sb, "%d. %s\n", i+1, item.Headline)
		if item.Summary != "" {
			fmt.Fprintf(&sb, "   %s\n", item.Summary)
		}
	}
	return sb.String(), nil
}

// checkEarnings returns upcoming or recent earnings information for ticker from Finnhub.
// baseURL is injectable for tests; pass "" to use the real Finnhub URL.
func checkEarnings(ctx context.Context, finnhubKey, ticker, baseURL string) (string, error) {
	if baseURL == "" {
		baseURL = "https://finnhub.io/api/v1/calendar/earnings"
	}
	from := time.Now().AddDate(0, 0, -7).Format("2006-01-02")
	to := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	url := fmt.Sprintf("%s?symbol=%s&from=%s&to=%s&token=%s", baseURL, ticker, from, to, finnhubKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("finnhub earnings request: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		EarningsCalendar []struct {
			Symbol      string  `json:"symbol"`
			Date        string  `json:"date"`
			EpsEstimate float64 `json:"epsEstimate"`
			EpsActual   float64 `json:"epsActual"`
		} `json:"earningsCalendar"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode earnings: %w", err)
	}
	if len(result.EarningsCalendar) == 0 {
		return fmt.Sprintf("No earnings events found for %s in the next 30 days.", ticker), nil
	}
	ev := result.EarningsCalendar[0]
	if ev.EpsActual != 0 {
		surprise := 0.0
		if ev.EpsEstimate != 0 {
			surprise = (ev.EpsActual - ev.EpsEstimate) / ev.EpsEstimate * 100
		}
		return fmt.Sprintf("Recent earnings for %s on %s: EPS actual $%.2f vs estimate $%.2f (%+.1f%% surprise).",
			ticker, ev.Date, ev.EpsActual, ev.EpsEstimate, surprise), nil
	}
	return fmt.Sprintf("Upcoming earnings for %s on %s (EPS estimate: $%.2f).",
		ticker, ev.Date, ev.EpsEstimate), nil
}

// getMacroContext returns the latest macro context from the macro engine's cache.
func getMacroContext(cache func() string) string {
	return cache()
}
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
go test ./internal/analyst/... -run "TestFetchRecentNews|TestCheckEarnings|TestGetMacroContext" -v
```

Expected: `PASS`

- [ ] **Step 5: Commit**

```bash
git add internal/analyst/tools.go internal/analyst/tools_test.go
git commit -m "feat: analyst tools — fetchRecentNews, checkEarnings, getMacroContext"
```

---

## Task 5: Groq tool-calling HTTP client

**Files:**
- Create: `internal/analyst/groq.go`

No separate test file for this task — `groqChat` is tested indirectly via agent tests in Task 6 using an injected mock.

- [ ] **Step 1: Create groq.go**

```go
// internal/analyst/groq.go
package analyst

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const groqChatURL = "https://api.groq.com/openai/v1/chat/completions"
const analystModel = "llama-3.3-70b-versatile"

type groqMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []groqToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type groqToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function groqFunctionCall `json:"function"`
}

type groqFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type groqTool struct {
	Type     string       `json:"type"`
	Function groqFunction `json:"function"`
}

type groqFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type groqRequest struct {
	Model    string        `json:"model"`
	Messages []groqMessage `json:"messages"`
	Tools    []groqTool    `json:"tools,omitempty"`
}

type groqResponse struct {
	Choices []struct {
		Message      groqMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
}

// chatFunc is the function signature for calling Groq; injectable for tests.
type chatFunc func(ctx context.Context, apiKey string, req groqRequest) (groqResponse, error)

// groqChat is the real implementation that calls the Groq API.
func groqChat(ctx context.Context, apiKey string, req groqRequest) (groqResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return groqResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, groqChatURL, bytes.NewReader(body))
	if err != nil {
		return groqResponse{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return groqResponse{}, fmt.Errorf("groq request: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return groqResponse{}, fmt.Errorf("groq HTTP %d: %s", resp.StatusCode, string(raw))
	}
	var gr groqResponse
	if err := json.Unmarshal(raw, &gr); err != nil {
		return groqResponse{}, fmt.Errorf("decode groq response: %w", err)
	}
	return gr, nil
}
```

- [ ] **Step 2: Verify it compiles**

```bash
go build ./internal/analyst/...
```

Expected: compiles with no errors.

- [ ] **Step 3: Commit**

```bash
git add internal/analyst/groq.go
git commit -m "feat: Groq OpenAI-compatible HTTP client for analyst tool-calling"
```

---

## Task 6: ReAct agent loop

**Files:**
- Create: `internal/analyst/agent.go`
- Create: `internal/analyst/agent_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// internal/analyst/agent_test.go
package analyst

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

// mockChat returns a pre-scripted sequence of responses.
func mockChatSequence(responses []groqResponse) chatFunc {
	i := 0
	return func(ctx context.Context, apiKey string, req groqRequest) (groqResponse, error) {
		if i >= len(responses) {
			return groqResponse{}, nil
		}
		resp := responses[i]
		i++
		return resp, nil
	}
}

func toolCallResponse(toolName, args string) groqResponse {
	return groqResponse{
		Choices: []struct {
			Message      groqMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		}{{
			Message: groqMessage{
				Role: "assistant",
				ToolCalls: []groqToolCall{{
					ID:   "call_001",
					Type: "function",
					Function: groqFunctionCall{Name: toolName, Arguments: args},
				}},
			},
			FinishReason: "tool_calls",
		}},
	}
}

func finalResponse(content string) groqResponse {
	return groqResponse{
		Choices: []struct {
			Message      groqMessage `json:"message"`
			FinishReason string      `json:"finish_reason"`
		}{{
			Message:      groqMessage{Role: "assistant", Content: content},
			FinishReason: "stop",
		}},
	}
}

func TestAgent_Analyze_DirectFinalAnswer(t *testing.T) {
	a := New("key", "finnkey", func() string { return "risk-on macro" })
	a.chat = mockChatSequence([]groqResponse{
		finalResponse("BUY|0.82|NVDA earnings momentum is strong with supportive macro."),
	})

	sigs := []signal.Signal{{Source: signal.SourceNews, Direction: signal.BUY, RawConfidence: 0.8}}
	rec, err := a.Analyze(context.Background(), "NVDA", sigs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Direction != signal.BUY {
		t.Fatalf("expected BUY, got %s", rec.Direction)
	}
	if rec.Confidence != 0.82 {
		t.Fatalf("expected confidence 0.82, got %f", rec.Confidence)
	}
	if rec.Thesis == "" {
		t.Fatal("expected non-empty thesis")
	}
}

func TestAgent_Analyze_WithToolCall(t *testing.T) {
	a := New("key", "finnkey", func() string { return "risk-on" })
	tickerArg, _ := json.Marshal(map[string]string{"ticker": "AAPL"})
	a.chat = mockChatSequence([]groqResponse{
		toolCallResponse("get_macro_context", "{}"),
		finalResponse("HOLD|0.55|Macro is neutral, insufficient conviction for AAPL."),
	})

	sigs := []signal.Signal{{Source: signal.SourceTechnical, Direction: signal.BUY, RawConfidence: 0.6}}
	_ = tickerArg
	rec, err := a.Analyze(context.Background(), "AAPL", sigs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Direction != signal.HOLD {
		t.Fatalf("expected HOLD, got %s", rec.Direction)
	}
}

func TestParseRecommendation(t *testing.T) {
	tests := []struct {
		input   string
		dir     signal.Direction
		conf    float64
		wantErr bool
	}{
		{"BUY|0.82|Strong momentum", signal.BUY, 0.82, false},
		{"SELL|0.70|Bearish macro", signal.SELL, 0.70, false},
		{"HOLD|0.51|Insufficient conviction", signal.HOLD, 0.51, false},
		{"INVALID", "", 0, true},
	}
	for _, tt := range tests {
		rec, err := parseRecommendation(tt.input)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("expected error for input %q", tt.input)
			}
			continue
		}
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", tt.input, err)
		}
		if rec.Direction != tt.dir {
			t.Fatalf("input %q: expected dir %s got %s", tt.input, tt.dir, rec.Direction)
		}
		if rec.Confidence != tt.conf {
			t.Fatalf("input %q: expected conf %f got %f", tt.input, tt.conf, rec.Confidence)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

```bash
go test ./internal/analyst/... -run "TestAgent|TestParseRecommendation" -v
```

Expected: `FAIL` — `New`, `Agent.chat`, `Analyze`, `parseRecommendation` not defined.

- [ ] **Step 3: Create agent.go**

```go
// internal/analyst/agent.go
package analyst

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

// Recommendation is the analyst's final trade decision.
type Recommendation struct {
	Direction  signal.Direction
	Confidence float64
	Thesis     string
}

// Agent runs the Groq ReAct loop to produce a Recommendation for a ticker.
type Agent struct {
	groqKey    string
	finnhubKey string
	macroCache func() string
	chat       chatFunc // real=groqChat; override in tests
}

// New returns an Agent wired to the real Groq API.
func New(groqKey, finnhubKey string, macroCache func() string) *Agent {
	return &Agent{
		groqKey:    groqKey,
		finnhubKey: finnhubKey,
		macroCache: macroCache,
		chat:       groqChat,
	}
}

var analystTools = []groqTool{
	{
		Type: "function",
		Function: groqFunction{
			Name:        "get_recent_news",
			Description: "Fetch the 5 most recent news headlines for a stock ticker",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"ticker":{"type":"string","description":"Stock ticker symbol e.g. NVDA"}},"required":["ticker"]}`),
		},
	},
	{
		Type: "function",
		Function: groqFunction{
			Name:        "check_earnings",
			Description: "Check upcoming or recent earnings events for a ticker, including EPS surprise",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"ticker":{"type":"string","description":"Stock ticker symbol"}},"required":["ticker"]}`),
		},
	},
	{
		Type: "function",
		Function: groqFunction{
			Name:        "get_macro_context",
			Description: "Get current macro market context based on recent Fed and market news",
			Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
		},
	},
}

const systemPrompt = `You are a professional stock trading analyst. Use the available tools to gather market intelligence.
Investigate the given ticker, then give your final recommendation as exactly one line:
DIRECTION|CONFIDENCE|THESIS
DIRECTION must be BUY, SELL, or HOLD. CONFIDENCE is 0.0–1.0. THESIS is 1–2 sentences of plain English reasoning.`

// Analyze runs the ReAct loop: tool calls → final recommendation.
func (a *Agent) Analyze(ctx context.Context, ticker string, signals []signal.Signal) (Recommendation, error) {
	messages := []groqMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: fmt.Sprintf(
			"Analyze %s. Engine signals: %s. Use tools to investigate, then give your recommendation.",
			ticker, summarizeSignals(signals),
		)},
	}

	for turn := 0; turn < 8; turn++ {
		resp, err := a.chat(ctx, a.groqKey, groqRequest{
			Model:    analystModel,
			Messages: messages,
			Tools:    analystTools,
		})
		if err != nil {
			return Recommendation{}, fmt.Errorf("groq turn %d: %w", turn, err)
		}
		if len(resp.Choices) == 0 {
			return Recommendation{}, fmt.Errorf("empty groq response at turn %d", turn)
		}

		choice := resp.Choices[0]
		messages = append(messages, choice.Message)

		switch choice.FinishReason {
		case "stop":
			return parseRecommendation(choice.Message.Content)
		case "tool_calls":
			for _, tc := range choice.Message.ToolCalls {
				result, toolErr := a.executeTool(ctx, tc.Function.Name, tc.Function.Arguments, ticker)
				if toolErr != nil {
					result = fmt.Sprintf("tool error: %v", toolErr)
				}
				messages = append(messages, groqMessage{
					Role:       "tool",
					Content:    result,
					ToolCallID: tc.ID,
				})
			}
		default:
			return Recommendation{}, fmt.Errorf("unexpected finish_reason %q at turn %d", choice.FinishReason, turn)
		}
	}
	return Recommendation{}, fmt.Errorf("analyst did not converge within 8 turns")
}

func (a *Agent) executeTool(ctx context.Context, name, args, defaultTicker string) (string, error) {
	switch name {
	case "get_recent_news":
		var p struct{ Ticker string }
		if err := json.Unmarshal([]byte(args), &p); err != nil || p.Ticker == "" {
			p.Ticker = defaultTicker
		}
		return fetchRecentNews(ctx, a.finnhubKey, p.Ticker, "")
	case "check_earnings":
		var p struct{ Ticker string }
		if err := json.Unmarshal([]byte(args), &p); err != nil || p.Ticker == "" {
			p.Ticker = defaultTicker
		}
		return checkEarnings(ctx, a.finnhubKey, p.Ticker, "")
	case "get_macro_context":
		return getMacroContext(a.macroCache), nil
	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
}

func summarizeSignals(signals []signal.Signal) string {
	parts := make([]string, 0, len(signals))
	for _, s := range signals {
		parts = append(parts, fmt.Sprintf("%s(%s:%.2f)", s.Source, s.Direction, s.RawConfidence))
	}
	return strings.Join(parts, ", ")
}

func parseRecommendation(content string) (Recommendation, error) {
	content = strings.TrimSpace(content)
	parts := strings.SplitN(content, "|", 3)
	if len(parts) != 3 {
		return Recommendation{}, fmt.Errorf("unexpected recommendation format: %q", content)
	}
	conf, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return Recommendation{}, fmt.Errorf("parse confidence: %w", err)
	}
	return Recommendation{
		Direction:  signal.Direction(strings.TrimSpace(parts[0])),
		Confidence: conf,
		Thesis:     strings.TrimSpace(parts[2]),
	}, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
go test ./internal/analyst/... -run "TestAgent|TestParseRecommendation" -v
```

Expected: `PASS`

- [ ] **Step 5: Commit**

```bash
git add internal/analyst/agent.go internal/analyst/agent_test.go
git commit -m "feat: ReAct analyst agent loop with Groq tool-calling"
```

---

## Task 7: HITL gate

**Files:**
- Create: `internal/analyst/hitl.go`
- Create: `internal/analyst/hitl_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// internal/analyst/hitl_test.go
package analyst

import (
	"context"
	"testing"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

// fakeTelegram implements TelegramApprover for tests.
type fakeTelegram struct {
	sentTexts []string
	respCh    chan bool
}

func (f *fakeTelegram) RegisterApproval(id string) chan bool   { return f.respCh }
func (f *fakeTelegram) UnregisterApproval(id string)          {}
func (f *fakeTelegram) SendApprovalRequest(id, text string) error {
	f.sentTexts = append(f.sentTexts, text)
	return nil
}

func newFakeTG() *fakeTelegram {
	return &fakeTelegram{respCh: make(chan bool, 1)}
}

func TestWaitForApproval_YesTap(t *testing.T) {
	tg := newFakeTG()
	rec := Recommendation{Direction: signal.BUY, Confidence: 0.82, Thesis: "Strong momentum"}

	go func() { tg.respCh <- true }()

	result := WaitForApproval(context.Background(), tg, "NVDA", rec)
	if !result {
		t.Fatal("expected true (YES tap)")
	}
	if len(tg.sentTexts) == 0 {
		t.Fatal("expected approval message to be sent")
	}
}

func TestWaitForApproval_NoTap(t *testing.T) {
	tg := newFakeTG()
	rec := Recommendation{Direction: signal.BUY, Confidence: 0.82, Thesis: "Strong momentum"}

	go func() { tg.respCh <- false }()

	result := WaitForApproval(context.Background(), tg, "NVDA", rec)
	if result {
		t.Fatal("expected false (NO tap)")
	}
}

func TestWaitForApproval_Timeout(t *testing.T) {
	tg := newFakeTG()
	rec := Recommendation{Direction: signal.HOLD, Confidence: 0.6, Thesis: "Neutral"}

	// Override timeout for test speed — we do this by passing a context that cancels
	// and checking that a very short timeout returns true (auto-execute).
	// We use a custom approvalTimeout in the test by injecting duration.
	result := waitForApprovalWithTimeout(context.Background(), tg, "AAPL", rec, 50*time.Millisecond)
	if !result {
		t.Fatal("expected true (timeout = auto-execute)")
	}
}

func TestWaitForApproval_ContextCancel(t *testing.T) {
	tg := newFakeTG()
	rec := Recommendation{Direction: signal.BUY, Confidence: 0.75, Thesis: "Bullish"}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { cancel() }()

	result := waitForApprovalWithTimeout(ctx, tg, "MSFT", rec, 5*time.Second)
	if result {
		t.Fatal("expected false on context cancel")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

```bash
go test ./internal/analyst/... -run "TestWaitForApproval" -v
```

Expected: `FAIL` — `WaitForApproval`, `waitForApprovalWithTimeout`, `TelegramApprover` undefined.

- [ ] **Step 3: Create hitl.go**

```go
// internal/analyst/hitl.go
package analyst

import (
	"context"
	"fmt"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/google/uuid"
)

const approvalTimeout = 15 * time.Minute

// TelegramApprover is the subset of *alert.Telegram required by WaitForApproval.
type TelegramApprover interface {
	RegisterApproval(id string) chan bool
	UnregisterApproval(id string)
	SendApprovalRequest(id, text string) error
}

// WaitForApproval sends a Telegram approval request and waits up to 15 minutes.
// Returns true if the trade should execute (YES tap or timeout), false if user tapped NO.
func WaitForApproval(ctx context.Context, tg TelegramApprover, ticker string, rec Recommendation) bool {
	return waitForApprovalWithTimeout(ctx, tg, ticker, rec, approvalTimeout)
}

// waitForApprovalWithTimeout is the internal implementation with an injectable timeout (for tests).
func waitForApprovalWithTimeout(ctx context.Context, tg TelegramApprover, ticker string, rec Recommendation, timeout time.Duration) bool {
	id := uuid.New().String()

	icon := "📈"
	if rec.Direction == signal.SELL {
		icon = "📉"
	} else if rec.Direction == signal.HOLD {
		icon = "⏸"
	}
	text := fmt.Sprintf(
		"%s %s %s | Confidence: %.0f%%\n\n%s\n\nAuto-executes in 15 min if no response.",
		icon, ticker, rec.Direction, rec.Confidence*100, rec.Thesis,
	)

	ch := tg.RegisterApproval(id)
	defer tg.UnregisterApproval(id)

	if err := tg.SendApprovalRequest(id, text); err != nil {
		// If Telegram send fails, auto-execute (agent recommendation stands)
		return true
	}

	select {
	case <-ctx.Done():
		return false
	case approved := <-ch:
		return approved // true = YES, false = NO
	case <-time.After(timeout):
		return true // timeout = auto-execute
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
go test ./internal/analyst/... -run "TestWaitForApproval" -v
```

Expected: `PASS`

- [ ] **Step 5: Commit**

```bash
git add internal/analyst/hitl.go internal/analyst/hitl_test.go
git commit -m "feat: HITL approval gate — Telegram YES/NO with 15-min auto-execute"
```

---

## Task 8: Wire convergence check + analyst into main.go

**Files:**
- Modify: `cmd/agent/main.go`

- [ ] **Step 1: Write the failing test**

```go
// cmd/agent/main_test.go
package main

import (
	"testing"

	intsignal "github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestCountSources(t *testing.T) {
	signals := []intsignal.Signal{
		{Source: intsignal.SourceNews},
		{Source: intsignal.SourceNews},      // duplicate — still only 1 unique source
		{Source: intsignal.SourceEarnings},  // second unique source
	}
	if countSources(signals) != 2 {
		t.Fatalf("expected 2 unique sources, got %d", countSources(signals))
	}
}

func TestCountSources_Single(t *testing.T) {
	signals := []intsignal.Signal{
		{Source: intsignal.SourceTechnical},
	}
	if countSources(signals) != 1 {
		t.Fatalf("expected 1 unique source, got %d", countSources(signals))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
go test ./cmd/agent/... -run TestCountSources -v
```

Expected: `FAIL` — `countSources` undefined.

- [ ] **Step 3: Update main.go**

Replace the entire `cmd/agent/main.go` with the following (the key changes are: construct `analystAgent`, update `processSignals` signature, add `countSources`, add convergence check + analyst goroutine in the flush block):

```go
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
)

func main() {
	cfg := config.Load()

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer db.Close()

	alpaca := alpacaclient.NewClient(cfg.AlpacaAPIKey, cfg.AlpacaSecretKey, cfg.AlpacaPaper)
	llmClassifier, err := llmwire.NewClassifier(cfg)
	if err != nil {
		log.Fatalf("llm: %v", err)
	}

	// Context for graceful shutdown — created before Telegram so the callback
	// listener goroutine can be cancelled on shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tg, err := alert.NewTelegram(ctx, cfg.TelegramToken, cfg.TelegramChatID)
	if err != nil {
		log.Fatalf("telegram: %v", err)
	}

	q := queue.NewChannelQueue(500)
	defer q.Close()

	var watchlistMu sync.RWMutex
	watchlist := technical.SP500NasdaqSymbols[:10]
	getWatchlist := func() []string {
		watchlistMu.RLock()
		defer watchlistMu.RUnlock()
		return watchlist
	}

	// Macro engine — cache exposed for analyst tool
	macroEngine := macro.NewEngine(llmClassifier)
	macroCache := macroEngine.Cache()

	// Analyst agent (Groq 70b for reasoning; Ollama 3b unchanged for classification)
	analystAgent := analyst.New(cfg.GroqAPIKey, cfg.FinnhubAPIKey, macroCache.Get)

	techEngine := technical.NewEngine(alpaca, cfg.ScreenerTopN)
	newsEngine := news.NewEngine(cfg.FinnhubAPIKey, llmClassifier, getWatchlist)
	earningsEngine := earnings.NewEngine(cfg.FinnhubAPIKey)
	socialEngine := social.NewEngine(llmClassifier, getWatchlist)

	model := metamodel.NewModel(db)
	trainer := metamodel.NewTrainer(db)
	go trainer.Run()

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

	go processSignals(ctx, q, db, alpaca, model, tg, analystAgent, cfg)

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
	analystAgent *analyst.Agent,
	cfg *config.Config,
) {
	pending := make(map[string][]intsignal.Signal)
	flush := time.NewTicker(2 * time.Minute)
	defer flush.Stop()
	sigCh := q.Subscribe()

	for {
		select {
		case <-ctx.Done():
			return

		case sig := <-sigCh:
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

				// Require ≥2 distinct engine sources before triggering analyst
				if countSources(signals) < 2 {
					log.Printf("skipping %s: only %d source(s), need ≥2", ticker, countSources(signals))
					continue
				}

				// Snapshot for goroutine closure
				tickerCopy := ticker
				signalsCopy := make([]intsignal.Signal, len(signals))
				copy(signalsCopy, signals)

				go runAnalystAndExecute(ctx, tickerCopy, signalsCopy, db, alpaca, model, tg, analystAgent, cfg)
			}
		}
	}
}

// runAnalystAndExecute runs the analyst ReAct loop, HITL gate, risk checks, and execution.
func runAnalystAndExecute(
	ctx context.Context,
	ticker string,
	signals []intsignal.Signal,
	db *store.DB,
	alpaca *alpacaclient.Client,
	model *metamodel.Model,
	tg *alert.Telegram,
	analystAgent *analyst.Agent,
	cfg *config.Config,
) {
	// MetaModel as fallback if analyst fails
	metaProb, _ := model.Combine(signals)

	rec, err := analystAgent.Analyze(ctx, ticker, signals)
	if err != nil {
		log.Printf("analyst %s: %v — using meta-model fallback", ticker, err)
		rec = analyst.Recommendation{
			Direction:  majorityDirection(signals),
			Confidence: metaProb,
			Thesis:     fmt.Sprintf("Analyst unavailable. Meta-model confidence: %.0f%%.", metaProb*100),
		}
	}

	execute := analyst.WaitForApproval(ctx, tg, ticker, rec)
	if !execute {
		log.Printf("analyst %s: trade rejected by user", ticker)
		return
	}

	edge := rec.Confidence - 0.50
	if edge < cfg.MinEdge {
		log.Printf("analyst %s: edge %.2f below minimum %.2f", ticker, edge, cfg.MinEdge)
		return
	}

	// Risk checks
	vix, _ := alpaca.VIX()
	if vix > cfg.VIXHaltThreshold {
		tg.RiskHalt(fmt.Sprintf("VIX=%.1f > %.1f", vix, cfg.VIXHaltThreshold))
		return
	}
	drawdown, _ := alpaca.DailyPnLPct()
	if drawdown < -cfg.MaxDrawdown {
		tg.RiskHalt(fmt.Sprintf("daily drawdown %.1f%% exceeded", drawdown*100))
		return
	}
	openPositions, _ := alpaca.OpenPositionCount()
	if openPositions >= cfg.MaxPositions {
		return
	}
	positionPct, _ := alpaca.PositionSizePct(ticker)
	if positionPct >= cfg.MaxPositionPct {
		return
	}

	// Kelly sizing
	portfolioValue, _ := alpaca.PortfolioValue()
	size := pipeline.KellySize(edge, 1.0, cfg.KellyFraction, portfolioValue)
	if size < 1.0 {
		return
	}

	if rec.Direction == intsignal.BUY {
		order, err := alpaca.PlaceBuyOrder(ticker, size)
		if err != nil {
			log.Printf("buy order %s: %v", ticker, err)
			return
		}
		price, _ := alpaca.GetLatestPrice(ticker)
		tg.Trade(ticker, "BUY", size, price)
		log.Printf("bought %s order=%s", ticker, order.ID)
	}

	for _, sig := range signals {
		sig.MetaProb = metaProb
		sig.KellySize = size
		_ = db.InsertSignal(sig)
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
```

- [ ] **Step 4: Run tests to verify they pass**

```bash
go test ./cmd/agent/... -run TestCountSources -v
```

Expected: `PASS`

- [ ] **Step 5: Verify full build**

```bash
go build ./...
```

Expected: compiles with no errors.

- [ ] **Step 6: Run all tests**

```bash
go test ./... 2>&1
```

Expected: all packages pass.

- [ ] **Step 7: Commit**

```bash
git add cmd/agent/main.go cmd/agent/main_test.go
git commit -m "feat: wire analyst agent + HITL into processSignals with convergence check"
```

---

## Task 9: Smoke test the full flow

- [ ] **Step 1: Kill any running agent processes**

```bash
pkill -f "cmd/agent" 2>/dev/null; sleep 1; echo "clean"
```

- [ ] **Step 2: Start the agent with logging**

```bash
set -a && source .env && set +a
go run ./cmd/agent/... > /tmp/probo-agent.log 2>&1 &
echo "PID=$!"
```

- [ ] **Step 3: Verify clean startup**

```bash
sleep 20 && cat /tmp/probo-agent.log
```

Expected output (no fatal errors):
```
2026/... social: engine disabled (no free public API available)
```
No `exit status 1` lines.

- [ ] **Step 4: Verify Telegram bot is reachable**

```bash
source .env
curl -s "https://api.telegram.org/bot${TELEGRAM_TOKEN}/getMe" | python3 -m json.tool | grep username
```

Expected: `"username": "Alpaca47Bot"`

- [ ] **Step 5: Commit smoke test confirmation**

```bash
# No code changes — just a final commit noting the feature is live
git commit --allow-empty -m "feat: agentic analyst + HITL complete and smoke-tested"
```
