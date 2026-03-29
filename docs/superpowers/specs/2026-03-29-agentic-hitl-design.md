# Agentic Analyst + Human-in-the-Loop Design

**Date:** 2026-03-29
**Status:** Approved

## Overview

Evolve the trading agent from a fixed classification pipeline into a convergence-triggered analyst loop with human-in-the-loop (HITL) override via Telegram. The LLM gains multi-step reasoning at decision time. Humans can veto any trade within a 15-minute window; if no response, the agent's recommendation auto-executes.

## Goals

1. **Agentic reasoning** — when multiple engines agree on a ticker, a Groq 70b analyst agent investigates using tools before recommending a trade. The LLM drives the investigation, not a fixed pipeline.
2. **Human-in-the-loop** — every trade recommendation is sent to Telegram with YES/NO buttons. The human can cancel within 15 minutes. Silence = auto-execute.

## Non-Goals

- Replacing the existing engines or polling loop
- Rewriting signal flow, MetaModel, or risk checks
- Replacing `llama3.2:3b` for text classification (it stays for news/macro engines)

## Architecture

### Model Split

| Role | Model | Backend |
|------|-------|---------|
| Text classification (news, macro) | `llama3.2:3b` | Local Ollama (unchanged) |
| Analyst reasoning + tool use | `llama-3.3-70b-versatile` | Groq API |

### Full Signal Flow

```
Engines (unchanged)
  → Queue
  → processSignals()
      → calibrate → edge filter → 2-min buffer (all unchanged)
      → convergence check: ≥2 distinct engine sources agree on ticker?
            │ no  → discard (insufficient conviction)
            │ yes → spawn analyst goroutine (non-blocking)

Analyst goroutine (ADK Go + Groq 70b):
  ReAct loop:
    Turn 1: get_recent_news(ticker)
    Turn 2: check_earnings(ticker)
    Turn 3: get_macro_context()
    Turn N: final recommendation → Direction | Confidence | Thesis

  → Send Telegram approval message with [✅ YES] [❌ NO] inline buttons
  → Start 15-minute countdown

  On NO tap     → skip trade, log decision
  On YES tap    → proceed immediately to risk checks
  On timeout    → proceed to risk checks (agent recommendation stands)

  → Risk checks (VIX, drawdown, position limits, Kelly size)
  → Alpaca.PlaceBuyOrder()
  → Telegram trade alert
```

## New Components

### `internal/analyst/` package

**`agent.go`**
- Creates an ADK Go agent backed by Groq `llama-3.3-70b-versatile`
- Entry point: `Analyze(ctx, ticker, signals []signal.Signal) (Recommendation, error)`
- Runs the ReAct tool-calling loop until the model produces a final answer
- Returns: `Direction`, `Confidence float64`, `Thesis string`
- Fallback: if Groq fails, return the MetaModel recommendation directly with a note in the thesis

**`tools.go`**
Three tools available to the analyst LLM:

| Tool | Input | Output | Source |
|------|-------|--------|--------|
| `get_recent_news` | ticker string | last 5 headlines | Finnhub (reuse news engine logic) |
| `check_earnings` | ticker string | upcoming/recent earnings + surprise % | Finnhub (reuse earnings engine) |
| `get_macro_context` | none | latest macro signal + reasoning | last cached RSS poll result |

**`hitl.go`**
- `WaitForApproval(ctx, rec Recommendation, tg *alert.Telegram) bool`
- Sends thesis to Telegram with inline YES/NO keyboard
- Embeds a unique UUID in callback data to correlate responses
- Runs two concurrent channels: button tap listener + 15-min timer
- First to fire wins: NO → false, YES or timeout → true

### Changes to Existing Files

**`cmd/agent/main.go`**
- After 2-min buffer flush, add convergence check (~20 lines)
- If ≥2 sources agree: `go analyst.Run(ctx, ticker, signals, alpacaClient, tg)`
- If <2 sources: existing discard path unchanged

**`internal/alert/telegram.go`**
- Add `SendApprovalRequest(thesis string, callbackID string) error` — sends message with inline keyboard
- Add `ListenCallbacks(ctx) <-chan CallbackEvent` — polls `getUpdates` for button taps, filters by callback data prefix
- `CallbackEvent` carries: `CallbackID string`, `Approved bool`

**`config/config.go`**
- Add `GroqAPIKey string` — read from `GROQ_API_KEY` env var (analyst uses Groq, separate from Ollama)

**`.env.example`**
- Add `GROQ_API_KEY=` entry

## HITL Behaviour

| Event | Outcome |
|-------|---------|
| User taps YES within 15 min | Execute immediately |
| User taps NO within 15 min | Skip, log "user rejected" |
| 15 min elapses, no response | Auto-execute (agent recommendation stands) |
| Risk checks fail after YES/timeout | Block trade, send Telegram explanation |
| Agent restarts mid-wait | Pending approval lost, trade not executed (safe failure) |
| Two tickers trigger simultaneously | Independent goroutines, independent Telegram messages, independent timers |
| Stale callback (old message tapped) | Ignored — UUID not found in active approvals map |

## Telegram Message Format

```
📈 NVDA BUY | Confidence: 84%

NVDA shows strong earnings momentum with an upcoming catalyst in 2 days.
Fed held rates last session — macro is risk-on. Historical post-beat
average: +4%. Recommend BUY.

[✅ YES]   [❌ NO]

Auto-executes in 15 min if no response.
```

## Error Handling

| Failure | Behaviour |
|---------|-----------|
| Groq API down | Fallback to MetaModel rec, thesis = "Analyst unavailable — signal-based recommendation" |
| Ollama down | News/macro engines log error and skip that article (existing behaviour, unchanged) |
| Finnhub tool call fails | Analyst continues with available tool results, notes missing data in thesis |
| Telegram send fails | Log error, auto-execute after 15 min (safe default) |

## Testing

- `internal/analyst/tools_test.go` — unit tests per tool with mocked HTTP responses
- `internal/analyst/hitl_test.go` — YES path, NO path, timeout path using fake Telegram sender
- `internal/analyst/agent_test.go` — mock Groq response, verify thesis structure and recommendation parsing
- `cmd/agent/main_test.go` — convergence check logic (≥2 sources triggers analyst, 1 source does not)

## Dependencies

- `google.golang.org/adk` — ADK Go for ReAct agent loop and HITL primitives
- `GROQ_API_KEY` env var — Groq API key (already available from previous session)
- No new external services required
