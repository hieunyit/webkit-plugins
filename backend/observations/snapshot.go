package observations

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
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
	ErrInvalidScope    = errors.New("invalid scope or runner")
	ErrInvalidEntry    = errors.New("invalid entry")
	ErrDuplicateRef    = errors.New("duplicate source/ref")
	ErrVersionConflict = errors.New("version conflict")
	calBounds          = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
)

func Reconcile(scopeID, runnerID string, prev *Snapshot, next Snapshot) (Diff, error) {
	if !validID(scopeID) || !validID(runnerID) || next.ScopeID != scopeID || next.RunnerID != runnerID {
		return Diff{}, ErrInvalidScope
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
	m := make(map[entryKey]Entry, len(entries))
	for _, e := range entries {
		if (e.Source != SourceUser && e.Source != SourceSystem) || !validID(e.Ref) || !validCalendar(e.Calendar) || !validTZ(e.TZ) {
			return nil, ErrInvalidEntry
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

func validCalendar(s string) bool {
	fields := strings.Split(s, " ")
	if len(fields) != 5 {
		return false
	}
	for i, f := range fields {
		if f == "*" {
			continue
		}
		v, err := strconv.Atoi(f)
		if err != nil || len(f) > 2 || f[0] < '0' || f[0] > '9' || v < calBounds[i][0] || v > calBounds[i][1] {
			return false
		}
	}
	return true
}

func validTZ(s string) bool {
	if s == "" || s == "Local" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

func sortEntries(s []Entry) {
	slices.SortFunc(s, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.Ref, b.Ref))
	})
}
