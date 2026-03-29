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

// route parses "approve:<id>" or "reject:<id>" and delivers the result to the waiting channel.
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

// Telegram sends alerts and approval requests via a Telegram bot.
type Telegram struct {
	bot    *tgbotapi.BotAPI
	chatID int64
	router *callbackRouter
}

// NewTelegram creates a Telegram client and starts the background callback listener.
// ctx controls the lifetime of the listener goroutine.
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

// listenUpdates polls Telegram for updates and routes callback queries to pending approvals.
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
			// Remove the loading spinner on the button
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

// UnregisterApproval removes a pending approval entry (called on timeout).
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
