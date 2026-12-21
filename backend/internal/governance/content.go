package governance

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
)

type Mode string

const (
	Local   Mode = "local"
	Central Mode = "central"
	Manual  Mode = "manual"
)

type TargetMode string

const (
	Pinned TargetMode = "pinned"
	FanOut TargetMode = "fan_out"
)

// Reference identifies a versioned catalog task or policy.
type Reference struct {
	ID      string
	Version string
}

type Content struct {
	Catalog    Reference
	Policy     Reference
	Schedule   string
	Timezone   string
	Mode       Mode
	TargetMode TargetMode
	Targets    []uuid.UUID
}

// Target records the trusted runner identity resolved within the caller's
// scope. Supply the complete resolved set again for a rollback.
type Target struct {
	ID          uuid.UUID
	ScopeID     uuid.UUID
	Environment string
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (c Content) validate(job Job, targets []Target) error {
	for _, ref := range []Reference{c.Catalog, c.Policy} {
		if !identifier.MatchString(ref.ID) || !identifier.MatchString(ref.Version) {
			return fmt.Errorf("%w: invalid versioned reference", ErrInvalid)
		}
	}
	switch c.Mode {
	case Local, Central:
		if _, err := calendar.Parse(c.Schedule, c.Timezone); err != nil {
			return fmt.Errorf("%w: invalid schedule or timezone", ErrInvalid)
		}
	case Manual:
		if c.Schedule != "" || c.Timezone != "" {
			return fmt.Errorf("%w: manual jobs have no recurring schedule", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: unknown job mode", ErrInvalid)
	}

	switch c.TargetMode {
	case Pinned:
		if len(c.Targets) != 1 {
			return fmt.Errorf("%w: pinned revisions require one target", ErrInvalid)
		}
	case FanOut:
		if len(c.Targets) == 0 {
			return fmt.Errorf("%w: fan-out revisions require targets", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: unknown target mode", ErrInvalid)
	}
	resolved := make(map[uuid.UUID]Target, len(targets))
	for _, target := range targets {
		resolved[target.ID] = target
	}
	seen := make(map[uuid.UUID]struct{}, len(c.Targets))
	for _, id := range c.Targets {
		if _, exists := seen[id]; id == uuid.Nil || exists {
			return fmt.Errorf("%w: invalid or duplicate target ID", ErrInvalid)
		}
		target, exists := resolved[id]
		if !exists || target.ScopeID != job.ScopeID || target.Environment != job.Environment {
			return ErrNotFound
		}
		seen[id] = struct{}{}
	}
	return nil
}

func (c Content) clone() Content {
	c.Targets = slices.Clone(c.Targets)
	return c
}

func isProduction(environment string) bool {
	return strings.EqualFold(environment, "prod") || strings.EqualFold(environment, "production")
}
