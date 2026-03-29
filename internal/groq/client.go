package groq

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.groq.com/openai/v1"
const model = "llama-3.1-8b-instant"

type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
}

func NewClient(apiKey string) *Client {
	return &Client{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		http:    &http.Client{Timeout: 15 * time.Second},
	}
}

type groqRequest struct {
	Model    string    `json:"model"`
	Messages []message `json:"messages"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type groqResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Classify sends text to Groq and returns direction, confidence, reasoning.
// The model is prompted to respond in the format: DIRECTION|CONFIDENCE|REASONING
// e.g. "BUY|0.72|Strong demand signals from earnings call"
func (c *Client) Classify(text, ticker string) (direction string, confidence float64, reasoning string, err error) {
	prompt := fmt.Sprintf(
		`You are a stock trading signal classifier. Given the following news or text about %s, respond with exactly one line in this format:
DIRECTION|CONFIDENCE|REASONING
Where DIRECTION is BUY, SELL, or HOLD; CONFIDENCE is a float between 0.0 and 1.0; REASONING is a brief explanation.
Text: %s`, ticker, text)

	body, _ := json.Marshal(groqRequest{
		Model:    model,
		Messages: []message{{Role: "user", Content: prompt}},
	})

	req, err := http.NewRequest("POST", c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", 0, "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("groq request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == 429 {
		wait := 5 * time.Second
		if ra := resp.Header.Get("Retry-After"); ra != "" {
			if secs, err := strconv.Atoi(ra); err == nil {
				wait = time.Duration(secs+1) * time.Second
			}
		}
		time.Sleep(wait)
		return "", 0, "", fmt.Errorf("groq rate limited, retrying after %s", wait)
	}
	if resp.StatusCode != http.StatusOK {
		return "", 0, "", fmt.Errorf("groq HTTP %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var gr groqResponse
	if err := json.Unmarshal(bodyBytes, &gr); err != nil {
		return "", 0, "", fmt.Errorf("decode groq response: %w", err)
	}
	if len(gr.Choices) == 0 {
		return "", 0, "", fmt.Errorf("empty groq response: %s", string(bodyBytes))
	}

	parts := strings.SplitN(gr.Choices[0].Message.Content, "|", 3)
	if len(parts) != 3 {
		return "", 0, "", fmt.Errorf("unexpected groq format: %s", gr.Choices[0].Message.Content)
	}

	conf, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil {
		return "", 0, "", fmt.Errorf("parse confidence: %w", err)
	}

	return strings.TrimSpace(parts[0]), conf, strings.TrimSpace(parts[2]), nil
}
