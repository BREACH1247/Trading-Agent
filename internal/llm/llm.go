package llm

import "context"

// Classifier scores free text into a trading direction and confidence.
// Used by news and macro engines; the runtime uses Ollama (local) via internal/ollama.
type Classifier interface {
	Classify(ctx context.Context, text, ticker string) (direction string, confidence float64, reasoning string, err error)
}
