package backend

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// The bodies the 0.6 runner sends (cmd/webkit-runner TestRunnerRequestBodiesHaveTheAgreedKeys pins their key sets)
// decode strictly into the server's message, with the new fields declared.
func TestMachineMessageDecodesTheRunnerBodies(t *testing.T) {
	const ids = `"protocol_version":1,"runner_id":"10000000-0000-4000-8000-000000000001","scope_id":"10000000-0000-4000-8000-000000000002","environment":"test"`
	attempt := uuid.NewString()
	for name, tc := range map[string]struct {
		body  string
		check func(machineMessage) bool
	}{
		"heartbeat with profile": {`{` + ids + `,"tasks":[],"capabilities":["slots/1","long_run/1"],"profile":{"slots":3,"max_run_seconds":21600}}`,
			func(m machineMessage) bool {
				return m.Profile != nil && *m.Profile.Slots == 3 && *m.Profile.MaxRunSeconds == 21600
			}},
		"idle claim":      {`{` + ids + `}`, func(m machineMessage) bool { return len(m.HeldAttempts) == 0 }},
		"claim with held": {`{` + ids + `,"held_attempt_ids":["` + attempt + `"]}`, func(m machineMessage) bool { return len(m.HeldAttempts) == 1 }},
		"batched check": {`{` + ids + `,"attempts":[{"attempt_id":"` + attempt + `","execution_id":"` + attempt + `","target_id":"` + attempt + `","revision_id":"` + attempt + `"}]}`,
			func(m machineMessage) bool { return len(m.Attempts) == 1 && m.Attempts[0].Attempt.String() == attempt }},
	} {
		t.Run(name, func(t *testing.T) {
			var m machineMessage
			r := httptest.NewRequest("POST", "/", bytes.NewReader([]byte(tc.body)))
			r.Header.Set("Content-Type", "application/json")
			if err := decodeBody(httptest.NewRecorder(), r, &m, 400000); err != nil || !tc.check(m) {
				t.Fatalf("decode: %v %+v", err, m)
			}
		})
	}
	// Still strict: a field nobody declared is refused.
	var m machineMessage
	r := httptest.NewRequest("POST", "/", bytes.NewReader([]byte(`{`+ids+`,"profile":{"slots":1,"surprise":2}}`)))
	r.Header.Set("Content-Type", "application/json")
	if err := decodeBody(httptest.NewRecorder(), r, &m, 400000); err == nil {
		t.Fatal("an unknown profile field was accepted")
	}
}
