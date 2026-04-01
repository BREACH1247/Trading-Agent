# Alpaca Agent

Multi-source trading **signal orchestration** for [Alpaca](https://alpaca.markets/): several engines ingest market and text data, a local **LLM** classifies macro/news sentiment, signals are **aggregated** with a learned meta-model, and—when enabled—an **agentic** layer runs: a **Gemini** trading analyst built with [Google ADK](https://google.github.io/adk-docs/) (ReAct-style tool use) plus **human-in-the-loop (HITL)** approval on **Telegram** before orders go live.

> **Disclaimer:** This is experimental software for research and education. It is not financial advice. Use **paper trading** (`ALPACA_PAPER=true`) until you fully understand behavior, costs, and risks.

---

## Table of contents

- [High-level architecture](#high-level-architecture)
- [Runtime data flow](#runtime-data-flow)
- [Components](#components)
- [LLM roles: Ollama vs Gemini](#llm-roles-ollama-vs-gemini)
- [Agentic analyst system](#agentic-analyst-system)
- [Configuration](#configuration)
- [Prerequisites](#prerequisites)
- [Quick start](#quick-start)
- [Docker](#docker)
- [Testing](#testing)
- [Repository layout](#repository-layout)

---

## High-level architecture

```mermaid
flowchart TB
  subgraph Engines["Signal engines"]
    TE[Technical screener]
    NE[News + Ollama classify]
    EE[Earnings calendar]
    ME[Macro RSS + Ollama classify]
    SE[Social — disabled]
  end

  subgraph Infra["Core infrastructure"]
    Q[(Channel queue)]
    ORCH[Signal processor]
    MM[Meta-model combine]
    DB[(SQLite store)]
    AP[Alpaca API]
    TG[Telegram bot]
  end

  subgraph AnalystPath["Optional analyst path"]
    GEM[Gemini 2.0 Flash ADK]
    HITL[HITL YES / NO]
  end

  TE --> Q
  NE --> Q
  EE --> Q
  ME --> Q
  SE -.-> Q

  Q --> ORCH
  ORCH --> MM
  MM --> DB
  ORCH --> GEM
  GEM --> HITL
  HITL --> TG
  ORCH --> AP
  HITL --> AP
```

- **Engines** run concurrently; each publishes `signal.Signal` values to a bounded in-process queue.
- The **processor** applies per-engine accuracy calibration, edge filters, and **batches by ticker** until a periodic flush (default **7 minutes**).
- On flush, a **meta-model** turns the batch into a single **meta probability**; if edge and policy checks pass, the app either uses the **legacy auto path** or the **analyst + HITL** path (when enabled).

---

## Runtime data flow

1. **Ingest:** Each engine produces signals with `Source`, `Ticker`, `Direction` (BUY / SELL / HOLD), `RawConfidence`, and reasoning text.
2. **Calibrate:** `RawConfidence` is scaled by historical engine accuracy from SQLite (default **0.5** if unknown).
3. **Edge filter:** Signals must exceed `MIN_EDGE` (magnitude of calibrated probability vs 0.5, including strong SELLs).
4. **Buffer:** Passing signals accumulate in `pending[ticker]` until the flush tick.
5. **Combine:** `metamodel.Combine` weights signals by stored meta-weights (derived from engine accuracy).
6. **Convergence (analyst mode):** At least **two distinct `Source` values** must agree on the majority direction before invoking the analyst.
7. **Analyst:** Gemini runs a ReAct loop with tools: recent news, earnings context, macro snapshot (from macro engine cache).
8. **HITL:** Telegram sends an inline **YES / NO** approval; **NO** aborts; timeout **auto-proceeds** (fail-open by design if send fails).
9. **Risk & sizing:** VIX halt, drawdown, max positions, max position %; **fractional Kelly** sizing capped at **20%** of portfolio per trade.
10. **Execution:** Alpaca market orders (BUY sized; SELL closes position); signals persisted to the DB for training feedback.

---

## Components

| Layer | Package / area | Responsibility |
|--------|----------------|----------------|
| Entry | `cmd/agent` | `godotenv`, wiring, graceful shutdown, `processSignals` |
| Config | `config` | Environment-based settings; fatal if analyst enabled without `GEMINI_API_KEY` |
| Markets | `internal/alpaca` | Orders, quotes, VIX, PnL, position metrics |
| Classification | `internal/ollama`, `internal/llm`, `internal/llmwire` | Ollama HTTP API → `llm.Classifier` for news/macro text |
| Engines | `internal/engines/*` | Technical, news, earnings, macro, social |
| Queue | `internal/queue` | Buffered publish-subscribe between engines and processor |
| Pipeline | `internal/pipeline` | Edge rules, Kelly sizing |
| Aggregation | `internal/metamodel` | Weighted combination + background trainer |
| Analyst | `internal/analyst` | ADK agent, tools, convergence, HITL, recommendation parsing |
| Alerts | `internal/alert` | Telegram notifications and approval callbacks |
| Persistence | `internal/store` | SQLite: signals, accuracies, meta-weights |

### Engines (detail)

- **Technical:** Screens universes via Alpaca; feeds watchlist seed (top-N configurable).
- **News:** Finnhub headlines for watchlist names; Ollama classifies text → BUY / SELL / HOLD + confidence.
- **Earnings:** Finnhub calendar / surprise-style context; emits directional signals without LLM.
- **Macro:** Polls RSS feeds (e.g. WSJ markets, Fed press, EE Times); keyword → sector tickers; Ollama classifies; maintains an in-memory **macro cache** for the analyst tool `get_macro_context`.
- **Social:** **Disabled at runtime** (StockTwits public API blocked / auth); goroutine exits on shutdown only. Code remains for future integration.

---

## LLM roles: Ollama vs Gemini

| Role | Stack | Used for |
|------|--------|----------|
| **Fast classifier** | Ollama (`OLLAMA_HOST`, `OLLAMA_MODEL`) | High-volume **news** and **macro** text classification |
| **Reasoning analyst** | Google **Gemini 2.0 Flash** via **ADK** (`GEMINI_API_KEY`) | Tool use, synthesis, structured `BUY\|SELL\|HOLD\|…` output when `ANALYST_ENABLED=true` |

Keeping classifiers local reduces cost and latency for every headline; Gemini is reserved for the heavier, tool-using decision step after convergence.

---

## Agentic analyst system

When `ANALYST_ENABLED=true`, the stack is not only “LLM classification + rules”: it adds a **goal-directed agent** that **plans**, **invokes tools**, **reads tool results**, and **outputs a structured trade recommendation**—then pauses for **human approval** before execution.

| Idea | How this repo implements it |
|------|-----------------------------|
| **Agent runtime** | [ADK](https://google.github.io/adk-docs/) `llmagent` + `runner` with `gemini-2.0-flash`, one fresh session per `Analyze` call (no cross-talk between concurrent tickers). |
| **Tool use (ReAct loop)** | The model can call **function tools** in a loop until it produces a final answer—mirroring ReAct (*reason → act → observe*). |
| **Tools exposed to the model** | `get_recent_news` (Finnhub headlines), `check_earnings` (Finnhub earnings context), `get_macro_context` (latest macro summary from the macro engine’s in-memory cache—not a second RSS fetch). |
| **Grounding vs “vibes”** | Tool returns are plain text injected back into the agent context, so the recommendation is tied to fetched data, not only the initial engine votes. |
| **Structured output** | The system prompt requires a single line: `DIRECTION\|CONFIDENCE\|THESIS` (BUY / SELL / HOLD, 0.0–1.0, short rationale). `internal/analyst` parses that into a `Recommendation`. |
| **Safety / governance (HITL)** | After a non-HOLD recommendation, **Telegram** shows **YES / NO** inline buttons. **NO** cancels the run; if the user never answers, the design **auto-proceeds** after `ANALYST_APPROVAL_TIMEOUT_MINUTES` (and send failures fail-open to the risk-check path—see `WaitForApproval`). |
| **Gate before the agent** | **Source convergence** (≥2 distinct engine `Source` values aligned with the majority direction) must pass *before* the agent runs, so the agent refines an already multi-sourced hypothesis instead of chasing a single noisy engine. |

**How it fits the overall system:** The deterministic pipeline (engines → queue → calibration → meta-model → edge) narrows *when* to consider a trade; the **agentic analyst** adds *contextual reasoning and tool-backed narrative*; **HITL** adds a *human veto* before capital is committed.

```mermaid
sequenceDiagram
  participant Orch as Orchestrator
  participant MM as Meta-model
  participant Ag as Gemini ADK agent
  participant T as Tools (Finnhub + macro cache)
  participant TG as Telegram HITL
  participant AP as Alpaca

  Orch->>MM: Combine signals (flush)
  Orch->>Orch: Convergence ≥2 sources?
  Orch->>Ag: Analyze(ticker, engine summary)
  loop ReAct
    Ag->>T: get_recent_news / check_earnings / get_macro_context
    T-->>Ag: Tool results
  end
  Ag-->>Orch: BUY|SELL|HOLD \| conf \| thesis
  Orch->>TG: YES / NO approval
  TG-->>Orch: User decision (or timeout)
  Orch->>AP: Risk + Kelly + order (if approved)
```

---

## Configuration

Copy `.env.example` to `.env` and set values. The agent loads `.env` from the current working directory on startup.

| Variable | Purpose |
|----------|---------|
| `ALPACA_API_KEY`, `ALPACA_SECRET_KEY` | Alpaca trading API |
| `ALPACA_PAPER` | `true` (default) = paper; set `false` only if you intend live trading |
| `FINNHUB_API_KEY` | News and earnings data |
| `OLLAMA_HOST`, `OLLAMA_MODEL` | Local classifier endpoint and model name |
| `GEMINI_API_KEY` | Required when `ANALYST_ENABLED=true` |
| `ANALYST_ENABLED` | `true` → Gemini + HITL + convergence; `false` → legacy auto path (auto-BUY only, no analyst SELL) |
| `ANALYST_APPROVAL_TIMEOUT_MINUTES` | Telegram approval window (default **15**); **no reply = proceed** |
| `TELEGRAM_TOKEN`, `TELEGRAM_CHAT_ID` | Bot + destination chat for alerts and HITL |
| `DB_PATH` | SQLite file (default `alpaca.db`) |
| `MIN_EDGE`, `MAX_DRAWDOWN`, `MAX_POSITIONS`, `MAX_POSITION_PCT`, `KELLY_FRACTION`, `VIX_HALT`, `SCREENER_TOP_N` | Risk and screener tuning |

---

## Prerequisites

- **Go** (module declares `go 1.25`; use a compatible toolchain).
- **Alpaca** account and API keys.
- **Finnhub** API key.
- **[Ollama](https://ollama.com/)** running locally with your chosen `OLLAMA_MODEL` pulled.
- **Telegram** bot for notifications (and HITL when analyst mode is on).
- Optional: **Google AI Studio / Gemini** API key for analyst mode.

---

## Quick start

```bash
# From repository root
cp .env.example .env
# Edit .env with your keys

# Ensure Ollama is running and the model is available
ollama serve   # if not already running
ollama pull llama3.2:3b

go run ./cmd/agent
```

Interrupt with `Ctrl+C` for graceful shutdown.

Logs are emitted via [charmbracelet/log](https://github.com/charmbracelet/log) with colored levels (`INFO` green, `WARN` yellow, `ERROR` red) and structured key-value pairs — every signal, analyst call, HITL decision, and trade appears in a distinct colour.

---

## Docker

Docker is the recommended way to run the agent in a persistent, easily managed process.

**Prerequisites:** [Docker Desktop](https://www.docker.com/products/docker-desktop/) (Mac/Windows) or Docker Engine + Compose plugin (Linux). Ollama must be running on the **host** machine — the container reaches it via `host.docker.internal`.

```bash
# First run — builds the image and starts the container in the background
docker compose up -d --build

# View live coloured logs
docker compose logs -f

# Stop
docker compose down

# Restart after a config change (re-reads .env automatically)
docker compose up -d
```

The SQLite database is stored in `./data/alpaca.db` on the host (bind-mounted at `/app/data/alpaca.db` inside the container) so it persists across restarts and image rebuilds.

> **Note:** On Linux, `extra_hosts: host.docker.internal:host-gateway` in `docker-compose.yml` handles the host-machine mapping automatically. On Mac/Windows Docker Desktop it is automatic.

---

## Testing

```bash
go test ./...
```

Integration tests that call Gemini are **skipped** when `GEMINI_API_KEY` is unset (e.g. CI). To exercise analyst integration locally:

```bash
export GEMINI_API_KEY=your_key
go test ./internal/analyst/... -run Integration -v
```

---

## Repository layout

```
cmd/agent/           # Main binary
config/              # Environment configuration
internal/alpaca/     # Broker client
internal/alert/      # Telegram (signals, trades, HITL)
internal/analyst/    # Gemini ADK agent, tools, convergence, HITL
internal/engines/    # Technical, news, earnings, macro, social
internal/llm/        # Classifier interface
internal/llmwire/    # Ollama classifier factory
internal/metamodel/  # Signal combination + training loop
internal/ollama/     # Ollama HTTP client
internal/pipeline/   # Edge + Kelly helpers
internal/queue/      # In-process queue
internal/signal/     # Signal types and sources
internal/store/      # SQLite persistence
```

---

## Security notes

- Never commit `.env` or live API keys.
- Prefer **paper** trading for development.
- Rotate any key that has appeared in logs, issues, or chat.

---

## Contributing / license

This repository does not include a default open-source license file. Add a `LICENSE` if you intend others to reuse the code under clear terms.
