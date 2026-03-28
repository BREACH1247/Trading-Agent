package alert

import (
	"fmt"
	"log"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type Telegram struct {
	bot    *tgbotapi.BotAPI
	chatID int64
}

func NewTelegram(token string, chatID int64) (*Telegram, error) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		return nil, fmt.Errorf("telegram init: %w", err)
	}
	return &Telegram{bot: bot, chatID: chatID}, nil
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
