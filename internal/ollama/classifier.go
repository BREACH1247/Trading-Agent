package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/llm"
)

// Classifier calls a local Ollama /api/chat endpoint for Classify prompts.
type Classifier struct {
	baseURL string
	model   string
	http    *http.Client
}

// NewClassifier returns an llm.Classifier backed by Ollama. baseURL is e.g. http://127.0.0.1:11434
func NewClassifier(baseURL, model string) *Classifier {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Classifier{
		baseURL: baseURL,
		model:   model,
		http:    &http.Client{Timeout: 120 * time.Second},
	}
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
}

// Classify implements llm.Classifier.
func (c *Classifier) Classify(ctx context.Context, text, ticker string) (direction string, confidence float64, reasoning string, err error) {
	prompt := llm.ClassifyPrompt(text, ticker)
	body, err := json.Marshal(chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "user", Content: prompt},
		},
		Stream: false,
	})
	if err != nil {
		return "", 0, "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0, "", fmt.Errorf("ollama request: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", 0, "", fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var cr chatResponse
	if err := json.Unmarshal(raw, &cr); err != nil {
		return "", 0, "", fmt.Errorf("decode ollama response: %w", err)
	}
	content := cr.Message.Content
	if content == "" {
		return "", 0, "", fmt.Errorf("empty ollama message content: %s", string(raw))
	}
	return llm.ParseClassifyResponse(content)
}
