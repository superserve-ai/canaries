package canaryapi

import (
	"context"
	"encoding/json"
	"sync"
)

type Placement struct {
	Cloud  string `json:"cloud"`
	Region string `json:"region"`
}

type placementsKey struct{}

// Placements tracks only the common placement of a single run, including
// concurrent creates in burst and load tests. It never stores sandbox IDs.
type Placements struct {
	mu     sync.Mutex
	seen   bool
	common Placement
}

func TrackPlacements(ctx context.Context) (context.Context, *Placements) {
	p := &Placements{}
	return context.WithValue(ctx, placementsKey{}, p), p
}

func recordPlacement(ctx context.Context, raw json.RawMessage, createErr error) {
	p, _ := ctx.Value(placementsKey{}).(*Placements)
	if p == nil {
		return
	}
	var placed Placement
	// Optional response metadata must never make a successful create fail.
	if createErr != nil || json.Unmarshal(raw, &placed) != nil {
		placed = Placement{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.seen {
		p.common, p.seen = placed, true
	} else if p.common != placed {
		p.common = Placement{}
	}
}

func (p *Placements) Common() Placement {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.common
}
