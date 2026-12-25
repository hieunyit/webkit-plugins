package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"
)

const (
	// A lease is renewed when a third of it has passed (lease/3), so two
	// consecutive failures still leave a third of the lease to retry in.
	renewDivisor = 3

	// A failed renewal is retried sooner than the regular interval, but
	// always inside the lease that is left: never later than half of it.
	renewRetryBase = time.Second
	renewRetryMax  = 15 * time.Second

	// maxTaskTimeout is the largest per-task timeout the catalog accepts: the platform cap (backend
	// ledger.MaxAttemptCeiling). The runner advertises long_run/1, so the server may give it revisions up to the
	// machine cap (execution.max_run_seconds, at most this value). Against a server without the long-run protocol
	// the effective cap stays one hour (see runLimit).
	maxTaskTimeout = 6 * time.Hour
)

// codeNotFound is the stable code of a missing or out-of-scope record. A 404 carrying it is a verdict about the
// attempt; any other 404 means the route itself is absent.
const codeNotFound = "not_found"

// errLeaseLost ends an attempt: the server refused the renewal for good, or
// the lease ran out on the runner clock before a renewal succeeded. The
// process group is killed. A genuine loss is reported as unknown (evidence is
// kept in the spool, a late result can still resolve it). The refusal 409
// lease_lost is also what the server answers once an operator cancel has put
// the attempt in cancel_requested, so for that code alone monitor asks one
// check before it picks the outcome: a confirmed cancel ends cancelled,
// anything else unknown.
var errLeaseLost = errors.New("lease lost")

// errRenewalCancelable marks the errLeaseLost that came from a 409 lease_lost, the answer the server gives an
// attempt in cancel_requested (an explicit operator cancel). Only that refusal is worth one check. Every other
// refusal (lease_expired, lease_limit, renewal_order, not_found, lease_revoked) and the local clock running out stay
// unknown: after a lease_expired the check also answers canceled, which would be a false cancelled.
var errRenewalCancelable = errors.New("renewal refused as lease_lost")

// codeLeaseLost is the refusal code of an attempt whose cancel was requested.
const codeLeaseLost = "lease_lost"

// leaseRenewer keeps one running attempt's lease alive. All time comes from
// the runner's injectable clock, and every deadline is derived from a duration
// the server reports measured from before the request was sent, so the runner
// and server clocks do not need to agree (the same stance as credential
// renewal, which keeps a 1 h margin for skew).
//
// Fencing: each request carries the next renewal number and an event ID that
// stays the same while that number is retried. A repeated request, even after
// a lost response, is answered identically by the server; a stale process with
// an old number is refused.
type leaseRenewer struct {
	r        *runner
	ref      attemptRef
	deadline time.Time
	number   int
	event    string
	nextTry  time.Time
	failures int
	// unsupported: the server has no renewal route (an older release). The lease then simply runs its
	// original term, exactly as before renewal existed.
	unsupported bool
}

func newLeaseRenewer(r *runner, ref attemptRef, deadline time.Time) *leaseRenewer {
	now := r.nowFunc()()
	return &leaseRenewer{r: r, ref: ref, deadline: deadline, nextTry: now.Add(deadline.Sub(now) / renewDivisor)}
}

// step performs the renewal when it is due. It returns errLeaseLost when the
// lease is gone, and reports in changed whether the deadline moved.
func (l *leaseRenewer) step(ctx context.Context, call func(eventID string, number int) (lease, error)) (changed bool, err error) {
	now := l.r.nowFunc()()
	if !now.Before(l.deadline) {
		return false, fmt.Errorf("%w: the lease ended before a renewal succeeded", errLeaseLost)
	}
	if l.unsupported || now.Before(l.nextTry) {
		return false, nil
	}
	if l.event == "" {
		if l.event, err = newEventID(); err != nil {
			return false, err
		}
	}
	granted, err := call(l.event, l.number+1)
	if err == nil {
		l.deadline = granted.deadline(now)
		l.nextTry = now.Add(l.deadline.Sub(now) / renewDivisor)
		l.number++
		l.event, l.failures = "", 0
		return true, nil
	}
	if ctx.Err() != nil {
		return false, nil
	}
	var refused *statusError
	if errors.As(err, &refused) && (refused.status == http.StatusNotFound || refused.status == http.StatusMethodNotAllowed) && refused.code != codeNotFound {
		l.unsupported = true
		log.Printf("the server does not offer lease renewal (status %d); the attempt keeps its original lease", refused.status)
		return false, nil
	}
	if status, definitive := rejected(err); definitive {
		if refused != nil && refused.code == codeLeaseLost {
			return false, fmt.Errorf("%w: %w: the server refused the renewal with status %d: %v", errLeaseLost, errRenewalCancelable, status, err)
		}
		return false, fmt.Errorf("%w: the server refused the renewal with status %d: %v", errLeaseLost, status, err)
	}
	// Network error, 5xx, 429 or a credential problem: not a verdict on the
	// attempt. Retry inside the remaining lease; if it runs out first the
	// next step ends the attempt.
	delay := max(backoffDelay(renewRetryBase, renewRetryMax, l.failures, l.r.jitterFunc()), retryAfterDelay(err, l.r.jitterFunc()))
	l.failures++
	// The cap below is what keeps a Retry-After from ever pushing a renewal past the lease.
	if left := l.deadline.Sub(now); delay > left/2 {
		delay = left / 2
	}
	l.nextTry = now.Add(delay)
	log.Printf("lease renewal %d failed (%v); retrying in %s with %s of the lease left", l.number+1, err, delay.Round(time.Millisecond), l.deadline.Sub(now).Round(time.Second))
	return false, nil
}
