package main

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestCheckBusHiddenRealSockets(t *testing.T) {
	dir := t.TempDir()
	listening := filepath.Join(dir, "listening")
	ln, err := net.Listen("unix", listening)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	stale := filepath.Join(dir, "stale")
	staleLn, err := net.ListenUnix("unix", &net.UnixAddr{Name: stale, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	staleLn.SetUnlinkOnClose(false)
	staleLn.Close() // the socket file stays, nobody accepts: connection refused

	if err := checkBusHidden([]string{filepath.Join(dir, "missing"), stale}, dialUnixEndpoint); err != nil {
		t.Fatalf("missing and refused endpoints must count as hidden: %v", err)
	}
	err = checkBusHidden([]string{filepath.Join(dir, "missing"), listening}, dialUnixEndpoint)
	if !errors.Is(err, errBusReachable) {
		t.Fatalf("a listening endpoint must be reported, got %v", err)
	}
}

func TestGuardBusStopsWhenAnEndpointBecomesReachable(t *testing.T) {
	var calls atomic.Int32
	dial := func(string) error {
		if calls.Add(1) < 3 {
			return errors.New("permission denied")
		}
		return nil
	}
	stopped := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		guardBus(context.Background(), time.Millisecond, []string{"/run/dbus/system_bus_socket"}, dial, func(err error) { stopped <- err })
	}()
	select {
	case err := <-stopped:
		if !errors.Is(err, errBusReachable) {
			t.Fatalf("stop got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("guard never stopped the runner")
	}
	<-done
}

func TestGuardBusEndsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		guardBus(ctx, time.Millisecond, busEndpoints, func(string) error { return errors.New("hidden") },
			func(err error) { t.Errorf("stop called: %v", err) })
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("guard did not end with its context")
	}
}

func TestBusEndpointsAreTheSystemdOnes(t *testing.T) {
	want := map[string]bool{"/run/dbus/system_bus_socket": true, "/run/systemd/private": true}
	if len(busEndpoints) != len(want) {
		t.Fatalf("busEndpoints = %v", busEndpoints)
	}
	for _, path := range busEndpoints {
		if !want[path] {
			t.Fatalf("unexpected endpoint %s", path)
		}
	}
}
