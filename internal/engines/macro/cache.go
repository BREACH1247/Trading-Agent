package macro

import "sync"

// Cache stores the most recent macro context string for the analyst agent.
type Cache struct {
	mu      sync.RWMutex
	summary string
}

func NewCache() *Cache { return &Cache{} }

func (c *Cache) Set(summary string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.summary = summary
}

func (c *Cache) Get() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.summary == "" {
		return "No macro context available yet."
	}
	return c.summary
}
