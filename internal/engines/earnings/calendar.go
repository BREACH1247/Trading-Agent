package earnings

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/queue"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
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

		// Pre-earnings signal (1-4 days before)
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
