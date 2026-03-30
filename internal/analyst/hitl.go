package analyst

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/BREACH1247/AlpacaAgent/internal/alert"
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

// WaitForApproval sends the recommendation to Telegram with YES/NO buttons and blocks until:
// user taps YES → returns (true, nil)
// user taps NO → returns (false, nil)
// timeout elapses → returns (true, nil) (auto-proceed per design)
// ctx cancelled → returns (false, ctx.Err())
func WaitForApproval(ctx context.Context, ticker string, rec Recommendation, tg *alert.Telegram, timeout time.Duration) (bool, error) {
	id := uuid.NewString()
	ch := tg.RegisterApproval(id)
	defer tg.UnregisterApproval(id)

	text := formatApprovalMessage(ticker, rec)
	if err := tg.SendApprovalRequest(id, text); err != nil {
		// Design: log at caller; fail-open to execution path
		return true, fmt.Errorf("telegram approval request: %w", err)
	}

	return waitApprovalDecision(ctx, ch, timeout)
}

func waitApprovalDecision(ctx context.Context, ch <-chan bool, timeout time.Duration) (proceed bool, err error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case approved := <-ch:
		if approved {
			return true, nil
		}
		return false, nil
	case <-timer.C:
		return true, nil
	}
}

func formatApprovalMessage(ticker string, rec Recommendation) string {
	icon := "📈"
	if rec.Direction == signal.SELL {
		icon = "📉"
	}
	return fmt.Sprintf("%s %s %s | Confidence: %d%%\n\n%s\n\n[✅ YES]   [❌ NO]\n\nAuto-executes if no response within the approval window.",
		icon, ticker, rec.Direction, int(rec.Confidence*100+0.5), rec.Thesis)
}
