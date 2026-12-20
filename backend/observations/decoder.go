package observations

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
)

const maxSnapshotBytes = 256 << 10

// DecodeSnapshot decodes a strict snapshot JSON object and validates it without filesystem access.
func DecodeSnapshot(data []byte, scope, runner string) (Snapshot, error) {
	if len(data) > maxSnapshotBytes {
		return Snapshot{}, ErrInvalidEntry
	}
	if !validID(scope) || !validID(runner) {
		return Snapshot{}, ErrInvalidScope
	}
	d := json.NewDecoder(bytes.NewReader(data))
	raw, err := readObject(d, []string{"scope_id", "runner_id", "version", "entries"})
	if err != nil {
		return Snapshot{}, ErrInvalidEntry
	}
	if _, err = d.Token(); err != io.EOF {
		return Snapshot{}, ErrInvalidEntry
	}
	var gotScope, gotRunner string
	var ver uint64
	if field(raw, "scope_id", &gotScope) != nil || field(raw, "runner_id", &gotRunner) != nil || field(raw, "version", &ver) != nil {
		return Snapshot{}, ErrInvalidEntry
	}
	if gotScope != scope || gotRunner != runner {
		return Snapshot{}, ErrInvalidScope
	}
	if ver < 1 || ver > math.MaxInt64 {
		return Snapshot{}, ErrVersionConflict
	}
	var items []json.RawMessage
	if field(raw, "entries", &items) != nil || items == nil || len(items) > maxSnapshotEntries {
		return Snapshot{}, ErrInvalidEntry
	}
	out := Snapshot{ScopeID: scope, RunnerID: runner, Version: ver, Entries: make([]Entry, 0, len(items))}
	seen := map[entryKey]bool{}
	for _, item := range items {
		x := json.NewDecoder(bytes.NewReader(item))
		m, e := readObject(x, []string{"source", "ref", "calendar", "tz"})
		if e != nil {
			return Snapshot{}, ErrInvalidEntry
		}
		if _, e = x.Token(); e != io.EOF {
			return Snapshot{}, ErrInvalidEntry
		}
		var v Entry
		if field(m, "source", &v.Source) != nil || field(m, "ref", &v.Ref) != nil || field(m, "calendar", &v.Calendar) != nil || field(m, "tz", &v.TZ) != nil {
			return Snapshot{}, ErrInvalidEntry
		}
		if (v.Source != SourceUser && v.Source != SourceSystem) || !validID(v.Ref) || len(v.Calendar) > maxCalendarLen || !validCalendar(v.Calendar) || len(v.TZ) > maxTZLen || !validPureTZ(v.TZ) {
			return Snapshot{}, ErrInvalidEntry
		}
		k := entryKey{v.Source, v.Ref}
		if seen[k] {
			return Snapshot{}, ErrDuplicateRef
		}
		seen[k] = true
		out.Entries = append(out.Entries, v)
	}
	return out, nil
}

func readObject(d *json.Decoder, allowed []string) (map[string]json.RawMessage, error) {
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, errors.New("object required")
	}
	known := map[string]bool{}
	for _, k := range allowed {
		known[k] = true
	}
	m := map[string]json.RawMessage{}
	for d.More() {
		t, err = d.Token()
		if err != nil {
			return nil, err
		}
		k, ok := t.(string)
		if !ok || !known[k] || m[k] != nil {
			return nil, errors.New("invalid key")
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, errors.New("invalid value")
		}
		m[k] = v
	}
	if _, err = d.Token(); err != nil || len(m) != len(allowed) {
		return nil, errors.New("missing key")
	}
	return m, nil
}
func field(m map[string]json.RawMessage, k string, v any) error {
	b := m[k]
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return errors.New("null")
	}
	return json.Unmarshal(b, v)
}
func validPureTZ(s string) bool {
	switch s {
	case "UTC", "Asia/Ho_Chi_Minh", "America/New_York":
		return true
	}
	return false
}
