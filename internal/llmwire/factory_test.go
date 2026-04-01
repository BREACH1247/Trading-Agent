package llmwire

import (
	"testing"

	"github.com/BREACH1247/AlpacaAgent/config"
)

func TestNewClassifier_RequiresModel(t *testing.T) {
	cfg := &config.Config{
		OllamaHost:  "http://127.0.0.1:11434",
		OllamaModel: "",
	}
	_, err := NewClassifier(cfg)
	if err == nil {
		t.Fatal("expected error when OllamaModel empty")
	}
}

func TestNewClassifier_OK(t *testing.T) {
	cfg := &config.Config{
		OllamaHost:  "http://127.0.0.1:11434",
		OllamaModel: "llama3.2:3b",
	}
	c, err := NewClassifier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		t.Fatal("nil classifier")
	}
}
