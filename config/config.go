package config

import (
	"os"
	"strconv"
)

type Config struct {
	AlpacaAPIKey           string
	AlpacaSecretKey        string
	AlpacaPaper            bool
	OllamaHost             string
	OllamaModel            string
	GeminiAPIKey           string
	AnalystEnabled         bool
	HITLApprovalTimeoutMin int // Telegram YES/NO window; 0 = default 15
	FinnhubAPIKey          string
	TelegramToken          string
	TelegramChatID         int64
	DBPath                 string

	MinEdge          float64
	MaxDrawdown      float64
	MaxPositions     int
	MaxPositionPct   float64
	KellyFraction    float64
	VIXHaltThreshold float64
	ScreenerTopN     int
}

func Load() *Config {
	chatID, _ := strconv.ParseInt(os.Getenv("TELEGRAM_CHAT_ID"), 10, 64)
	paper := os.Getenv("ALPACA_PAPER") != "false"

	return &Config{
		AlpacaAPIKey:           os.Getenv("ALPACA_API_KEY"),
		AlpacaSecretKey:        os.Getenv("ALPACA_SECRET_KEY"),
		AlpacaPaper:            paper,
		OllamaHost:             getEnvOrDefault("OLLAMA_HOST", "http://127.0.0.1:11434"),
		OllamaModel:            getEnvOrDefault("OLLAMA_MODEL", "llama3.2:3b"),
		GeminiAPIKey:           os.Getenv("GEMINI_API_KEY"),
		AnalystEnabled:         os.Getenv("ANALYST_ENABLED") == "true",
		HITLApprovalTimeoutMin: getInt("ANALYST_APPROVAL_TIMEOUT_MINUTES", 15),
		FinnhubAPIKey:          os.Getenv("FINNHUB_API_KEY"),
		TelegramToken:          os.Getenv("TELEGRAM_TOKEN"),
		TelegramChatID:         chatID,
		DBPath:                 getEnvOrDefault("DB_PATH", "alpaca.db"),
		MinEdge:                getFloat("MIN_EDGE", 0.15),
		MaxDrawdown:            getFloat("MAX_DRAWDOWN", 0.05),
		MaxPositions:           getInt("MAX_POSITIONS", 5),
		MaxPositionPct:         getFloat("MAX_POSITION_PCT", 0.20),
		KellyFraction:          getFloat("KELLY_FRACTION", 0.25),
		VIXHaltThreshold:       getFloat("VIX_HALT", 30.0),
		ScreenerTopN:           getInt("SCREENER_TOP_N", 50),
	}
}

func getEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return def
}
