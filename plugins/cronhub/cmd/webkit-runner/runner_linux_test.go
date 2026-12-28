package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestRunnerExecutesCatalogTaskAndReplaysOnlyResult(t *testing.T) {
	workdir := t.TempDir()
	state := &stateStore{dir: t.TempDir()}
	b := testBinding()
	offer := assignment{
		attemptRef: testAttempt(b),
		TaskID:     "report.test", TaskVersion: "1.0.0", PolicyID: "report.test.policy", PolicyVersion: "1.1.0",
		ExpiresAt: time.Now().Add(30 * time.Second), MaxRunSeconds: defaultMaxRunSeconds,
	}
	token := "wkmt_" + strings.Repeat("A", 43)
	var mu sync.Mutex
	var calls []string
	var reported resultReport
	var restartedReport resultReport
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.Method != http.MethodPost || req.TLS == nil || len(req.TLS.VerifiedChains) == 0 ||
			req.Header.Get("Authorization") != "Bearer "+token {
			t.Error("expected direct verified mTLS and machine bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body["runner_id"] != b.RunnerID || body["scope_id"] != b.ScopeID ||
			body["environment"] != b.Environment || body["protocol_version"] != float64(protocolVersion) {
			t.Errorf("runner did not send the pinned binding")
		}
		action := filepath.Base(req.URL.Path)
		calls = append(calls, action)
		switch action {
		case "heartbeat":
			// The references, the root mark and the executable digest only (the fixture entry leaves uid at 0, managed-scripts.md 4.3).
			tasks, ok := body["tasks"].([]any)
			if !ok || len(tasks) != 1 {
				t.Error("heartbeat did not advertise the catalog reference")
			} else if ref := tasks[0].(map[string]any); len(ref) != 6 || ref["root"] != true || len(fmt.Sprint(ref["sha256"])) != 64 || ref["task_id"] != offer.TaskID ||
				ref["task_version"] != offer.TaskVersion || ref["policy_id"] != offer.PolicyID ||
				ref["policy_version"] != offer.PolicyVersion {
				t.Error("heartbeat disclosed more than catalog references or advertised an incorrect reference")
			}
			w.WriteHeader(http.StatusNoContent)
		case "claim":
			_ = json.NewEncoder(w).Encode(offer)
		case "start":
			if !validUUID(body["event_id"].(string)) || body["attempt_id"] != offer.AttemptID {
				t.Error("missing durable start identity")
			}
			records, err := state.readAttempts(b)
			if err != nil || len(records) != 1 || records[0].StartEventID != body["event_id"] {
				t.Error("start was requested before spooling the attempt")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"canceled": false, "expires_at": offer.ExpiresAt})
		case "result":
			encoded, _ := json.Marshal(body)
			if reported.EventID == "" {
				_ = json.Unmarshal(encoded, &reported)
				w.WriteHeader(http.StatusServiceUnavailable)
			} else {
				_ = json.Unmarshal(encoded, &restartedReport)
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			t.Errorf("unexpected runner operation %q", action)
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	client.token = token
	// The catalog only advertises executables that pass trustedExecutable, which
	// rejects symlinks. /usr/bin/touch is a symlink on images that ship uutils
	// coreutils (ubuntu-26.04), and a multicall binary cannot be exec'd through
	// its resolved path anyway, so use dash, a real file everywhere. Surface the
	// rejection reason instead of failing later with an opaque heartbeat error.
	const catalogExecutable = "/usr/bin/dash"
	if _, err := trustedExecutable(catalogExecutable); err != nil {
		t.Fatalf("test fixture executable %s is not trusted by the runner: %v", catalogExecutable, err)
	}
	var runs atomic.Int32
	cfg := config{LogLimitBytes: defaultLogBytes, Tasks: []task{{
		ID: offer.TaskID, Version: offer.TaskVersion, PolicyID: offer.PolicyID, PolicyVersion: offer.PolicyVersion,
		Executable: catalogExecutable, Args: []string{"-c", ": > ran-from-catalog"}, WorkingDir: workdir, TimeoutSeconds: 4,
	}}}
	service := runner{
		client: client, state: state, config: cfg,
		runTask: func(ctx context.Context, t task, limit int, patterns []*regexp.Regexp) outcome {
			runs.Add(1)
			return execute(ctx, t, nil, limit, patterns)
		},
	}
	ctx := t.Context()
	// The first pass claims and starts a worker; the main loop does not wait for the run.
	if retry, fatal := service.cycle(ctx); retry != nil || fatal != nil {
		t.Fatalf("claim pass: retry=%v fatal=%v", retry, fatal)
	}
	service.wait()
	retry, fatal := service.cycle(ctx)
	if retry == nil || fatal != nil {
		t.Fatalf("first result was not retained after a failed acknowledgment")
	}
	if _, err := os.Stat(filepath.Join(workdir, "ran-from-catalog")); err != nil {
		t.Fatalf("catalog process did not create its file in the working directory: %v", err)
	}
	// A replacement service sees the durable result before claiming new work.
	restarted := runner{client: client, state: state, config: cfg, runTask: service.runTask}
	retry, fatal = restarted.cycle(ctx)
	if retry != nil || fatal != nil {
		t.Fatalf("durable result replay failed: retry=%v fatal=%v", retry, fatal)
	}
	mu.Lock()
	defer mu.Unlock()
	if runs.Load() != 1 || strings.Join(calls, ",") != "heartbeat,claim,start,result,heartbeat,result" {
		t.Fatalf("unexpected replay behavior: runs=%d operations=%v", runs.Load(), calls)
	}
	if reported.EventID == "" || reported.EventID != restartedReport.EventID ||
		reported.Status != "succeeded" || restartedReport.Status != "succeeded" ||
		reported.ExitCode == nil || *reported.ExitCode != 0 {
		t.Fatalf("completed result was not replayed with its original identity")
	}
	if n := spooled(t, state); n != 0 {
		t.Fatalf("acknowledged spool was not removed: %d records", n)
	}
}

// spooled counts the durable attempt records of a state directory.
func spooled(t *testing.T, state *stateStore) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(state.dir, attemptsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return len(entries)
}

func TestRecoveryReportsUnknownWithoutStartingTask(t *testing.T) {
	b := testBinding()
	state := &stateStore{dir: t.TempDir()}
	offer := assignment{attemptRef: testAttempt(b), TaskID: "report.test", TaskVersion: "1",
		PolicyID: "report.policy", PolicyVersion: "1", ExpiresAt: time.Now().Add(-time.Second), MaxRunSeconds: defaultMaxRunSeconds}
	if err := state.write(attemptFile, &attemptRecord{Offer: offer, StartEventID: testAttempt(b).AttemptID}); err != nil {
		t.Fatal(err)
	}
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		switch filepath.Base(req.URL.Path) {
		case "heartbeat":
		case "result":
			var result resultReport
			if err := json.NewDecoder(req.Body).Decode(&result); err != nil ||
				result.Status != "unknown" || result.AttemptID != offer.AttemptID || !validUUID(result.EventID) {
				t.Error("invalid reconciliation result")
			}
		default:
			t.Errorf("recovery attempted operation %q", req.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	service := runner{
		client: client, state: state,
		runTask: func(context.Context, task, int, []*regexp.Regexp) outcome {
			t.Error("recovery started a subprocess")
			return outcome{status: "failed"}
		},
	}
	if retry, fatal := service.cycle(t.Context()); retry != nil || fatal != nil {
		t.Fatalf("could not reconcile pending attempt: %v %v", retry, fatal)
	}
}

func TestRunnerRejectsCrossScopeAndRedirect(t *testing.T) {
	b := testBinding()
	var intercepted atomic.Bool
	sink := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		intercepted.Store(true)
	}))
	defer sink.Close()
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		if filepath.Base(req.URL.Path) == "heartbeat" {
			http.Redirect(w, req, sink.URL, http.StatusTemporaryRedirect)
			return
		}
		offer := assignment{attemptRef: testAttempt(b), TaskID: "report.test", TaskVersion: "1",
			PolicyID: "report.policy", PolicyVersion: "1", ExpiresAt: time.Now().Add(time.Minute), MaxRunSeconds: defaultMaxRunSeconds}
		offer.ScopeID = "10000000-0000-4000-8000-000000000009"
		_ = json.NewEncoder(w).Encode(offer)
	})
	if _, err := client.claim(t.Context(), nil); err == nil {
		t.Fatal("claim accepted a different scope")
	}
	if err := client.heartbeat(t.Context(), []heartbeatTask{}); err == nil || intercepted.Load() {
		t.Fatal("client followed a machine endpoint redirect")
	}
}

func TestExecutionTimeoutKillsGroupAndRedactsOutput(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	dir := t.TempDir()
	// The task announces its background child through a FIFO, so the test
	// reacts to that event instead of polling the file system.
	fifo := filepath.Join(dir, "ready.fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	ready, err := os.OpenFile(fifo, os.O_RDWR, 0) // read-write never blocks on open
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Close()
	type child struct {
		pidfd int
		err   error
	}
	announced := make(chan child, 1)
	go func() {
		line, err := bufio.NewReader(ready).ReadString('\n')
		pid, convErr := strconv.Atoi(strings.TrimSpace(line))
		if err == nil {
			err = convErr
		}
		if err != nil {
			announced <- child{err: err}
			cancel(err) // fail fast instead of waiting for the task to time out
			return
		}
		// A pidfd becomes readable when the process terminates, so the test can
		// wait for the kill itself rather than poll /proc.
		fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
		if errno != 0 {
			err = errno
		}
		announced <- child{pidfd: int(fd), err: err}
		cancel(errTimedOut)
	}()
	result := execute(ctx, task{
		Executable: "/usr/bin/dash",
		Args:       []string{"-c", "printf 'password=redact-this\nready\n'; sleep 30 & echo $! > ready.fifo; wait"},
		WorkingDir: dir, CaptureOutput: true,
	}, nil, 256, defaultRedaction)
	c := <-announced
	if c.err != nil {
		t.Fatalf("task did not announce its child: %v", c.err)
	}
	if result.status != "timed_out" || !strings.Contains(result.log, "[REDACTED]\nready\n") ||
		strings.Contains(result.log, "redact-this") {
		t.Fatalf("unexpected timeout or redaction result: status=%s", result.status)
	}
	defer syscall.Close(c.pidfd)
	epfd, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(epfd)
	if err := syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, c.pidfd, &syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(c.pidfd)}); err != nil {
		t.Fatal(err)
	}
	// Event wait; the timeout only bounds a failure, it is not a retry delay.
	// EINTR (SIGCHLD, SIGURG preemption) only resumes the same wait against
	// the remaining deadline.
	events := make([]syscall.EpollEvent, 1)
	deadline := time.Now().Add(5 * time.Second)
	for {
		n, err := syscall.EpollWait(epfd, events, int(max(time.Until(deadline), 0).Milliseconds()))
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n != 1 {
			t.Fatalf("child survived process-group termination (n=%d err=%v)", n, err)
		}
		break
	}
	capture := &logCapture{limit: 6, patterns: defaultRedaction}
	_, _ = capture.Write([]byte("ready\npassword=truncated\n"))
	if !capture.truncated || capture.output.String() != "ready\n" {
		t.Fatal("capture emitted partial data above its configured limit")
	}
}

func TestEnrollmentAndRenewalKeepKeysLocal(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	b := testBinding()
	var requests atomic.Int32
	client := testHTTPS(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/machine-enrollments" && r.URL.Path != "/api/v1/auth/machine-renewals" {
			t.Error("unexpected enrollment endpoint")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		request := enrollmentRequest{}
		if err := decodeJSON(r.Body, &request); err != nil || request.RunnerID != b.RunnerID || request.PluginID != "cronhub" {
			t.Error("invalid enrollment request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		block, _ := pem.Decode([]byte(request.CSR))
		if block == nil || block.Type != "CERTIFICATE REQUEST" {
			t.Error("enrollment sent no valid CSR")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		csr, err := x509.ParseCertificateRequest(block.Bytes)
		if err != nil || csr.CheckSignature() != nil || csr.Subject.CommonName != b.RunnerID || len(csr.Extensions) != 0 {
			t.Error("invalid locally generated CSR")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		caCert, caKey := testCA(t)
		expires := time.Now().Add(24 * time.Hour)
		cert := signClient(t, caCert, caKey, csr.PublicKey, expires)
		generation := int(requests.Add(1))
		_ = json.NewEncoder(w).Encode(enrollmentResponse{
			CertificatePEM: cert,
			Token:          "wkmt_" + strings.Repeat("A", 43),
			ExpiresAt:      expires, Generation: generation, ScopeID: b.ScopeID, Environment: b.Environment,
		})
	})
	first, err := exchangeCredentials(t.Context(), state, client, "/api/v1/auth/machine-enrollments", 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := exchangeCredentials(t.Context(), state, client, "/api/v1/auth/machine-renewals", first.Generation)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(state.dir, credentialFile))
	if err != nil || info.Mode().Perm() != 0600 || first.KeyPEM == second.KeyPEM || second.Generation != first.Generation+1 {
		t.Fatal("credential renewal did not atomically install a private fresh key and generation")
	}
}

func testBinding() binding {
	return binding{1, "10000000-0000-4000-8000-000000000001", "10000000-0000-4000-8000-000000000002", "test"}
}

func testAttempt(b binding) attemptRef {
	return attemptRef{b,
		"10000000-0000-4000-8000-000000000003", "10000000-0000-4000-8000-000000000004",
		"10000000-0000-4000-8000-000000000005", "10000000-0000-4000-8000-000000000006"}
}

func testHTTPS(t *testing.T, handler http.HandlerFunc) *apiClient {
	t.Helper()
	ca, caKey := testCA(t)
	cert, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(cert)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair([]byte(signClient(t, ca, caKey, &cert.PublicKey, time.Now().Add(time.Hour))),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	if err != nil {
		t.Fatal(err)
	}
	clientCAs := x509.NewCertPool()
	clientCAs.AddCert(ca)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: clientCAs}
	server.StartTLS()
	t.Cleanup(server.Close)
	serverRoots := x509.NewCertPool()
	serverRoots.AddCert(server.Certificate())
	client := newHTTPClient(serverRoots, []tls.Certificate{pair})
	t.Cleanup(client.CloseIdleConnections)
	return &apiClient{origin: server.URL, runner: testBinding(), http: client}
}

func testCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Runner integration test authority"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func signClient(t *testing.T, ca *x509.Certificate, caKey *ecdsa.PrivateKey, publicKey any, expiry time.Time) string {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: testBinding().RunnerID},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: expiry,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, ca, publicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestTaskUserDropsSupervisorCredentials(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires an isolated root test runtime")
	}
	result := runAsTaskUser(t.Context(), task{
		Executable: "/usr/bin/id", WorkingDir: "/",
		UID: 65534, GID: 65534, CaptureOutput: true,
	}, defaultLogBytes, defaultRedaction)
	if result.status != "succeeded" ||
		!strings.Contains(result.log, "uid=65534") || !strings.Contains(result.log, "gid=65534") ||
		!regexp.MustCompile(`groups=65534(?:\([^)]*\))?\n$`).MatchString(result.log) {
		t.Fatal("catalog process inherited supervisor credentials or supplementary groups")
	}
}

func TestPermanentlyRejectedResultIsRetiredAndClaimingContinues(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnprocessableEntity} {
		state := &stateStore{dir: t.TempDir()}
		b := testBinding()
		ref := testAttempt(b)
		record := attemptRecord{
			Offer:        assignment{attemptRef: ref, TaskID: "t", TaskVersion: "1", PolicyID: "p", PolicyVersion: "1", ExpiresAt: time.Now().Add(time.Minute), MaxRunSeconds: defaultMaxRunSeconds},
			StartEventID: "10000000-0000-4000-8000-0000000000aa",
		}
		record.Result = &resultReport{attemptRef: ref, EventID: "10000000-0000-4000-8000-0000000000bb", Status: "succeeded"}
		if err := state.write(attemptFile, record); err != nil {
			t.Fatal(err)
		}
		var claims atomic.Int32
		client := testHTTPS(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/heartbeat"):
				w.WriteHeader(http.StatusNoContent)
			case strings.HasSuffix(r.URL.Path, "/result"):
				w.WriteHeader(status)
			case strings.HasSuffix(r.URL.Path, "/claim"):
				claims.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}
		})
		service := runner{client: client, state: state, config: config{}}
		if retry, fatal := service.cycle(t.Context()); retry != nil || fatal != nil {
			t.Fatalf("status %d: rejected result must not be retried: retry=%v fatal=%v", status, retry, fatal)
		}
		if n := spooled(t, state); n != 0 {
			t.Fatalf("status %d: rejected attempt still blocks the spool", status)
		}
		entries, err := os.ReadDir(filepath.Join(state.dir, rejectedDir))
		if err != nil || len(entries) != 1 {
			t.Fatalf("status %d: expected one audit copy, got %v %v", status, entries, err)
		}
		var audit rejectedAttempt
		data, _ := os.ReadFile(filepath.Join(state.dir, rejectedDir, entries[0].Name()))
		if json.Unmarshal(data, &audit) != nil || audit.HTTPStatus != status || audit.Record.Offer.AttemptID != ref.AttemptID {
			t.Fatalf("status %d: audit copy is incomplete", status)
		}
		if retry, fatal := service.cycle(t.Context()); retry != nil || fatal != nil || claims.Load() != 1 {
			t.Fatalf("status %d: runner did not continue claiming: %v %v", status, retry, fatal)
		}
	}
}

func TestRetryableReportFailuresKeepTheSpool(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusServiceUnavailable} {
		state := &stateStore{dir: t.TempDir()}
		ref := testAttempt(testBinding())
		record := attemptRecord{
			Offer:        assignment{attemptRef: ref, TaskID: "t", TaskVersion: "1", PolicyID: "p", PolicyVersion: "1", ExpiresAt: time.Now().Add(time.Minute), MaxRunSeconds: defaultMaxRunSeconds},
			StartEventID: "10000000-0000-4000-8000-0000000000aa",
			Result:       &resultReport{attemptRef: ref, EventID: "10000000-0000-4000-8000-0000000000bb", Status: "succeeded"},
		}
		if err := state.write(attemptFile, record); err != nil {
			t.Fatal(err)
		}
		client := testHTTPS(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/heartbeat") {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(status)
		})
		service := runner{client: client, state: state, config: config{}}
		if retry, fatal := service.cycle(t.Context()); retry == nil || fatal != nil {
			t.Fatalf("status %d: result must be retried", status)
		}
		if n := spooled(t, state); n != 1 {
			t.Fatalf("status %d: spool entry lost", status)
		}
	}
}

func TestRejectedAuditCopiesAreBounded(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	ref := testAttempt(testBinding())
	record := attemptRecord{Offer: assignment{attemptRef: ref}}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range maxRejectedCopies + 10 {
		if err := state.writeAttempt(&record); err != nil {
			t.Fatal(err)
		}
		if err := state.reject(record, http.StatusConflict, start.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(state.dir, rejectedDir))
	if len(entries) != maxRejectedCopies {
		t.Fatalf("retention by count not enforced: %d", len(entries))
	}
	// An entry older than the retention window is dropped on the next rejection.
	if err := state.writeAttempt(&record); err != nil {
		t.Fatal(err)
	}
	if err := state.reject(record, http.StatusConflict, start.Add(maxRejectedAge+24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	entries, _ = os.ReadDir(filepath.Join(state.dir, rejectedDir))
	if len(entries) != 1 {
		t.Fatalf("retention by age not enforced: %d", len(entries))
	}
}

func TestFailingCyclesBackOffWithCap(t *testing.T) {
	r := runner{config: config{PollSeconds: 5}, jitter: func() float64 { return 0 }}
	boom := errors.New("boom")
	var got []time.Duration
	for range 12 {
		got = append(got, r.nextDelay(boom))
	}
	if got[0] != 6*time.Second || got[1] != 7*time.Second || got[2] != 9*time.Second || got[11] != 5*time.Second+cycleBackoffMax {
		t.Fatalf("unexpected backoff schedule %v", got)
	}
	if d := r.nextDelay(nil); d != 5*time.Second || r.cycleFailures != 0 {
		t.Fatalf("success must reset the backoff, got %v", d)
	}
}

func TestUnknownReportRefusedBeforeLeaseExpiryIsKeptThenRetired(t *testing.T) {
	state := &stateStore{dir: t.TempDir()}
	ref := testAttempt(testBinding())
	expires := time.Date(2026, 12, 1, 0, 1, 0, 0, time.UTC)
	record := attemptRecord{
		Offer:        assignment{attemptRef: ref, TaskID: "t", TaskVersion: "1", PolicyID: "p", PolicyVersion: "1", ExpiresAt: expires, MaxRunSeconds: defaultMaxRunSeconds},
		StartEventID: "10000000-0000-4000-8000-0000000000aa",
		Result:       &resultReport{attemptRef: ref, EventID: "10000000-0000-4000-8000-0000000000bb", Status: "unknown"},
	}
	if err := state.write(attemptFile, record); err != nil {
		t.Fatal(err)
	}
	var reports atomic.Int32
	accept := atomic.Bool{}
	client := testHTTPS(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/result"):
			reports.Add(1)
			if accept.Load() {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.WriteHeader(http.StatusConflict)
		}
	})
	clock := expires.Add(-30 * time.Second)
	service := runner{client: client, state: state, config: config{}, now: func() time.Time { return clock }}
	spool := filepath.Join(state.dir, attemptsDir, ref.AttemptID+".json")
	retired := func() int { e, _ := os.ReadDir(filepath.Join(state.dir, rejectedDir)); return len(e) }

	// Lease still live: the evidence is kept and the cycle asks for a retry.
	if retry, fatal := service.cycle(t.Context()); retry == nil || fatal != nil {
		t.Fatalf("unknown refused before lease expiry must be retried: retry=%v fatal=%v", retry, fatal)
	}
	if _, err := os.Stat(spool); err != nil || retired() != 0 {
		t.Fatalf("evidence was discarded early: %v", err)
	}
	// Past the lease but inside the grace: still kept.
	clock = expires.Add(unknownRetryGrace - time.Second)
	service.nextHeartbeat = time.Time{}
	if retry, _ := service.cycle(t.Context()); retry == nil {
		t.Fatal("must keep retrying inside the grace after lease expiry")
	}
	// After expiry the server takes the late result.
	accept.Store(true)
	if retry, fatal := service.cycle(t.Context()); retry != nil || fatal != nil {
		t.Fatalf("accepted late report: %v %v", retry, fatal)
	}
	if _, err := os.Stat(spool); !errors.Is(err, os.ErrNotExist) || retired() != 0 {
		t.Fatal("acknowledged unknown report must clear the spool without an audit copy")
	}

	// The wait is bounded: a 409 that persists beyond the grace is retired as before.
	accept.Store(false)
	if err := state.write(attemptFile, record); err != nil {
		t.Fatal(err)
	}
	clock = expires.Add(unknownRetryGrace)
	if retry, fatal := service.cycle(t.Context()); retry != nil || fatal != nil || retired() != 1 {
		t.Fatalf("persistent 409 after the grace must be retired: %v %v %d", retry, fatal, retired())
	}
	if _, err := os.Stat(spool); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("retired attempt still blocks the spool")
	}
}

// sysPidfdOpen is pidfd_open(2); the number is the same on every Linux
// architecture the runner supports (5.3+), and the syscall package omits it.
const sysPidfdOpen = 434
