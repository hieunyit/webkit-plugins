package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
)

// systemd lets any uid 0 client start, stop or replace units, whatever its capability set. The shipped unit hides
// these endpoints from the runner (webkit-runner.service); the runner checks at start and then periodically that it
// really cannot reach them, because an override can drop the lines and a hidden path can come back into the runner's
// mount namespace (a mask on a file that its daemon later re-creates). Exiting lets Restart= rebuild the namespace.
var busEndpoints = []string{"/run/dbus/system_bus_socket", "/run/systemd/private"}

const (
	busCheckInterval = 30 * time.Second
	// exitBusReachable: an endpoint became reachable while running; a restart builds a fresh namespace.
	exitBusReachable = 6
	// exitBusReachableAtStart: reachable in a namespace systemd has just built, so the unit (an override) does not
	// hide it and a restart cannot help; the unit lists it in RestartPreventExitStatus=.
	exitBusReachableAtStart = 7
)

var (
	errBusReachable        = errors.New("the runner can reach a systemd unit-management endpoint")
	errBusReachableAtStart = errors.New("the runner can reach a systemd unit-management endpoint at start")
)

// reachableBusEndpoint returns the first endpoint that accepts a connection, or "". Any failure to connect (the path
// is hidden, missing, refused) counts as not reachable.
func reachableBusEndpoint(endpoints []string, dial func(path string) error) string {
	for _, path := range endpoints {
		if dial(path) == nil {
			return path
		}
	}
	return ""
}

func dialUnixEndpoint(path string) error {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return err
	}
	return conn.Close()
}

// checkBusHidden reports a reachable endpoint wrapped in kind (errBusReachableAtStart or errBusReachable).
func checkBusHidden(endpoints []string, dial func(string) error, kind error) error {
	if path := reachableBusEndpoint(endpoints, dial); path != "" {
		return fmt.Errorf("%w (%s): webkit-runner.service must hide /run/dbus and /run/systemd "+
			"(InaccessiblePaths=, TemporaryFileSystem=, see the README); remove any override that drops them", kind, path)
	}
	return nil
}

// guardBus checks every interval until ctx ends and calls stop with the error once an endpoint is reachable.
func guardBus(ctx context.Context, interval time.Duration, endpoints []string, dial func(string) error, stop func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := checkBusHidden(endpoints, dial, errBusReachable); err != nil {
				stop(err)
				return
			}
		}
	}
}
