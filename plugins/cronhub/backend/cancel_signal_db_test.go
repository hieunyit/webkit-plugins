package backend

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/google/uuid"
)

// cancelRequested returns the check answer's cancel_requested ("" when the member is absent) and canceled.
func (r *longRunner) cancelRequested(m machineMessage) (field, canceled string) {
	r.h.t.Helper()
	code, body := r.send("check", m)
	if code != 200 {
		r.h.t.Fatalf("check: %d %v", code, body)
	}
	return string(body["cancel_requested"]), string(body["canceled"])
}

// cancel_requested of a check answer is true only for an explicit operator cancel (managed-scripts.md 2.4): a
// revocation and an expired lease answer canceled with cancel_requested false.
func TestCheckCancelRequestedOnlyForOperatorCancel(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("signal", longRunCapability, cancelSignalCapability)
	expect := func(m machineMessage, field, canceled string) {
		t.Helper()
		if f, c := r.cancelRequested(m); f != field || c != canceled {
			t.Fatalf("cancel_requested=%q canceled=%q, want %q %q", f, c, field, canceled)
		}
	}
	// running: false
	jobRun, _ := h.job("running", ptr(3600), r.id)
	h.run(jobRun)
	a, _ := r.claim()
	expect(*a, "false", "false") // claimed
	r.start(*a)
	expect(*a, "false", "false")

	// explicit cancel: true, in the single and the batched answer
	var version int64
	h.scalar(`SELECT version FROM cronhub.execution_attempts WHERE id=$1`, &version, a.Attempt)
	h.call("cancel", a.Attempt, uuid.Nil, `"v`+strconv.FormatInt(version, 10)+`"`, changeRequest{Reason: "stop"}, 200)
	if h.status(a.Attempt) != "cancel_requested" {
		t.Fatalf("status %s", h.status(a.Attempt))
	}
	expect(*a, "true", "true")
	code, items, _ := r.checkBatch(*a)
	if code != 200 || string(items[0]["cancel_requested"]) != "true" || string(items[0]["canceled"]) != "true" {
		t.Fatalf("batched check of a cancelled attempt: %d %v", code, items)
	}

	// revoked (archive): canceled but not an operator cancel
	// (one slot per runner: each case below binds its own)
	r = h.bind("signal-revoked", longRunCapability, cancelSignalCapability)
	jobRev, _ := h.job("revoked", ptr(3600), r.id)
	h.run(jobRev)
	b, _ := r.claim()
	r.start(*b)
	h.exec(`UPDATE cronhub.jobs SET archived_by=$2,archived_at=now(),archive_reason='retired' WHERE id=$1`, jobRev, uuid.New())
	expect(*b, "false", "true")
	code, items, _ = r.checkBatch(*b)
	if code != 200 || string(items[0]["cancel_requested"]) != "false" || string(items[0]["canceled"]) != "true" {
		t.Fatalf("batched check of a revoked attempt: %d %v", code, items)
	}

	// expired lease: canceled but not an operator cancel
	r = h.bind("signal-expired", longRunCapability, cancelSignalCapability)
	jobExp, _ := h.job("expired", ptr(3600), r.id)
	h.run(jobExp)
	c, _ := r.claim()
	r.start(*c)
	h.expireLease(c.Attempt)
	expect(*c, "false", "true")

	// a start is never given the member
	r = h.bind("signal-start", longRunCapability, cancelSignalCapability)
	jobStart, _ := h.job("start", ptr(3600), r.id)
	h.run(jobStart)
	d, _ := r.claim()
	if body := r.start(*d); body["cancel_requested"] != nil {
		t.Fatalf("start answered cancel_requested: %v", body)
	}
}

// A runner that does not advertise cancel_signal/1 gets exactly the replies it had before: it decodes them
// strictly (DisallowUnknownFields) and would refuse an unknown member.
func TestCheckCancelRequestedGatedByCapability(t *testing.T) {
	h := newLongRunHarness(t)
	for name, caps := range map[string][]string{"none": nil, "long_run": {longRunCapability}} {
		r := h.bind("old-"+name, caps...)
		job, _ := h.job("gate-"+name, ptr(3600), r.id)
		h.run(job)
		a, _ := r.claim()
		r.start(*a)
		var version int64
		h.scalar(`SELECT version FROM cronhub.execution_attempts WHERE id=$1`, &version, a.Attempt)
		for step := range 2 {
			code, body := r.send("check", *a)
			if code != 200 {
				t.Fatal(code)
			}
			if _, has := body["cancel_requested"]; has {
				t.Fatalf("%s: check answered cancel_requested to a runner without cancel_signal/1: %v", name, body)
			}
			if string(body["canceled"]) != strconv.FormatBool(step == 1) {
				t.Fatalf("%s step %d: canceled=%s", name, step, body["canceled"])
			}
			if step == 0 {
				h.call("cancel", a.Attempt, uuid.Nil, `"v`+strconv.FormatInt(version, 10)+`"`, changeRequest{Reason: "stop"}, 200)
			}
		}
		code, items, _ := r.checkBatch(*a)
		if code != 200 {
			t.Fatal(code)
		}
		if _, has := items[0]["cancel_requested"]; has {
			var raw map[string]json.RawMessage = items[0]
			t.Fatalf("%s: batched check answered cancel_requested: %v", name, raw)
		}
	}
}
