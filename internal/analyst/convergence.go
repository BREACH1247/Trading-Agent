package analyst

import "github.com/BREACH1247/AlpacaAgent/internal/signal"

// DistinctSourcesForDirection counts how many distinct signal sources vote for dir.
func DistinctSourcesForDirection(signals []signal.Signal, dir signal.Direction) int {
	seen := make(map[signal.Source]struct{})
	for _, s := range signals {
		if s.Direction == dir {
			seen[s.Source] = struct{}{}
		}
	}
	return len(seen)
}

// HasSourceConvergence reports whether at least minDistinct sources agree on dir.
func HasSourceConvergence(signals []signal.Signal, dir signal.Direction, minDistinct int) bool {
	if minDistinct <= 0 {
		return true
	}
	return DistinctSourcesForDirection(signals, dir) >= minDistinct
}
