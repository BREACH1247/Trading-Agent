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
// Pass baseURL="" to use the real Finnhub endpoint; pass a test server URL in tests.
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
		return "", fmt.Errorf("finnhub news: %w", err)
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
// Pass baseURL="" to use the real Finnhub endpoint; pass a test server URL in tests.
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
		return "", fmt.Errorf("finnhub earnings: %w", err)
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
