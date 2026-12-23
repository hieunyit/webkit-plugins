package main

import "sync"

// Task pools (docs/architecture/managed-scripts.md 3.4). A task takes a token from its own pool (Central or Local)
// and from the machine-wide max_tasks limit, and gives both back when it ends. With the defaults (one Central slot,
// eight Local slots, nine tasks) nothing is ever refused that was not refused before.
type poolKind int

const (
	poolCentral poolKind = iota
	poolLocal
)

type slotPools struct {
	mu                  sync.Mutex
	central, local, max int
	usedCentral         int
	usedLocal           int
}

func newSlotPools(e executionConfig) *slotPools {
	return &slotPools{central: e.central(), local: e.local(), max: e.maxTasks()}
}

// tryAcquire takes a token from the pool and from max_tasks, or none of them.
func (p *slotPools) tryAcquire(kind poolKind) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.usedCentral+p.usedLocal >= p.max {
		return false
	}
	switch kind {
	case poolCentral:
		if p.usedCentral >= p.central {
			return false
		}
		p.usedCentral++
	default:
		if p.usedLocal >= p.local {
			return false
		}
		p.usedLocal++
	}
	return true
}

func (p *slotPools) release(kind poolKind) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if kind == poolCentral && p.usedCentral > 0 {
		p.usedCentral--
	} else if kind == poolLocal && p.usedLocal > 0 {
		p.usedLocal--
	}
}

// used reports the tokens in use: Central, Local.
func (p *slotPools) used() (central, local int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.usedCentral, p.usedLocal
}
