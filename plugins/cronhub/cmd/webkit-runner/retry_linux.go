package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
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
