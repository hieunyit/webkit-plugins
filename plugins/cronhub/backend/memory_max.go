package backend

import (
	"bytes"
	"encoding/json"
	"errors"
)

// Per-job memory limit (docs/architecture/runner-privilege.md 2.1, Q5): a revision may carry memory_max, in bytes, the
// memory cap of the task unit of its runs. NULL means "the machine default" (80 % of the host's RAM, or the
// administrator's fixed cap in runner.json). The runner's launcher enforces min(memory_max, machine cap) itself, so a
// runner can never run above its own cap whatever the revision says.
//
// The center validates only the absolute bounds. It does not compare the value with the machine cap: the heartbeat
// profile has no member for it (a profile member the server does not know is refused by the servers that are already
// deployed, ADR 2.5), and the cap changes with the host's RAM. A job that asks for more than a machine allows simply
// runs at that machine's cap.
const (
	// minMemoryMax and maxMemoryMax are the bounds of memory_max (the job_revisions CHECK has the same numbers).
	minMemoryMax int64 = 64 << 20
	maxMemoryMax int64 = 1 << 40
	// memoryMaxCapability is what a runner advertises when it reads memory_max from a claim or a Local grant and
	// enforces it. Claims and grants are decoded strictly by the runners, so one that does not advertise it is never
	// offered a revision that carries the field: it would refuse the claim, or ignore the limit.
	memoryMaxCapability = "memory_max/1"
)

// memoryField is the memory_max member of a revision write. Absent leaves the value to the revise rule (the latest
// revision's value is kept); null clears it back to the machine default; a number sets it.
type memoryField struct {
	Set   bool
	Bytes *int64
}

func (m *memoryField) UnmarshalJSON(data []byte) error {
	m.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		m.Bytes = nil
		return nil
	}
	var v int64
	d := json.NewDecoder(bytes.NewReader(data))
	if err := d.Decode(&v); err != nil {
		return errors.New("memory_max must be an integer number of bytes or null")
	}
	m.Bytes = &v
	return nil
}

func (m memoryField) MarshalJSON() ([]byte, error) {
	if m.Bytes == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*m.Bytes)
}

func (m memoryField) IsZero() bool { return !m.Set }

// memoryMaxInRange reports whether a stored or submitted memory_max is within the platform bounds.
func memoryMaxInRange(v int64) bool { return v >= minMemoryMax && v <= maxMemoryMax }
