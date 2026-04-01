package llm

import (
	"fmt"
	"strconv"
	"strings"
)

// ClassifyPrompt returns the user message for direction scoring.
func ClassifyPrompt(text, ticker string) string {
	return fmt.Sprintf(
		`You are a stock trading signal classifier. Given the following news or text about %s, respond with exactly one line in this format:
DIRECTION|CONFIDENCE|REASONING
Where DIRECTION is BUY, SELL, or HOLD; CONFIDENCE is a float between 0.0 and 1.0; REASONING is a brief explanation.
Text: %s`, ticker, text)
}

// ParseClassifyResponse parses model output: DIRECTION|CONFIDENCE|REASONING
func ParseClassifyResponse(content string) (direction string, confidence float64, reasoning string, err error) {
	content = normalizeClassifyContent(content)
	parts := strings.SplitN(content, "|", 3)
	if len(parts) != 3 {
		return "", 0, "", fmt.Errorf("unexpected classify format: %q", content)
	}
	conf, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return "", 0, "", fmt.Errorf("parse confidence: %w", err)
	}
	return strings.TrimSpace(parts[0]), conf, strings.TrimSpace(parts[2]), nil
}

func normalizeClassifyContent(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimLeft(s, "\r\n\t ")
	if nl := strings.IndexByte(s, '\n'); nl != -1 {
		first := strings.TrimSpace(s[:nl])
		if first != "" && !strings.Contains(first, "|") {
			s = s[nl+1:]
		}
	}
	if i := strings.LastIndex(s, "```"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
