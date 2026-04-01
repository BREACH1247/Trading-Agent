# ── Build stage ────────────────────────────────────────────────────────────────
FROM golang:1.25-alpine AS builder

# CGo required for mattn/go-sqlite3
RUN apk add --no-cache gcc musl-dev

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -ldflags="-s -w" -o probo-agent ./cmd/agent/

# ── Run stage ──────────────────────────────────────────────────────────────────
FROM alpine:3.20

RUN apk add --no-cache ca-certificates sqlite-libs

WORKDIR /app
COPY --from=builder /app/probo-agent .

# DB is written to /app/data so it can be bind-mounted for persistence
ENV DB_PATH=/app/data/alpaca.db
VOLUME ["/app/data"]

CMD ["./probo-agent"]
