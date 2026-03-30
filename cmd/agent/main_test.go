package main

import (
	"testing"

	intsignal "github.com/BREACH1247/AlpacaAgent/internal/signal"
)

func TestCountSources_Multiple(t *testing.T) {
	signals := []intsignal.Signal{
		{Source: intsignal.SourceNews},
		{Source: intsignal.SourceNews},     // duplicate — still 1 unique source
		{Source: intsignal.SourceEarnings}, // second unique source
	}
	if countSources(signals) != 2 {
		t.Fatalf("expected 2 unique sources, got %d", countSources(signals))
	}
}

func TestCountSources_Single(t *testing.T) {
	signals := []intsignal.Signal{
		{Source: intsignal.SourceTechnical},
	}
	if countSources(signals) != 1 {
		t.Fatalf("expected 1 unique source, got %d", countSources(signals))
	}
}
