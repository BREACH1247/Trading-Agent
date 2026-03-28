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
	Ticker         string
	LatestPrice    float64
	PrevClose      float64
	DailyChangePct float64
	Volume         int64
	AvgVolume      int64
}

// TopMomentumTickers returns the top N tickers by composite momentum score
// from the provided list of symbols.
func (c *Client) TopMomentumTickers(symbols []string, topN int) ([]string, error) {
	snapshots, err := c.marketdata.GetSnapshots(symbols, marketdata.GetSnapshotRequest{})
	if err != nil {
		return nil, fmt.Errorf("get snapshots: %w", err)
	}

	type scored struct {
		ticker string
		score  float64
	}
	var scoredList []scored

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
		scoredList = append(scoredList, scored{ticker, score})
	}

	sort.Slice(scoredList, func(i, j int) bool {
		return math.Abs(scoredList[i].score) > math.Abs(scoredList[j].score)
	})

	result := make([]string, 0, topN)
	for i := 0; i < topN && i < len(scoredList); i++ {
		result = append(result, scoredList[i].ticker)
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
	return c.trading.ClosePosition(ticker, alpaca.ClosePositionRequest{})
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

// VIX fetches VIX level via VIXY ETF as a proxy.
func (c *Client) VIX() (float64, error) {
	snaps, err := c.marketdata.GetSnapshots([]string{"VIXY"}, marketdata.GetSnapshotRequest{})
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
