package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

const (
	protocolVersion  = 1
	requestTimeout   = 8 * time.Second
	maxResponseBytes = 64 << 10
)

type binding struct {
	ProtocolVersion int    `json:"protocol_version"`
	RunnerID        string `json:"runner_id"`
	ScopeID         string `json:"scope_id"`
	Environment     string `json:"environment"`
}

type attemptRef struct {
	binding
	ExecutionID string `json:"execution_id"`
	TargetID    string `json:"target_id"`
	AttemptID   string `json:"attempt_id"`
	RevisionID  string `json:"revision_id"`
}

type assignment struct {
	attemptRef
	TaskID        string    `json:"task_id"`
	TaskVersion   string    `json:"task_version"`
	PolicyID      string    `json:"policy_id"`
	PolicyVersion string    `json:"policy_version"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func (a assignment) validate(expected binding) error {
	if a.binding != expected || !validUUID(a.ExecutionID) || !validUUID(a.TargetID) ||
		!validUUID(a.AttemptID) || !validUUID(a.RevisionID) || a.ExpiresAt.IsZero() {
		return errors.New("assignment does not match the runner binding or attempt schema")
	}
	if !namePattern.MatchString(a.TaskID) || !namePattern.MatchString(a.PolicyID) ||
		!namePattern.MatchString(a.TaskVersion) || !namePattern.MatchString(a.PolicyVersion) {
		return errors.New("assignment does not identify a versioned task and policy")
	}
	return nil
}

type startRequest struct {
	attemptRef
	EventID string `json:"event_id"`
}

type lease struct {
	Canceled  *bool     `json:"canceled"`
	ExpiresAt time.Time `json:"expires_at"`
	// RemainingSeconds is the lease left on the server clock when it answered a renewal. Other answers omit it.
	RemainingSeconds *int `json:"remaining_seconds,omitempty"`
	// RenewalNo echoes the accepted renewal number (renewal answers only).
	RenewalNo int `json:"renewal_no,omitempty"`
}

// deadline is the runner-clock end of a renewed lease: sent plus the server's remaining time, which is conservative
// by the request latency, so the deadline does not depend on the two clocks agreeing.
func (l lease) deadline(sent time.Time) time.Time {
	return sent.Add(time.Duration(*l.RemainingSeconds) * time.Second)
}

// renewRequest asks to extend the lease. EventID and RenewalNo identify the request: repeating them is safe and
// always answered the same way, and RenewalNo is the fence (the server only accepts the next number).
type renewRequest struct {
	attemptRef
	EventID   string `json:"event_id"`
	RenewalNo int    `json:"renewal_no"`
}

type resultReport struct {
	attemptRef
	EventID      string `json:"event_id"`
	Status       string `json:"status"`
	ExitCode     *int   `json:"exit_code,omitempty"`
	Log          string `json:"log"`
	LogTruncated bool   `json:"log_truncated"`
}

type credentials struct {
	CertificatePEM string    `json:"certificate_pem"`
	KeyPEM         string    `json:"key_pem"`
	Token          string    `json:"token"`
	ExpiresAt      time.Time `json:"expires_at"`
	Generation     int       `json:"generation"`
	RunnerID       string    `json:"runner_id"`
	ScopeID        string    `json:"scope_id"`
	Environment    string    `json:"environment"`
	RenewalPending bool      `json:"renewal_pending,omitempty"`
	// ReenrollRequired is set once the server definitively refused the
	// current credential during renewal; only a fresh enrollment recovers.
	ReenrollRequired bool `json:"reenroll_required,omitempty"`
}

func (c credentials) validate(b binding) (tls.Certificate, error) {
	if c.ReenrollRequired {
		return tls.Certificate{}, fmt.Errorf("%w: the server refused the runner credential during renewal", errReenrollRequired)
	}
	if c.RunnerID != b.RunnerID || c.ScopeID != b.ScopeID || c.Environment != b.Environment ||
		c.Generation < 1 || !validToken(c.Token, "wkmt_") || !time.Now().Before(c.ExpiresAt) {
		return tls.Certificate{}, errors.New("runner credentials are expired or invalid for this binding")
	}
	cert, err := tls.X509KeyPair([]byte(c.CertificatePEM), []byte(c.KeyPEM))
	if err != nil {
		return tls.Certificate{}, errors.New("invalid runner client certificate or key")
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	now := time.Now()
	if err != nil || leaf.Subject.CommonName != b.RunnerID ||
		now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return tls.Certificate{}, errors.New("runner client certificate does not match the current binding")
	}
	return cert, nil
}

func validToken(token, prefix string) bool {
	if !strings.HasPrefix(token, prefix) {
		return false
	}
	data := strings.TrimPrefix(token, prefix)
	if len(data) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(data)
	return err == nil && len(decoded) == 32
}

type apiClient struct {
	origin string
	runner binding
	http   *http.Client
	token  string
	// capabilities are advertised in every heartbeat (only when configured; an old server rejects the field).
	capabilities []string
}

func (c config) binding() binding {
	return binding{protocolVersion, c.RunnerID, c.ScopeID, c.Environment}
}

func (c config) roots() (*x509.CertPool, error) {
	if c.CA == "" {
		return nil, nil
	}
	data, err := readTrustedFile(c.CA, maxResponseBytes, false)
	if err != nil {
		return nil, fmt.Errorf("read server CA: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid server CA")
	}
	return roots, nil
}

func newHTTPClient(roots *x509.CertPool, certificates []tls.Certificate) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, Certificates: certificates},
			TLSHandshakeTimeout:    requestTimeout,
			MaxResponseHeaderBytes: maxResponseBytes,
			MaxIdleConnsPerHost:    1,
			IdleConnTimeout:        30 * time.Second,
		},
		Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func newAPIClient(c config, creds credentials) (*apiClient, error) {
	roots, err := c.roots()
	if err != nil {
		return nil, err
	}
	cert, err := creds.validate(c.binding())
	if err != nil {
		return nil, err
	}
	client := &apiClient{origin: strings.TrimSuffix(c.Server, "/"), runner: c.binding(), http: newHTTPClient(roots, []tls.Certificate{cert}), token: creds.Token}
	if c.LocalSchedule {
		client.capabilities = []string{localCapability}
	}
	return client, nil
}

func (a *apiClient) claim(ctx context.Context) (*assignment, error) {
	var offer assignment
	status, err := a.post(ctx, a.runnerPath()+"/claim", a.runner, &offer, http.StatusOK, http.StatusNoContent)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	if err := offer.validate(a.runner); err != nil {
		return nil, err
	}
	return &offer, nil
}

func (a *apiClient) heartbeat(ctx context.Context, tasks []taskKey) error {
	body := struct {
		binding
		Tasks        []taskKey `json:"tasks"`
		Capabilities []string  `json:"capabilities,omitempty"`
	}{a.runner, tasks, a.capabilities}
	_, err := a.post(ctx, a.runnerPath()+"/heartbeat", body, nil, http.StatusNoContent)
	return err
}

func (a *apiClient) start(ctx context.Context, ref attemptRef, eventID string) (lease, error) {
	return a.readLease(ctx, ref, "start", startRequest{ref, eventID})
}

func (a *apiClient) renew(ctx context.Context, ref attemptRef, eventID string, number int) (lease, error) {
	active, err := a.readLease(ctx, ref, "renew", renewRequest{ref, eventID, number})
	if err == nil && (active.RemainingSeconds == nil || *active.RemainingSeconds < 1) {
		err = errors.New("invalid lease renewal response")
	}
	return active, err
}

func (a *apiClient) check(ctx context.Context, ref attemptRef) (lease, error) {
	return a.readLease(ctx, ref, "check", ref)
}

func (a *apiClient) readLease(ctx context.Context, ref attemptRef, operation string, payload any) (lease, error) {
	var active lease
	_, err := a.post(ctx, a.attemptPath(ref, operation), payload, &active, http.StatusOK)
	// A renewal answers no canceled flag: refusal is an error status.
	if err == nil && operation != "renew" && (active.Canceled == nil || active.ExpiresAt.IsZero()) {
		err = errors.New("invalid lease response")
	}
	return active, err
}

func (a *apiClient) report(ctx context.Context, report resultReport) error {
	_, err := a.post(ctx, a.attemptPath(report.attemptRef, "result"), report, nil, http.StatusNoContent)
	return err
}

// localSync reports what the runner holds and receives its grants (docs/architecture/local-mode.md).
func (a *apiClient) localSync(ctx context.Context, holdings []localHolding) (localSyncReply, error) {
	body := struct {
		binding
		Holdings []localHolding `json:"holdings"`
	}{a.runner, holdings}
	var reply localSyncReply
	if _, err := a.post(ctx, a.runnerPath()+"/local/sync", body, &reply, http.StatusOK); err != nil {
		return reply, err
	}
	if reply.ProtocolVersion != protocolVersion || reply.ServerTime.IsZero() {
		return reply, errors.New("invalid local sync response")
	}
	return reply, nil
}

func (a *apiClient) localReport(ctx context.Context, report localReport) error {
	var reply localReportReply
	_, err := a.post(ctx, a.runnerPath()+"/local/report", report, &reply, http.StatusOK)
	return err
}

func (a *apiClient) runnerPath() string {
	return "/api/v1/cronhub/runners/" + a.runner.RunnerID
}

func (a *apiClient) attemptPath(ref attemptRef, operation string) string {
	return a.runnerPath() + "/attempts/" + ref.AttemptID + "/" + operation
}

func (a *apiClient) post(ctx context.Context, path string, payload, response any, accepted ...int) (int, error) {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.origin+path, &body)
	if err != nil {
		return 0, errors.New("invalid HTTPS endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		var op *net.OpError
		return 0, &transportError{beforeSend: errors.As(err, &op) && op.Op == "dial"}
	}
	defer resp.Body.Close()
	for _, code := range accepted {
		if resp.StatusCode != code {
			continue
		}
		if response == nil || code == http.StatusNoContent {
			return code, nil
		}
		data, err := readBounded(resp.Body, maxResponseBytes)
		if err != nil || decodeJSON(bytes.NewReader(data), response) != nil {
			return 0, &bodyError{}
		}
		return code, nil
	}
	// The problem body carries the stable error code; keep it for the log, never trust it for a decision.
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	var problem struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(head, &problem)
	if !namePattern.MatchString(problem.Code) {
		problem.Code = ""
	}
	return 0, &statusError{status: resp.StatusCode, code: problem.Code}
}

func newEventID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = bytes[6]&0x0f | 0x40
	bytes[8] = bytes[8]&0x3f | 0x80
	encoded := hex.EncodeToString(bytes[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

func (c config) loadCredentials() (credentials, error) {
	var creds credentials
	data, err := readTrustedFile(filepath.Join(c.StateDir, credentialFile), maxResponseBytes, true)
	if err != nil {
		return creds, fmt.Errorf("read enrolled credentials: %w", err)
	}
	if err := decodeJSON(bytes.NewReader(data), &creds); err != nil {
		return creds, errors.New("invalid enrolled credentials file")
	}
	return creds, nil
}
