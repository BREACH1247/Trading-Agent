// internal/analyst/agent.go
package analyst

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/adk/agent/llmagent"
	"google.golang.org/adk/model/gemini"
	"google.golang.org/adk/runner"
	"google.golang.org/adk/session"
	"google.golang.org/adk/tool"
	"google.golang.org/adk/tool/functiontool"
	"google.golang.org/genai"

	adkagent "google.golang.org/adk/agent"

	"github.com/google/uuid"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
)

const geminiModel = "gemini-2.0-flash"

const systemPrompt = `You are a professional stock trading analyst with access to market data tools.
When given a ticker and engine signals, use the tools to gather context, then give your final recommendation.
Your final response MUST be exactly one line in this format:
DIRECTION|CONFIDENCE|THESIS
DIRECTION is BUY, SELL, or HOLD. CONFIDENCE is 0.0–1.0. THESIS is 1–2 sentences of plain English.`

// Recommendation is the analyst's final trade decision.
type Recommendation struct {
	Direction  signal.Direction
	Confidence float64
	Thesis     string
}

// Agent runs the ADK llmagent ReAct loop to produce a Recommendation.
type Agent struct {
	geminiKey  string
	finnhubKey string
	macroCache func() string
}

// New returns an Agent backed by Gemini 2.5 Flash via ADK.
func New(geminiKey, finnhubKey string, macroCache func() string) *Agent {
	return &Agent{
		geminiKey:  geminiKey,
		finnhubKey: finnhubKey,
		macroCache: macroCache,
	}
}

// Analyze runs the ADK ReAct loop and returns a trade recommendation for ticker.
func (a *Agent) Analyze(ctx context.Context, ticker string, signals []signal.Signal) (Recommendation, error) {
	model, err := gemini.NewModel(ctx, geminiModel, &genai.ClientConfig{
		APIKey: a.geminiKey,
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("gemini model: %w", err)
	}

	newsTool, err := functiontool.New(functiontool.Config{
		Name:        "get_recent_news",
		Description: "Fetch the 5 most recent news headlines for a stock ticker",
	}, func(_ tool.Context, args struct {
		Ticker string `json:"ticker"`
	}) (struct {
		News string `json:"news"`
	}, error) {
		result, toolErr := fetchRecentNews(ctx, a.finnhubKey, args.Ticker, "")
		return struct {
			News string `json:"news"`
		}{News: result}, toolErr
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("news tool: %w", err)
	}

	earningsTool, err := functiontool.New(functiontool.Config{
		Name:        "check_earnings",
		Description: "Check upcoming or recent earnings events and EPS surprise for a ticker",
	}, func(_ tool.Context, args struct {
		Ticker string `json:"ticker"`
	}) (struct {
		Earnings string `json:"earnings"`
	}, error) {
		result, toolErr := checkEarnings(ctx, a.finnhubKey, args.Ticker, "")
		return struct {
			Earnings string `json:"earnings"`
		}{Earnings: result}, toolErr
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("earnings tool: %w", err)
	}

	macroTool, err := functiontool.New(functiontool.Config{
		Name:        "get_macro_context",
		Description: "Get current macro market context based on recent Fed and market news",
	}, func(_ tool.Context, _ struct{}) (struct {
		Context string `json:"context"`
	}, error) {
		return struct {
			Context string `json:"context"`
		}{Context: getMacroContext(a.macroCache)}, nil
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("macro tool: %w", err)
	}

	llmAgent, err := llmagent.New(llmagent.Config{
		Name:        "trading_analyst",
		Model:       model,
		Instruction: systemPrompt,
		Tools:       []tool.Tool{newsTool, earningsTool, macroTool},
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("create agent: %w", err)
	}

	r, err := runner.New(runner.Config{
		AppName:           "probo-agent",
		Agent:             llmAgent,
		SessionService:    session.InMemoryService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return Recommendation{}, fmt.Errorf("create runner: %w", err)
	}

	userMsg := genai.NewContentFromText(fmt.Sprintf(
		"Analyze %s. Engine signals: %s. Use tools to investigate, then give your recommendation.",
		ticker, summarizeSignals(signals),
	), "user")

	// Unique session per Analyze call so concurrent runs for the same ticker do not share ADK state.
	sessionID := fmt.Sprintf("analyst-%s-%s", ticker, uuid.NewString())
	var finalText string
	for event, err := range r.Run(ctx, "trader", sessionID, userMsg, adkagent.RunConfig{}) {
		if err != nil {
			return Recommendation{}, fmt.Errorf("agent run: %w", err)
		}
		if event.IsFinalResponse() && event.Content != nil {
			for _, part := range event.Content.Parts {
				if part.Text != "" && !part.Thought {
					finalText += part.Text
				}
			}
		}
	}

	if finalText == "" {
		return Recommendation{}, fmt.Errorf("agent produced no response for %s", ticker)
	}
	return parseRecommendation(strings.TrimSpace(finalText))
}

func summarizeSignals(signals []signal.Signal) string {
	parts := make([]string, 0, len(signals))
	for _, s := range signals {
		parts = append(parts, fmt.Sprintf("%s(%s:%.2f)", s.Source, s.Direction, s.RawConfidence))
	}
	return strings.Join(parts, ", ")
}

func parseRecommendation(content string) (Recommendation, error) {
	// Strip markdown code fences if the model wraps its output
	content = strings.TrimSpace(content)
	if idx := strings.Index(content, "\n"); idx != -1 {
		first := strings.TrimSpace(content[:idx])
		if strings.Contains(first, "|") {
			content = first
		}
	}
	parts := strings.SplitN(content, "|", 3)
	if len(parts) != 3 {
		return Recommendation{}, fmt.Errorf("unexpected recommendation format: %q", content)
	}
	conf, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return Recommendation{}, fmt.Errorf("parse confidence: %w", err)
	}
	dirStr := strings.ToUpper(strings.TrimSpace(parts[0]))
	var dir signal.Direction
	switch dirStr {
	case string(signal.BUY):
		dir = signal.BUY
	case string(signal.SELL):
		dir = signal.SELL
	case string(signal.HOLD):
		dir = signal.HOLD
	default:
		return Recommendation{}, fmt.Errorf("invalid direction %q (want BUY, SELL, or HOLD)", dirStr)
	}
	return Recommendation{
		Direction:  dir,
		Confidence: conf,
		Thesis:     strings.TrimSpace(parts[2]),
	}, nil
}
