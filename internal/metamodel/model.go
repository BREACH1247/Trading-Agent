package metamodel

import (
	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/BREACH1247/AlpacaAgent/internal/store"
)

const defaultWeight = 0.20

// Model combines signals from multiple engines into a single MetaProb.
type Model struct {
	db *store.DB
}

func NewModel(db *store.DB) *Model {
	return &Model{db: db}
}

// Combine takes multiple signals for the same ticker and returns a MetaProb.
func (m *Model) Combine(signals []signal.Signal) (float64, error) {
	weights, err := m.db.GetMetaWeights()
	if err != nil {
		return 0.5, err
	}
	return combine(signals, weights), nil
}

func combine(signals []signal.Signal, weights map[string]float64) float64 {
	if len(signals) == 0 {
		return 0.5
	}
	totalWeight := 0.0
	weightedSum := 0.0
	for _, sig := range signals {
		w := weights[string(sig.Source)]
		if w == 0 {
			w = defaultWeight
		}
		weightedSum += sig.CalibratedProb * w
		totalWeight += w
	}
	if totalWeight == 0 {
		return 0.5
	}
	return weightedSum / totalWeight
}

// updateWeights normalizes accuracy scores into weights summing to 1.0.
func updateWeights(accuracy map[string]float64) map[string]float64 {
	total := 0.0
	for _, acc := range accuracy {
		total += acc
	}
	weights := make(map[string]float64)
	for src, acc := range accuracy {
		if total > 0 {
			weights[src] = acc / total
		} else {
			weights[src] = 1.0 / float64(len(accuracy))
		}
	}
	return weights
}
