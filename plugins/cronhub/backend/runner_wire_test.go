package backend

import (
	"bytes"
	"encoding/json"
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

// A server that does not know a heartbeat field refuses it with 422 and errors[].code unknown_field: that exact answer
// is what makes a 0.6 runner step down to the older heartbeat. The real handler is asked, not a copy of its answer.
func TestUnknownHeartbeatFieldIsAnUnknownFieldRefusal(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("strict-heartbeat", slotsCapability)
	body := `{"protocol_version":1,"runner_id":"` + r.id.String() + `","scope_id":"` + h.scope.String() + `","environment":"test","tasks":[],"profile":{"slots":1},"bogus":1}`
	req := httptest.NewRequest("POST", "/", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("runner_id", r.id.String())
	w := httptest.NewRecorder()
	h.p.machine("heartbeat")(w, asMachine(t, h.p, req, r.id))
	var problem struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if w.Code != 422 || json.Unmarshal(w.Body.Bytes(), &problem) != nil || len(problem.Errors) == 0 || problem.Errors[0].Code != "unknown_field" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
