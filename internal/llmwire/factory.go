package llmwire

import (
	"fmt"
	"strings"

	"github.com/BREACH1247/AlpacaAgent/config"
	"github.com/BREACH1247/AlpacaAgent/internal/llm"
	"github.com/BREACH1247/AlpacaAgent/internal/ollama"
)

// NewClassifier returns the local Ollama-backed engine classifier (news / macro).
func NewClassifier(cfg *config.Config) (llm.Classifier, error) {
	if strings.TrimSpace(cfg.OllamaModel) == "" {
		return nil, fmt.Errorf("OLLAMA_MODEL is required")
	}
	return ollama.NewClassifier(cfg.OllamaHost, cfg.OllamaModel), nil
}
