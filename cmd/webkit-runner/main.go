package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := runCLI(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCLI(args []string, output io.Writer) error {
	if len(args) != 1 || args[0] != "simulate" {
		return fmt.Errorf("usage: webkit-runner simulate")
	}

	exchange := &memoryExchange{offer: exampleOffer()}
	if err := simulateOnce(context.Background(), exchange); err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(exchange.result)
}

func exampleOffer() fixtureOffer {
	return fixtureOffer{
		Target:   expectedTarget(),
		Attempt:  1,
		Task:     "report.nightly",
		Version:  3,
		DayCount: 2,
	}
}

type memoryExchange struct {
	offer  fixtureOffer
	result fixtureResult
}

func (m *memoryExchange) receive(context.Context) (fixtureOffer, error) {
	return m.offer, nil
}

func (m *memoryExchange) report(_ context.Context, result fixtureResult) error {
	m.result = result
	return nil
}
