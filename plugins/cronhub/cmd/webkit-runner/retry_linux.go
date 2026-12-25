package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// transportError is a failure to obtain any HTTP response. beforeSend is true
// only for dial failures, where the request provably never reached the server.
type transportError struct{ beforeSend bool }

func (e *transportError) Error() string { return "HTTPS request failed" }

// bodyError is a response whose status was accepted but whose body was unusable.
type bodyError struct{}

func (e *bodyError) Error() string { return "invalid HTTPS response body" }

// statusError is a complete HTTP response with an unaccepted status.
type statusError struct {
	status int
	// code is the stable problem code of the answer, empty when absent.
	code string
	// unknownField: the answer names a field the server does not know (errors[].code unknown_field), which is how a
	// server that predates a request field refuses it.
	unknownField bool
	// reasonNotInEnum: the answer refuses the value of /reason as outside the enum (errors[] pointer /reason, code
	// not_in_enum), which is how a server that predates a reason value refuses it.
	reasonNotInEnum bool
	// retryAfter is the server's Retry-After (seconds or HTTP-date) on a 429 or 503, zero when absent or invalid.
	retryAfter time.Duration
}

func (e *statusError) Error() string {
	if e.code != "" {
		return "unexpected HTTPS response status " + strconv.Itoa(e.status) + " (" + e.code + ")"
	}
	return "unexpected HTTPS response status " + strconv.Itoa(e.status)
}

// retryable reports whether repeating the same request can still succeed:
// network failures, 408, 429 and 5xx. Every other status is a definite answer.
func retryable(err error) bool {
	var transport *transportError
	var body *bodyError
	var status *statusError
	switch {
	case errors.As(err, &transport), errors.As(err, &body):
		return true
	case errors.As(err, &status):
		return status.status == http.StatusRequestTimeout || status.status == http.StatusTooManyRequests ||
			status.status >= 500
	}
	return false
}

// responseMayBeLost reports whether the server may have processed a request
// whose response never arrived.
func responseMayBeLost(err error) bool {
	var transport *transportError
	var body *bodyError
	return errors.As(err, &body) || errors.As(err, &transport) && !transport.beforeSend
}

// rejected reports whether the server permanently refused a report: a complete
// 4xx answer other than 401 (credential problem, not an attempt problem),
// 408 and 429.
func rejected(err error) (int, bool) {
	var status *statusError
	if errors.As(err, &status) && status.status >= 400 && status.status < 500 &&
		status.status != http.StatusUnauthorized && status.status != http.StatusRequestTimeout &&
		status.status != http.StatusTooManyRequests {
		return status.status, true
	}
	return 0, false
}

// backoffDelay is exponential backoff capped at max with up to 50% jitter
// subtracted, so concurrent runners do not retry in lockstep.
func backoffDelay(base, max time.Duration, attempt int, jitter func() float64) time.Duration {
	delay := max
	if attempt < 30 && base<<attempt < max {
		delay = base << attempt
	}
	return delay - time.Duration(float64(delay/2)*jitter())
}

func randomJitter() float64 { return rand.Float64() }

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

const (
	// pollJitterFraction: a regular poll waits poll*(1-f*jitter), so it is never longer than the poll interval and
	// runners that started together drift apart instead of claiming in the same second after every tick.
	pollJitterFraction = 0.2
	// retryAfterCap bounds what a Retry-After can ask of the runner; retryAfterSpread is the share added on top as jitter,
	// so runners refused together do not come back together.
	retryAfterCap    = 30 * time.Second
	retryAfterSpread = 0.25
	// retryAfterMaxHeader bounds the header read (a longer value is not a delay).
	retryAfterMaxHeader = 64
)

// parseRetryAfter reads a Retry-After header: whole seconds or an HTTP-date, relative to now. An absent, invalid,
// negative or past value is zero (no hint). The result is not capped here.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > retryAfterMaxHeader {
		return 0
	}
	if secs, err := strconv.ParseUint(value, 10, 31); err == nil {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// retryAfterDelay is the wait a 429 or 503 with Retry-After asks for, capped at retryAfterCap and spread by up to
// retryAfterSpread of itself; zero when err carries no such hint. At most retryAfterCap*(1+retryAfterSpread).
func retryAfterDelay(err error, jitter func() float64) time.Duration {
	var status *statusError
	if !errors.As(err, &status) || status.retryAfter <= 0 ||
		status.status != http.StatusTooManyRequests && status.status != http.StatusServiceUnavailable {
		return 0
	}
	d := min(status.retryAfter, retryAfterCap)
	return d + time.Duration(float64(d)*retryAfterSpread*jitter())
}

// pollDelay is one regular poll interval with its jitter: in [poll*(1-pollJitterFraction), poll].
func pollDelay(poll time.Duration, jitter func() float64) time.Duration {
	return poll - time.Duration(float64(poll)*pollJitterFraction*jitter())
}
