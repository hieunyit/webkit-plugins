package backend

import (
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
	r := h.bind("signal")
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
	r = h.bind("signal-revoked")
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
	r = h.bind("signal-expired")
	jobExp, _ := h.job("expired", ptr(3600), r.id)
	h.run(jobExp)
	c, _ := r.claim()
	r.start(*c)
	h.expireLease(c.Attempt)
	expect(*c, "false", "true")

	// a start is never given the member
	r = h.bind("signal-start")
	jobStart, _ := h.job("start", ptr(3600), r.id)
	h.run(jobStart)
	d, _ := r.claim()
	if body := r.start(*d); body["cancel_requested"] != nil {
		t.Fatalf("start answered cancel_requested: %v", body)
	}
}

// Every runner advertises cancel_signal/1, so check answers always carry cancel_requested, whatever the heartbeat
// capabilities say (a heartbeat without them is answered as if they were there).
func TestCheckAlwaysCarriesCancelRequested(t *testing.T) {
	h := newLongRunHarness(t)
	for name, caps := range map[string][]string{"none": nil, "plain": {"future/1"}} {
		r := h.bind("any-"+name, caps...)
		job, _ := h.job("always-"+name, ptr(3600), r.id)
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
			if string(body["cancel_requested"]) != strconv.FormatBool(step == 1) {
				t.Fatalf("%s step %d: cancel_requested=%s", name, step, body["cancel_requested"])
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
		if string(items[0]["cancel_requested"]) != "true" {
			t.Fatalf("%s: batched check cancel_requested=%s", name, items[0]["cancel_requested"])
		}
	}
}
