package metamodel

import (
	"log"
	"time"

	"github.com/BREACH1247/AlpacaAgent/internal/signal"
	"github.com/BREACH1247/AlpacaAgent/internal/store"
)

// Trainer updates meta-model engine weights every Sunday based on resolved trade accuracy.
type Trainer struct {
	db *store.DB
}

func NewTrainer(db *store.DB) *Trainer {
	return &Trainer{db: db}
}

// Run starts the weekly training loop.
func (t *Trainer) Run() {
	for {
		now := time.Now()
		nextSunday := nextWeekday(now, time.Sunday)
		time.Sleep(time.Until(nextSunday))
		t.train()
	}
}

func (t *Trainer) train() {
	sources := []signal.Source{
		signal.SourceNews, signal.SourceTechnical, signal.SourceEarnings,
		signal.SourceMacro, signal.SourceSocial,
	}

	accuracy := make(map[string]float64)
	for _, src := range sources {
		acc, err := t.db.GetEngineAccuracy(string(src))
		if err != nil {
			log.Printf("trainer: get accuracy %s: %v", src, err)
			acc = 0.5
		}
		accuracy[string(src)] = acc
	}

	weights := updateWeights(accuracy)
	if err := t.db.SetMetaWeights(weights); err != nil {
		log.Printf("trainer: set weights: %v", err)
		return
	}
	log.Printf("trainer: updated meta weights: %v", weights)
}

func nextWeekday(from time.Time, weekday time.Weekday) time.Time {
	daysUntil := (int(weekday) - int(from.Weekday()) + 7) % 7
	if daysUntil == 0 {
		daysUntil = 7
	}
	next := from.AddDate(0, 0, daysUntil)
	return time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, next.Location())
}
