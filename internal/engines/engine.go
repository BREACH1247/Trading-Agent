package engines

import (
	"context"

	"github.com/BREACH1247/AlpacaAgent/internal/queue"
)

// Engine is implemented by every signal source.
// Run publishes signals to the queue until ctx is cancelled.
type Engine interface {
	Run(ctx context.Context, q queue.Queue) error
	Name() string
}
