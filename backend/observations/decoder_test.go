package observations

import (
	"strings"
	"testing"
)

const validSnapshotJSON = `{"scope_id":"s1","runner_id":"r1","version":1,"entries":[]}`

func TestDecodeSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		ok         bool
	}{
		{"valid", validSnapshotJSON, true}, {"duplicate", `{"scope_id":"s1","scope_id":"s1","runner_id":"r1","version":1,"entries":[]}`, false},
		{"unknown", `{"scope_id":"s1","runner_id":"r1","version":1,"entries":[],"x":1}`, false},
		{"null", `{"scope_id":null,"runner_id":"r1","version":1,"entries":[]}`, false},
		{"trailing", validSnapshotJSON + ` {}`, false},
		{"wrong scope", `{"scope_id":"s2","runner_id":"r1","version":1,"entries":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeSnapshot([]byte(tc.data), "s1", "r1")
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestDecodeSnapshotSizeBound(t *testing.T) {
	base := []byte(validSnapshotJSON)
	below := append(append([]byte(nil), base...), []byte(strings.Repeat(" ", maxSnapshotBytes-len(base)-1))...)
	if _, err := DecodeSnapshot(below, "s1", "r1"); err != nil {
		t.Fatalf("below limit: %v", err)
	}
	at := append(append([]byte(nil), below...), ' ')
	if _, err := DecodeSnapshot(at, "s1", "r1"); err != nil {
		t.Fatalf("at limit: %v", err)
	}
	at = append(at, ' ')
	if _, err := DecodeSnapshot(at, "s1", "r1"); err == nil {
		t.Fatal("accepted oversized input")
	}
}
