package main

import (
	"context"
	"errors"
)

// fixtureExchange is a seam for simulation tests. It defines no wire format.
type fixtureExchange interface {
	receive(context.Context) (fixtureOffer, error)
	report(context.Context, fixtureResult) error
}

type fixtureTarget struct {
	Runner      string
	Scope       string
	Environment string
	Revision    string
}

func expectedTarget() fixtureTarget {
	return fixtureTarget{
		Runner:      "example-runner",
		Scope:       "example-scope",
		Environment: "simulation",
		Revision:    "example-revision",
	}
}

type fixtureOffer struct {
	Target   fixtureTarget
	Attempt  int
	Task     string
	Version  int
	DayCount int
}

type fixtureResult struct {
	Attempt int    `json:"attempt"`
	Status  string `json:"status"`
	Rows    int    `json:"rows,omitempty"`
}

var errFixtureTarget = errors.New("offer does not match the simulated target and attempt")

func simulateOnce(ctx context.Context, exchange fixtureExchange) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	offer, err := exchange.receive(ctx)
	if err != nil {
		return err
	}
	if offer.Target != expectedTarget() || offer.Attempt != 1 {
		return errFixtureTarget
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return exchange.report(ctx, evaluateFixture(offer))
}

func evaluateFixture(offer fixtureOffer) fixtureResult {
	// This report totals a fixed series of invented daily row counts.
	dailyRows := [...]int{3, 5, 2}
	if offer.Task != "report.nightly" || offer.Version != 3 ||
		offer.DayCount < 1 || offer.DayCount > len(dailyRows) {
		return fixtureResult{Attempt: offer.Attempt, Status: "policy_denied"}
	}

	rows := 0
	for _, count := range dailyRows[:offer.DayCount] {
		rows += count
	}
	return fixtureResult{Attempt: offer.Attempt, Status: "succeeded", Rows: rows}
}
