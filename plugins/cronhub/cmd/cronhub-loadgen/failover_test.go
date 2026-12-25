package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A runner that failed over after a transport error must go back to its home replica once the home replica is up
// again; otherwise one chaos restart leaves the whole fleet on one replica. No clock: the return is counted in
// answered requests.
func TestRunnerReturnsHomeAfterHomeRecovers(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	home := httptest.NewServer(ok)
	other := httptest.NewServer(ok)
	defer other.Close()
	homeAddr := home.Listener.Addr().String()

	w := &world{rec: newRecorder(), endpoints: []string{home.URL, other.URL}}
	r := newFake(w, 0, profFast, "r0", "s", "e", "")
	r.client = &http.Client{}
	if r.home != 0 || r.ep != 0 {
		t.Fatalf("home %d ep %d, want 0 0", r.home, r.ep)
	}
	call := func() *callError {
		_, cerr := r.post(context.Background(), "heartbeat", "/x", map[string]string{}, nil, http.StatusNoContent)
		return cerr
	}

	home.Close() // the replica goes down
	if cerr := call(); cerr == nil {
		t.Fatal("request to the stopped home replica succeeded")
	}
	if r.ep != 1 {
		t.Fatalf("ep after transport error = %d, want 1", r.ep)
	}

	// The home replica comes back on the same address.
	l, err := net.Listen("tcp", homeAddr)
	if err != nil {
		t.Skipf("cannot re-listen on %s: %v", homeAddr, err)
	}
	back := httptest.NewUnstartedServer(ok)
	back.Listener.Close()
	back.Listener = l
	back.Start()
	defer back.Close()

	for i := 0; i < homeRetryAfter-1; i++ {
		if cerr := call(); cerr != nil {
			t.Fatal(cerr)
		}
		if r.ep != 1 {
			t.Fatalf("returned home after %d answers, want %d", i+1, homeRetryAfter)
		}
	}
	if cerr := call(); cerr != nil {
		t.Fatal(cerr)
	}
	if r.ep != 0 {
		t.Fatalf("ep = %d after %d answers on the fallback, want home 0", r.ep, homeRetryAfter)
	}
	if cerr := call(); cerr != nil || r.ep != 0 {
		t.Fatalf("request to recovered home: err %v ep %d", cerr, r.ep)
	}
}

// If home is still down when the runner retries it, the runner moves on again and counts afresh.
func TestRunnerHomeRetryFailsAndFallsBack(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	home := httptest.NewServer(ok)
	other := httptest.NewServer(ok)
	defer other.Close()
	w := &world{rec: newRecorder(), endpoints: []string{home.URL, other.URL}}
	r := newFake(w, 0, profFast, "r0", "s", "e", "")
	r.client = &http.Client{}
	home.Close()
	call := func() *callError {
		_, cerr := r.post(context.Background(), "heartbeat", "/x", map[string]string{}, nil, http.StatusNoContent)
		return cerr
	}
	_ = call()
	for i := 0; i < homeRetryAfter; i++ {
		_ = call()
	}
	if r.ep != 0 {
		t.Fatalf("ep = %d, want a home retry", r.ep)
	}
	if call() == nil || r.ep != 1 || r.fallbackOK != 0 {
		t.Fatalf("failed home retry: ep %d fallbackOK %d, want 1 0", r.ep, r.fallbackOK)
	}
}
