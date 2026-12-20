package observations

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/hieunyit/plugins/cronhub/backend/calendar"
)

const (
	// MaxSnapshotVersion is the largest version the JavaScript API client can represent exactly.
	MaxSnapshotVersion = 1<<53 - 1
	maxSnapshotEntries = 500
	maxCalendarLen     = 256
	maxTZLen           = 64
)

type Source string

const (
	SourceUser   Source = "user"
	SourceSystem Source = "system"
)

type Entry struct {
	Source   Source
	Ref      string
	Calendar string
	TZ       string
}

type Snapshot struct {
	ScopeID  string
	RunnerID string
	Version  uint64
	Entries  []Entry
}

type Diff struct{ Added, Updated, Removed []Entry }

type entryKey struct {
	Source Source
	Ref    string
}

var (
	ErrInvalidScope        = errors.New("invalid scope or runner")
	ErrInvalidEntry        = errors.New("invalid entry")
	ErrDuplicateRef        = errors.New("duplicate source/ref")
	ErrVersionConflict     = errors.New("version conflict")
	ErrUnsupportedSchedule = errors.New("unsupported observed schedule")
)

func Reconcile(scopeID, runnerID string, prev *Snapshot, next Snapshot) (Diff, error) {
	if !validID(scopeID) || !validID(runnerID) || next.ScopeID != scopeID || next.RunnerID != runnerID {
		return Diff{}, ErrInvalidScope
	}
	if next.Version == 0 || next.Version > MaxSnapshotVersion {
		return Diff{}, ErrVersionConflict
	}
	nextMap, err := indexEntries(next.Entries)
	if err != nil {
		return Diff{}, err
	}
	var prevMap map[entryKey]Entry
	if prev != nil {
		if prev.ScopeID != scopeID || prev.RunnerID != runnerID {
			return Diff{}, ErrInvalidScope
		}
		if next.Version < prev.Version {
			return Diff{}, ErrVersionConflict
		}
		if prevMap, err = indexEntries(prev.Entries); err != nil {
			return Diff{}, err
		}
		if next.Version == prev.Version && !maps.Equal(prevMap, nextMap) {
			return Diff{}, ErrVersionConflict
		}
	}
	var diff Diff
	for k, ne := range nextMap {
		if pe, ok := prevMap[k]; !ok {
			diff.Added = append(diff.Added, ne)
		} else if pe != ne {
			diff.Updated = append(diff.Updated, ne)
		}
	}
	for k, pe := range prevMap {
		if _, ok := nextMap[k]; !ok {
			diff.Removed = append(diff.Removed, pe)
		}
	}
	sortEntries(diff.Added)
	sortEntries(diff.Updated)
	sortEntries(diff.Removed)
	return diff, nil
}

func indexEntries(entries []Entry) (map[entryKey]Entry, error) {
	if len(entries) > maxSnapshotEntries {
		return nil, ErrInvalidEntry
	}
	m := make(map[entryKey]Entry, len(entries))
	for _, e := range entries {
		if (e.Source != SourceUser && e.Source != SourceSystem) || !validID(e.Ref) || len(e.Calendar) > maxCalendarLen || len(e.TZ) > maxTZLen {
			return nil, ErrInvalidEntry
		}
		if _, err := calendar.Parse(e.Calendar, e.TZ); err != nil {
			// The producer must not turn an unsupported row into an absence.
			// Reject the whole snapshot and avoid exposing input in parser errors.
			return nil, ErrUnsupportedSchedule
		}
		k := entryKey{Source: e.Source, Ref: e.Ref}
		if _, exists := m[k]; exists {
			return nil, ErrDuplicateRef
		}
		m[k] = e
	}
	return m, nil
}

func validID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func sortEntries(s []Entry) {
	slices.SortFunc(s, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref))
	})
}
