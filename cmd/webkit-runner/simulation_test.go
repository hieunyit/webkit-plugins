package main

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestSimulationCatalog(t *testing.T) {
	for _, test := range []struct {
		name     string
		task     string
		version  int
		dayCount int
		status   string
		rows     int
	}{
		{"minimum", "report.nightly", 3, 1, "succeeded", 3},
		{"maximum", "report.nightly", 3, 3, "succeeded", 10},
		{"unknown task", "other.task", 3, 2, "policy_denied", 0},
		{"executable path", "/bin/sh", 3, 2, "policy_denied", 0},
		{"older version", "report.nightly", 2, 2, "policy_denied", 0},
		{"newer version", "report.nightly", 4, 2, "policy_denied", 0},
		{"missing day count", "report.nightly", 3, 0, "policy_denied", 0},
		{"negative day count", "report.nightly", 3, -1, "policy_denied", 0},
		{"excess days", "report.nightly", 3, 4, "policy_denied", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			offer := exampleOffer()
			offer.Task, offer.Version, offer.DayCount = test.task, test.version, test.dayCount
			exchange := &fakeExchange{offer: offer}
			if err := simulateOnce(t.Context(), exchange); err != nil {
				t.Fatal(err)
			}
			want := fixtureResult{Attempt: offer.Attempt, Status: test.status, Rows: test.rows}
			if exchange.reportCalls != 1 || exchange.result != want {
				t.Fatalf("reported %d times with %+v, want one report with %+v", exchange.reportCalls, exchange.result, want)
			}
		})
	}
}

func TestSimulationRejectsMismatchedOffer(t *testing.T) {
	for name, change := range map[string]func(*fixtureOffer){
		"runner":      func(o *fixtureOffer) { o.Target.Runner = "another-runner" },
		"scope":       func(o *fixtureOffer) { o.Target.Scope = "another-scope" },
		"environment": func(o *fixtureOffer) { o.Target.Environment = "prod" },
		"revision":    func(o *fixtureOffer) { o.Target.Revision = "stale-revision" },
		"attempt":     func(o *fixtureOffer) { o.Attempt = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			offer := exampleOffer()
			change(&offer)
			exchange := &fakeExchange{offer: offer}
			if err := simulateOnce(t.Context(), exchange); !errors.Is(err, errFixtureTarget) {
				t.Fatalf("got %v, want fixture target mismatch", err)
			}
			if exchange.reportCalls != 0 {
				t.Fatal("reported a result for a mismatched offer")
			}
		})
	}
}

func TestSimulationDoesNotRetryExchange(t *testing.T) {
	lost := errors.New("fixture exchange interrupted")
	for _, test := range []struct {
		name        string
		receiveErr  error
		reportErr   error
		wantReports int
	}{
		{"receive failure", lost, nil, 0},
		{"receipt lost", nil, lost, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			exchange := &fakeExchange{offer: exampleOffer(), receiveErr: test.receiveErr, reportErr: test.reportErr}
			if err := simulateOnce(t.Context(), exchange); !errors.Is(err, lost) {
				t.Fatalf("got %v, want interrupted exchange", err)
			}
			if exchange.receiveCalls != 1 || exchange.reportCalls != test.wantReports {
				t.Fatalf("got %d receives and %d reports, want one receive and %d reports", exchange.receiveCalls, exchange.reportCalls, test.wantReports)
			}
		})
	}
}

func TestSimulationCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	exchange := &fakeExchange{offer: exampleOffer(), onReceive: cancel}
	if err := simulateOnce(ctx, exchange); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v after cancel during receive", err)
	}
	if exchange.receiveCalls != 1 || exchange.reportCalls != 0 {
		t.Fatalf("got %d receives and %d reports after cancel", exchange.receiveCalls, exchange.reportCalls)
	}
	if err := simulateOnce(ctx, exchange); !errors.Is(err, context.Canceled) || exchange.receiveCalls != 1 {
		t.Fatalf("got %v and %d receives with a cancelled context", err, exchange.receiveCalls)
	}
}

func TestCLI(t *testing.T) {
	var output bytes.Buffer
	if err := runCLI([]string{"simulate"}, &output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "{\"attempt\":1,\"status\":\"succeeded\",\"rows\":8}\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, args := range [][]string{nil, {"run"}, {"simulate", "--url=https://example.test"}} {
		output.Reset()
		if err := runCLI(args, &output); err == nil || output.Len() != 0 {
			t.Fatalf("unsupported arguments %v produced %q and %v", args, output.String(), err)
		}
	}
}

type fakeExchange struct {
	offer        fixtureOffer
	result       fixtureResult
	receiveErr   error
	reportErr    error
	onReceive    func()
	receiveCalls int
	reportCalls  int
}

func (f *fakeExchange) receive(context.Context) (fixtureOffer, error) {
	f.receiveCalls++
	if f.onReceive != nil {
		f.onReceive()
	}
	return f.offer, f.receiveErr
}

func (f *fakeExchange) report(_ context.Context, result fixtureResult) error {
	f.reportCalls++
	f.result = result
	return f.reportErr
}
