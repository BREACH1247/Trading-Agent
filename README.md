# AlpacaAgent

Go service that runs several **signal engines** (technical screening, news, earnings, macro, social sentiment), combines them with a lightweight **meta-model**, and can **paper- or live-trade** US equities via [Alpaca](https://alpaca.markets/) with **Telegram** alerts. SQLite stores signals and model state.

## Requirements

- **Go 1.24+**
- **CGO** and a C toolchain (for `github.com/mattn/go-sqlite3`)

## Quick start

```bash
git clone https://github.com/BREACH1247/AlpacaAgent.git
cd AlpacaAgent
cp .env.example .env
# Edit .env with your keys (see table below)

go run ./cmd/agent
```

Build a binary:

```bash
go build -o agent ./cmd/agent
./agent
```

## Environment variables

| Variable | Required | Description |
|----------|----------|-------------|
| `ALPACA_API_KEY` | yes | Alpaca API key |
| `ALPACA_SECRET_KEY` | yes | Alpaca secret |
| `ALPACA_PAPER` | no | `true` (default) = paper; set `false` for live |
| `GROQ_API_KEY` | yes | [Groq](https://console.groq.com/) OpenAI-compatible API (LLM scoring) |
| `FINNHUB_API_KEY` | yes | [Finnhub](https://finnhub.io/) news / earnings |
| `TELEGRAM_TOKEN` | yes | Bot token from [@BotFather](https://t.me/BotFather) |
| `TELEGRAM_CHAT_ID` | yes | Destination chat for alerts |
| `DB_PATH` | no | SQLite file (default `alpaca.db`) |
| `MIN_EDGE` | no | Min meta-model edge vs 0.5 (default `0.15`) |
| `MAX_DRAWDOWN` | no | Daily drawdown halt, fraction (default `0.05`) |
| `MAX_POSITIONS` | no | Max open positions (default `5`) |
| `MAX_POSITION_PCT` | no | Max portfolio fraction per symbol (default `0.20`) |
| `KELLY_FRACTION` | no | Kelly sizing scale (default `0.25`) |
| `VIX_HALT` | no | Skip new trades if VIX above this (default `30`) |
| `SCREENER_TOP_N` | no | Top names from technical screener (default `50`) |

## Architecture (short)

- **Engines** push structured `Signal`s onto an in-memory queue (`internal/engines/...`).
- **Meta-model** (`internal/metamodel`) aggregates per ticker; **pipeline** applies edge and risk checks (`internal/pipeline`).
- **Alpaca client** (`internal/alpaca`) quotes, VIX, PnL, sizing, and orders.
- **Store** (`internal/store`) persists signals and training weights in SQLite.

## Testing

```bash
go test ./...
```

## Disclaimer

This software is for **education and research**. Trading involves risk; the authors are not responsible for losses. Use **paper trading** until you understand behavior and costs. **Never commit real API keys**; keep `.env` local (it is gitignored). If keys were ever committed, **rotate them** in each provider’s dashboard—git history may still contain them.

## License

Add a `LICENSE` file when you publish the repository.
