package main

import (
	"net/http"
	"testing"
	"time"
)

func TestRunnerPollDelayStaysWithinOnePoll(t *testing.T) {
	poll := 5 * time.Second
	for _, u := range []float64{0, 0.3, 0.999999} {
		d := runnerPollDelay(poll, u)
		if d > poll || d < time.Duration(float64(poll)*(1-runnerPollJitter)) {
			t.Fatalf("u=%v: %v", u, d)
		}
	}
}

func TestLoadgenRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	if d := parseRetryAfter("7", now); d != 7*time.Second {
		t.Fatal(d)
	}
	if d := parseRetryAfter(now.Add(9*time.Second).Format(http.TimeFormat), now); d != 9*time.Second {
		t.Fatal(d)
	}
	for _, bad := range []string{"", "-1", "x", now.Add(-time.Hour).Format(http.TimeFormat)} {
		if d := parseRetryAfter(bad, now); d != 0 {
			t.Fatalf("%q: %v", bad, d)
		}
	}
	if d := retryAfterWait(time.Hour, 1); d != time.Duration(float64(retryAfterCap)*(1+retryAfterSpread)) {
		t.Fatal(d)
	}
	if retryAfterWait(0, 1) != 0 {
		t.Fatal("no hint")
	}
}
