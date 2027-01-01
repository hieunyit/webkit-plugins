package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAssignmentCannotIntroduceCommandsOrChangeCatalogVersion(t *testing.T) {
	b := testBinding()
	offer := assignment{attemptRef: testAttempt(b), TaskID: "report.health", TaskVersion: "2.0.0",
		PolicyID: "report-readonly", PolicyVersion: "1.0.0", ExpiresAt: time.Now().Add(time.Minute), MaxRunSeconds: defaultMaxRunSeconds}
	r := runner{config: config{Tasks: []task{{ID: "report.health", Version: "1.0.0", PolicyID: "report-readonly", PolicyVersion: "1.0.0"}}}}
	if got := r.runAssignment(t.Context(), &attemptRecord{Offer: offer}, newAttemptWorker(offer.attemptRef)); got.status != "policy_denied" {
		t.Fatalf("uninstalled version status=%s", got.status)
	}
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		data, _ := json.Marshal(offer)
		var response map[string]any
		_ = json.Unmarshal(data, &response)
		response["command"] = "/usr/bin/id"
		_ = json.NewEncoder(w).Encode(response)
	})
	if _, err := client.claim(t.Context(), nil); err == nil {
		t.Fatal("assignment accepted a remote command field")
	}
}

func TestRedactionPrecedesDurableSpooling(t *testing.T) {
	capture := &logCapture{limit: 1024, patterns: defaultRedaction}
	for _, chunk := range []string{"ready\npass", "word=do-not-store\n", "wkmt_", strings.Repeat("A", 43), "\n"} {
		_, _ = capture.Write([]byte(chunk))
	}
	capture.flush()
	state := &stateStore{dir: t.TempDir()}
	r := runner{state: state}
	record := &attemptRecord{Offer: assignment{attemptRef: testAttempt(testBinding())}}
	if err := r.saveOutcome(record, outcome{status: "succeeded", log: capture.output.String()}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(state.dir, attemptsDir, record.Offer.AttemptID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "do-not-store") || strings.Contains(string(data), "wkmt_") || strings.Count(record.Result.Log, "[REDACTED]") != 2 {
		t.Fatal("unredacted credential reached durable storage")
	}
}

func TestRealEnrollmentRotatesMTLSAndBearerTogether(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root-owned protected state and CA paths")
	}
	dir, err := os.MkdirTemp("/root", "cronhub-enrollment-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	b := testBinding()
	ca, caKey := testCA(t)
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	var generation atomic.Int32
	var heartbeats atomic.Int32
	enrollmentToken := "wken_" + strings.Repeat("A", 43)
	machineToken := func(g int32) string { return "wkmt_" + strings.Repeat(string(rune('A'+4*g)), 43) }
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/unavailable/") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		g := generation.Load()
		if req.URL.Path == "/api/v1/auth/machine-enrollments" {
			if req.Header.Get("Authorization") != "Bearer "+enrollmentToken || len(req.TLS.PeerCertificates) != 0 {
				t.Error("initial enrollment must use its one-time bearer without a machine certificate")
			}
		} else if len(req.TLS.VerifiedChains) == 0 || req.Header.Get("Authorization") != "Bearer "+machineToken(g) {
			t.Error("request did not present the current verified mTLS certificate and machine bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(req.URL.Path, "/heartbeat") {
			heartbeats.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if req.URL.Path != "/api/v1/auth/machine-enrollments" && req.URL.Path != "/api/v1/auth/machine-renewals" {
			t.Error("unexpected endpoint")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var request enrollmentRequest
		if decodeJSON(req.Body, &request) != nil || request.PluginID != "cronhub" || request.RunnerID != b.RunnerID {
			t.Error("incorrect machine exchange body")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		block, _ := pem.Decode([]byte(request.CSR))
		if block == nil {
			t.Error("missing CSR")
			return
		}
		csr, err := x509.ParseCertificateRequest(block.Bytes)
		if err != nil || csr.CheckSignature() != nil {
			t.Error("invalid CSR")
			return
		}
		g = generation.Add(1)
		expires := time.Now().Add(24 * time.Hour)
		_ = json.NewEncoder(w).Encode(enrollmentResponse{
			CertificatePEM: signClient(t, ca, caKey, csr.PublicKey, expires),
			Token:          machineToken(g), ExpiresAt: expires, Generation: int(g), ScopeID: b.ScopeID, Environment: b.Environment,
		})
	}))
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: roots}
	server.StartTLS()
	t.Cleanup(server.Close)
	caPath := filepath.Join(dir, "server-ca.pem")
	if err := os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config{Server: server.URL, RunnerID: b.RunnerID, ScopeID: b.ScopeID, Environment: b.Environment, CA: caPath, StateDir: dir}
	state, err := openStateStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer state.lock.Close()
	if err := enroll(t.Context(), cfg, state, enrollmentToken); err != nil {
		t.Fatal(err)
	}
	first, err := cfg.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	client, err := newAPIClient(cfg, first)
	if err != nil {
		t.Fatal(err)
	}
	r := runner{client: client, state: state, config: cfg}
	defer func() { r.client.http.CloseIdleConnections() }()
	if err := r.client.heartbeat(t.Context(), []heartbeatTask{}); err != nil {
		t.Fatal(err)
	}
	second, err := r.renew(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.client.heartbeat(t.Context(), []heartbeatTask{}); err != nil {
		t.Fatal(err)
	}
	if second.Generation != 2 || second.KeyPEM == first.KeyPEM || second.Token == first.Token || heartbeats.Load() != 2 {
		t.Fatal("rotation did not replace both credentials and continue authenticated calls")
	}
	// A renewal outage keeps the pending marker and the still-valid old credential.
	r.client.origin = server.URL + "/unavailable"
	r.sleep = func(context.Context, time.Duration) error { return nil }
	if _, err := r.renew(t.Context(), second); !errors.Is(err, errRenewalDeferred) {
		t.Fatalf("outage must defer the renewal, got %v", err)
	}
	pending, err := cfg.loadCredentials()
	if err != nil || !pending.RenewalPending {
		t.Fatal("failed renewal did not retain a durable recovery marker")
	}
	if _, err := newAPIClient(cfg, pending); err != nil {
		t.Fatalf("restart must retry the renewal with the old credential: %v", err)
	}
}

func TestMonitorStopsTaskOnControllerCancellationAndLostLease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
		status string
	}{{"cancel", true, "cancelled"}, {"lost-authorization", false, "unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
				if !strings.HasSuffix(req.URL.Path, "/check") {
					t.Error("unexpected monitor operation")
				}
				if !tc.cancel {
					w.WriteHeader(http.StatusForbidden) // the batch is refused, then the single check is
					return
				}
				if strings.HasSuffix(req.URL.Path, "/attempts/check") {
					var body struct {
						Attempts []batchAttempt `json:"attempts"`
					}
					_ = json.NewDecoder(req.Body).Decode(&body)
					_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": protocolVersion, "attempts": []map[string]any{
						{"attempt_id": body.Attempts[0].AttemptID, "canceled": true, "expires_at": time.Now().Add(time.Minute)}}})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"canceled": true, "expires_at": time.Now().Add(time.Minute)})
			})
			r := runner{client: client, config: config{LogLimitBytes: 128}, runTask: func(ctx context.Context, task task, limit int, patterns []*regexp.Regexp) outcome {
				return execute(ctx, task, nil, limit, patterns)
			}}
			w := newAttemptWorker(testAttempt(testBinding()))
			r.register(w)
			w.setStarted(time.Now())
			r.checkRound(t.Context()) // the verdict waits in the worker until the monitor looks
			result := r.monitor(t.Context(), task{Executable: "/usr/bin/sleep", Args: []string{"30"}, WorkingDir: "/", TimeoutSeconds: 10}, w, monitorPlan{leaseExpires: time.Now().Add(time.Minute)})
			if result.status != tc.status {
				t.Fatalf("status=%s, want %s", result.status, tc.status)
			}
		})
	}
}

// A server that knows cancel_signal/1 adds cancel_requested to every item of a batched check answer for a runner that
// advertises it, which this runner always does. The batched answer is decoded strictly, so the member must be known:
// otherwise every batched check fails to decode, no verdict reaches the worker and an operator cancel stops the task
// only at the next lease renewal (409 lease_lost), up to a lease third later.
func TestBatchedCheckWithCancelRequestedStopsTheTask(t *testing.T) {
	var batches, others atomic.Int32
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/v1/cronhub/runners/"+testBinding().RunnerID+"/attempts/check" {
			others.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		batches.Add(1)
		// The exact shape of the server's answer (backend checkAttempts) for an attempt in cancel_requested.
		_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "attempts": []map[string]any{{
			"attempt_id": testAttempt(testBinding()).AttemptID, "canceled": true, "cancel_requested": true,
			"expires_at": time.Now().Add(time.Minute), "ceiling_remaining_seconds": 3600,
		}}})
	})
	if !slices.Contains(advertisedCapabilities(config{}), cancelSignalCapability) {
		t.Fatal("the runner no longer advertises cancel_signal/1; this test assumes it does")
	}
	r := runner{client: client, config: config{LogLimitBytes: 128}, monitorTick: time.Hour, runTask: func(ctx context.Context, task task, limit int, patterns []*regexp.Regexp) outcome {
		return execute(ctx, task, nil, limit, patterns)
	}}
	w := newAttemptWorker(testAttempt(testBinding()))
	r.register(w)
	w.setStarted(time.Now())
	r.checkRound(t.Context()) // the verdict waits in the worker until the monitor looks
	if batches.Load() != 1 || others.Load() != 0 {
		t.Fatalf("%d batched and %d other requests, want one batched check", batches.Load(), others.Load())
	}
	result := r.monitor(t.Context(), task{Executable: "/usr/bin/sleep", Args: []string{"30"}, WorkingDir: "/", TimeoutSeconds: 10}, w,
		monitorPlan{leaseExpires: time.Now().Add(time.Minute)})
	if result.status != "cancelled" {
		t.Fatalf("status=%s, want cancelled: the batched check answer was not delivered", result.status)
	}
}
