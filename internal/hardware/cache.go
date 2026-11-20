package hardware

import (
	"context"
	"sync"
)

// Cache holds one completed scan for the life of the core.
type Cache struct {
	mu     sync.Mutex
	scan   func(context.Context) (Inventory, error)
	result *Inventory
}

func NewCache(scan func(context.Context) (Inventory, error)) *Cache {
	return &Cache{scan: scan}
}

func (c *Cache) Inventory(ctx context.Context) (Inventory, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.result != nil {
		return *c.result, nil
	}
	if err := ctx.Err(); err != nil {
		return Inventory{}, err
	}
	inventory, err := c.scan(ctx)
	if err != nil {
		return Inventory{}, err
	}
	if err := ctx.Err(); err != nil {
		return Inventory{}, err
	}
	c.result = &inventory
	return inventory, nil
}
