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
	"log"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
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
	// MaxRunSeconds is the revision's run maximum and CeilingRemainingSeconds the seconds left to the server's lease
	// ceiling when it answered. A server that knows long_run/1 sends both to a runner that advertises it; an older
	// one sends neither (docs/architecture/managed-scripts.md 2.1, 2.6).
	MaxRunSeconds           int  `json:"max_run_seconds,omitempty"`
	CeilingRemainingSeconds *int `json:"ceiling_remaining_seconds,omitempty"`
	// A script revision (managed_script/1, managed-scripts.md 6.9): no task_id/task_version, but the pinned script
	// version, the account and the effective arguments of this execution. JobID and ScheduledFor are sent to a
	// managed_script/1 runner for every claim (the launcher's allow_root.job_ids check, CRONHUB_SCHEDULED_FOR).
	TaskKind     string          `json:"task_kind,omitempty"`
	Script       *scriptRef      `json:"script,omitempty"`
	RunAs        string          `json:"run_as,omitempty"`
	Arguments    json.RawMessage `json:"arguments,omitempty"`
	JobID        string          `json:"job_id,omitempty"`
	ScheduledFor *time.Time      `json:"scheduled_for,omitempty"`
	// MemoryMax is the job's own memory limit in bytes (script revisions only). A server sends it only to a runner that
	// advertises memory_max/1; the launcher applies min(MemoryMax, the machine cap).
	MemoryMax *int64 `json:"memory_max,omitempty"`
}

// scriptRef pins a script version: its id, the SHA-256 of its content (hex), its interpreter and size.
type scriptRef struct {
	VersionID   string `json:"version_id"`
	SHA256      string `json:"sha256"`
	Interpreter string `json:"interpreter"`
	Size        int    `json:"size"`
}

const (
	taskKindScript = "script"
	maxScriptBytes = 256 << 10
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s *scriptRef) validate() error {
	if s == nil || !validUUID(s.VersionID) || !sha256Hex.MatchString(s.SHA256) || s.Size < 1 || s.Size > maxScriptBytes {
		return errors.New("invalid script reference")
	}
	if _, ok := scriptInterpreters[s.Interpreter]; !ok {
		return errors.New("unknown script interpreter")
	}
	return nil
}

func (a assignment) script() bool { return a.TaskKind == taskKindScript }

// memoryMax is the job's memory limit in bytes, 0 when the revision has none.
func (a assignment) memoryMax() uint64 {
	if a.MemoryMax == nil {
		return 0
	}
	return uint64(*a.MemoryMax)
}

func (a assignment) validate(expected binding) error {
	if a.binding != expected || !validUUID(a.ExecutionID) || !validUUID(a.TargetID) ||
		!validUUID(a.AttemptID) || !validUUID(a.RevisionID) || a.ExpiresAt.IsZero() {
		return errors.New("assignment does not match the runner binding or attempt schema")
	}
	if !namePattern.MatchString(a.PolicyID) || !namePattern.MatchString(a.PolicyVersion) {
		return errors.New("assignment does not identify a versioned policy")
	}
	if a.JobID != "" && !validUUID(a.JobID) {
		return errors.New("assignment carries an invalid job id")
	}
	switch a.TaskKind {
	case "":
		if !namePattern.MatchString(a.TaskID) || !namePattern.MatchString(a.TaskVersion) || a.Script != nil || a.RunAs != "" || a.Arguments != nil {
			return errors.New("assignment does not identify a versioned task")
		}
	case taskKindScript:
		if a.TaskID != "" || a.TaskVersion != "" || a.Script.validate() != nil || (a.RunAs != runAsRoot && !accountNamePattern.MatchString(a.RunAs)) || a.RunAs == runAsCatalog {
			return errors.New("assignment does not identify a script version and account")
		}
		if _, err := parseArguments(a.Arguments); err != nil {
			return err
		}
	default:
		return errors.New("assignment has an unknown task kind")
	}
	if a.MemoryMax != nil && (!a.script() || *a.MemoryMax < minJobMemory || *a.MemoryMax > maxJobMemory) {
		return errors.New("assignment carries an invalid memory limit")
	}
	if a.MaxRunSeconds != 0 && (a.MaxRunSeconds < minMaxRunSeconds || a.MaxRunSeconds > defaultMaxRunSeconds) ||
		a.CeilingRemainingSeconds != nil && *a.CeilingRemainingSeconds < 0 {
		return errors.New("assignment carries an invalid run maximum or ceiling")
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
	// CancelRequested is true only for an explicit operator cancel (the attempt is in cancel_requested), where canceled
	// is also true for a revocation, an expired lease and an ended attempt. Check answers only; sent by a server that
	// knows cancel_signal/1 to a runner that advertises it, nil from any other server.
	CancelRequested *bool `json:"cancel_requested,omitempty"`
	// RemainingSeconds is the lease left on the server clock when it answered a renewal. Other answers omit it.
	RemainingSeconds *int `json:"remaining_seconds,omitempty"`
	// RenewalNo echoes the accepted renewal number (renewal answers only).
	RenewalNo int `json:"renewal_no,omitempty"`
	// CeilingRemainingSeconds is the time left to the server's lease ceiling on its clock (start and check answers of a
	// server that knows long_run/1). The runner kills the task a minute before it, on its own clock.
	CeilingRemainingSeconds *int `json:"ceiling_remaining_seconds,omitempty"`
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
	// Reason says why (kill_switch, launcher_unavailable); a server before 0.6 R3 does not know the field (see report).
	Reason string `json:"reason,omitempty"`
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
	// capabilities and profile are advertised in the heartbeat. A server that does not know them rejects the field
	// with 422, so the heartbeat steps down (see heartbeat) and proto remembers the level that worked.
	capabilities []string
	profile      *heartbeatProfile
	// advertise, when set, gives the capabilities and profile of each heartbeat instead of the fixed ones: managed
	// scripts and root are advertised only while the launcher works and no kill switch is on (managed-scripts.md 4.4).
	advertise func() ([]string, *heartbeatProfile)
	// noReason: the server refused the reason field of a result or Local report (a release before it existed).
	noReason atomic.Bool
	// noConfigRefused: the server knows the reason field but refused the value config_refused as outside its enum (a
	// release before migration 00030): that one value is then reported as a result without a reason.
	noConfigRefused atomic.Bool
	proto           atomic.Int32
	// reprobeAt (unix nanoseconds) is when a runner that stepped down tries the full heartbeat again; clock replaces
	// time.Now in tests.
	reprobeAt atomic.Int64
	clock     func() time.Time
	// noRunAs: the server refused run_as on a Local report (a release before local_run_as/1); reports go without it.
	noRunAs atomic.Bool
	// noBatchCheck: the server has no batched check route; checks go one attempt at a time.
	noBatchCheck atomic.Bool
}

// Heartbeat protocol levels, from the newest to the oldest server this runner still talks to.
const (
	protoRootWithheld  = iota // profile.root_withheld and root_withheld/1 (managed-scripts.md 4.3, why root is withheld), with the digest level
	protoCatalogDigest        // executable digests on catalog entries and catalog_digest/1 (managed-scripts.md 4.3), with the root level
	protoRootCatalog          // root flags on catalog entries and catalog_root/1 (managed-scripts.md 4.3), with the full level
	protoFull                 // capabilities and profile (a server with the 0.6 slots protocol)
	protoCapabilities         // capabilities only (a 0.6 server before the slots protocol, or 0.4/0.5 with local mode)
	protoBare                 // neither (a server older than local mode)
)

// rootWithheldCapability says that this heartbeat tells why the machine withholds root work (profile.root_withheld,
// present only while it does). It is sent at protoRootWithheld only, so a server never reads the absence of the member
// from a heartbeat that stepped down: without the capability the center knows it was not told.
const rootWithheldCapability = "root_withheld/1"

// Reasons a runner that opted in to root withholds it while its launcher works (heartbeatProfile.RootWithheld). A
// launcher that is down is not one of them: profile.launcher false says that, and has its own incident.
const (
	rootWithheldMemoryCap = "memory_cap_unknown"
	rootWithheldDenyRoot  = "deny_root"
	rootWithheldRootDir   = "root_dir_refused"
)

// catalogDigestCapability says that this heartbeat carries the SHA-256 of the executable of every catalog entry it
// could read (tasks[].sha256). Like catalog_root/1 it is sent only together with the digests (protoCatalogDigest), so
// a server never stores a digest for a heartbeat that stepped down and lost them.
const catalogDigestCapability = "catalog_digest/1"

// localRunAsCapability says that a Local report of a started catalog tick carries run_as: what the run actually was
// (root or not), so the center decides root from the report and not from the catalog it holds at report time. The
// report field itself steps down when a server refuses it (localReport).
const localRunAsCapability = "local_run_as/1"

// catalogRootCapability says that this heartbeat marks every catalog entry that runs as root (tasks[].root). It is
// sent only together with the flags (protoRootCatalog), so a server never stores it for a heartbeat that stepped
// down and lost them: without it the center knows the root badge of this runner cannot be trusted.
const catalogRootCapability = "catalog_root/1"

// heartbeatTask is a catalog entry as the heartbeat reports it: its reference and, at protoRootCatalog only, whether
// it runs as root (uid 0, through the launcher). The flag is what this machine says about itself: the center shows it
// and raises root_new_digest on it, but cannot verify it (managed-scripts.md 4.3, T1).
type heartbeatTask struct {
	taskKey
	Root bool `json:"root,omitempty"`
	// SHA256 is the hex SHA-256 of the entry's executable, from protoCatalogDigest up. Advisory like Root: it is what
	// this machine says about its own file. Empty when the file could not be read within the bound.
	SHA256 string `json:"sha256,omitempty"`
}

// heartbeatTasks is the task list of a heartbeat at level: the digests from protoCatalogDigest up, the root flags
// from protoRootCatalog up. A server before a member refuses it (it decodes strictly), so each lower level carries
// exactly what that server knows.
func heartbeatTasks(tasks []heartbeatTask, level int32) []heartbeatTask {
	if level <= protoCatalogDigest || tasks == nil {
		return tasks
	}
	out := make([]heartbeatTask, len(tasks))
	for i, t := range tasks {
		out[i] = heartbeatTask{taskKey: t.taskKey}
		if level == protoRootCatalog {
			out[i].Root = t.Root
		}
	}
	return out
}

// heartbeatProfile is the profile of a heartbeat: slots is the Central attempts this runner may hold, max_run_seconds
// its machine cap.
type heartbeatProfile struct {
	Slots         int `json:"slots"`
	MaxRunSeconds int `json:"max_run_seconds"`
	// Sent only by a machine that opted in to managed scripts or root (managed-scripts.md 4.2, 6.9): an older server
	// refuses unknown members, and a machine that did not opt in has nothing to say.
	Accounts       []string `json:"accounts,omitempty"`
	Root           *bool    `json:"root,omitempty"`
	Interpreters   []string `json:"interpreters,omitempty"`
	ManagedScripts *bool    `json:"managed_scripts,omitempty"`
	Launcher       *bool    `json:"launcher,omitempty"`
	// RootWithheld says why root work is withheld although the machine opted in to root and its launcher works
	// (managed-scripts.md 4.3), at protoRootWithheld only and empty while root is offered or never was.
	RootWithheld string `json:"root_withheld,omitempty"`
	// RootWithheldTasks are the root catalog entries this machine does not advertise because root is withheld (a
	// withheld entry leaves the heartbeat's catalog, so the center could not otherwise tell that a job targets one).
	// Sent with RootWithheld only, at most maxHeartbeatTasks.
	RootWithheldTasks []taskKey `json:"root_withheld_tasks,omitempty"`
}

// maxHeartbeatTasks is the server's bound on tasks and profile.root_withheld_tasks in one heartbeat.
const maxHeartbeatTasks = 128

// advertised returns the capabilities and profile of the next heartbeat.
func (a *apiClient) advertised() ([]string, *heartbeatProfile) {
	if a.advertise != nil {
		return a.advertise()
	}
	return a.capabilities, a.profile
}

// slotsAccepted: the server takes the slots protocol (held_attempt_ids, batched check, several Central attempts).
// Anything else holds one attempt at a time, exactly like an earlier release.
func (a *apiClient) slotsAccepted() bool { return a.proto.Load() <= protoFull }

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

// advertisedCapabilities is what the heartbeat tells the center this runner can do. local_overlap/1 comes with
// local_schedule/1 only: it is the overlap state of the Local scheduler (PR R2), not a separate switch.
func advertisedCapabilities(c config) []string {
	caps := []string{slotsCapability, longRunCapability, cancelSignalCapability}
	if c.LocalSchedule {
		caps = append(caps, localCapability, localOverlapCapability, localRunAsCapability)
	}
	return caps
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
	client.capabilities = advertisedCapabilities(c)
	client.profile = &heartbeatProfile{Slots: c.Execution.central(), MaxRunSeconds: c.Execution.maxRun()}
	return client, nil
}

// claim asks for one attempt. held lists the attempts this runner already holds; it is sent only to a server that
// takes the slots protocol and only when there is one (an idle runner sends exactly the body of earlier releases).
func (a *apiClient) claim(ctx context.Context, held []string) (*assignment, error) {
	var offer assignment
	body := struct {
		binding
		Held []string `json:"held_attempt_ids,omitempty"`
	}{binding: a.runner}
	if a.slotsAccepted() {
		body.Held = held
	}
	status, err := a.post(ctx, a.runnerPath()+"/claim", body, &offer, http.StatusOK, http.StatusNoContent)
	if err != nil || status == http.StatusNoContent {
		return nil, err
	}
	if err := offer.validate(a.runner); err != nil {
		return nil, err
	}
	return &offer, nil
}

// heartbeatReprobe is how long a runner that stepped down keeps to the lower level before it tries the full
// heartbeat again, so a server upgraded in place is noticed without a runner restart.
const heartbeatReprobe = 10 * time.Minute

func (a *apiClient) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

// heartbeat reports the catalog references, capabilities and profile. A server that predates a field refuses it with
// 422 and an unknown_field error: the heartbeat then repeats without it, one level at a time, and remembers the level
// that was accepted. Only that refusal steps down (any other 422 or error is the caller's to see), and a level is only
// remembered after a success. A runner below the full level tries the full one again every heartbeatReprobe.
func (a *apiClient) heartbeat(ctx context.Context, tasks []heartbeatTask) error {
	start := a.proto.Load()
	probing := false
	if start > protoRootWithheld && a.now().UnixNano() >= a.reprobeAt.Load() {
		start, probing = protoRootWithheld, true
	}
	for level := start; ; level++ {
		_, err := a.post(ctx, a.runnerPath()+"/heartbeat", a.heartbeatBody(tasks, level), nil, http.StatusNoContent)
		if err == nil {
			previous := a.proto.Swap(level)
			if previous != level {
				log.Printf("heartbeat protocol level is now %d (0 is the newest; a lower level means the server does not know every field, see the README upgrade notes)", level)
			}
			if level > protoRootWithheld && (probing || previous != level) {
				a.reprobeAt.Store(a.now().Add(heartbeatReprobe).UnixNano())
			}
			if previous > protoFull && level <= protoFull {
				a.noBatchCheck.Store(false) // the server was upgraded: the batched route may exist now
			}
			return nil
		}
		var refused *statusError
		if !errors.As(err, &refused) || refused.status != http.StatusUnprocessableEntity || !refused.unknownField || level >= protoBare {
			if probing {
				// The probe failed for another reason: keep the level that worked and probe again later.
				a.reprobeAt.Store(a.now().Add(heartbeatReprobe).UnixNano())
				return a.heartbeatAt(ctx, tasks)
			}
			return err
		}
	}
}

// heartbeatBody is the heartbeat of one protocol level: profile.root_withheld and root_withheld/1 at protoRootWithheld,
// digests and catalog_digest/1 from protoCatalogDigest up, root flags
// and catalog_root/1 from protoRootCatalog up, the profile up to protoFull, the capabilities up to protoCapabilities.
func (a *apiClient) heartbeatBody(tasks []heartbeatTask, level int32) any {
	body := struct {
		binding
		Tasks        []heartbeatTask   `json:"tasks"`
		Capabilities []string          `json:"capabilities,omitempty"`
		Profile      *heartbeatProfile `json:"profile,omitempty"`
	}{binding: a.runner, Tasks: heartbeatTasks(tasks, level)}
	caps, profile := a.advertised()
	if level <= protoCapabilities {
		body.Capabilities = caps
	}
	if level <= protoRootCatalog {
		body.Capabilities = append(slices.Clip(caps), catalogRootCapability)
	}
	if level <= protoCatalogDigest {
		body.Capabilities = append(body.Capabilities, catalogDigestCapability)
	}
	if level == protoRootWithheld {
		body.Capabilities = append(body.Capabilities, rootWithheldCapability)
	}
	if level <= protoFull {
		body.Profile = profile
		if level > protoRootWithheld && profile != nil && profile.RootWithheld != "" {
			stripped := *profile
			stripped.RootWithheld, stripped.RootWithheldTasks = "", nil // a server before the members refuses them (strict decoding)
			body.Profile = &stripped
		}
	}
	return body
}

// heartbeatAt repeats the heartbeat at the remembered level, after a probe of the newest level failed for a reason
// that says nothing about the server's protocol.
func (a *apiClient) heartbeatAt(ctx context.Context, tasks []heartbeatTask) error {
	_, err := a.post(ctx, a.runnerPath()+"/heartbeat", a.heartbeatBody(tasks, a.proto.Load()), nil, http.StatusNoContent)
	return err
}

// batchAttempt addresses one attempt in a batched check.
type batchAttempt struct {
	AttemptID   string `json:"attempt_id"`
	ExecutionID string `json:"execution_id"`
	TargetID    string `json:"target_id"`
	RevisionID  string `json:"revision_id"`
}

// attemptCheck is one answer of a batched check. Code is set (not_found) when the attempt does not exist for this
// runner, with canceled true and no expiry. The answer is decoded strictly, so every member the server sends must be
// here: a server that knows cancel_signal/1 adds cancel_requested to each item for this runner, which advertises it
// (TestRunnerReplyStructsCoverTheOpenAPIProperties keeps these structs in step with the OpenAPI).
//
// It does not embed lease: lease also carries remaining_seconds and renewal_no, which a batch item never has, so the
// strict decoder would start accepting members the contract does not allow.
type attemptCheck struct {
	AttemptID               string    `json:"attempt_id"`
	Canceled                *bool     `json:"canceled"`
	ExpiresAt               time.Time `json:"expires_at"`
	CeilingRemainingSeconds *int      `json:"ceiling_remaining_seconds,omitempty"`
	// CancelRequested is accepted but not used: the periodic check stops the run on canceled, whatever the cause.
	CancelRequested *bool  `json:"cancel_requested,omitempty"`
	Code            string `json:"code,omitempty"`
}

// checkBatchReply is the answer of POST .../attempts/check.
type checkBatchReply struct {
	ProtocolVersion int            `json:"protocol_version"`
	Attempts        []attemptCheck `json:"attempts"`
}

// errInvalidBatchedCheck: the batched answer was well formed JSON but does not describe the attempts asked about.
var errInvalidBatchedCheck = errors.New("invalid batched check response")

// checkBatch asks for the state of every held attempt in one request (POST .../attempts/check). The answers are
// returned by attempt id; an attempt the server did not answer is simply absent.
func (a *apiClient) checkBatch(ctx context.Context, refs []attemptRef) (map[string]attemptCheck, error) {
	body := struct {
		binding
		Attempts []batchAttempt `json:"attempts"`
	}{binding: a.runner}
	wanted := make(map[string]bool, len(refs))
	for _, ref := range refs {
		body.Attempts = append(body.Attempts, batchAttempt{ref.AttemptID, ref.ExecutionID, ref.TargetID, ref.RevisionID})
		wanted[ref.AttemptID] = true
	}
	var reply checkBatchReply
	if _, err := a.post(ctx, a.runnerPath()+"/attempts/check", body, &reply, http.StatusOK); err != nil {
		return nil, err
	}
	if reply.ProtocolVersion != protocolVersion {
		return nil, errInvalidBatchedCheck
	}
	out := make(map[string]attemptCheck, len(reply.Attempts))
	for _, item := range reply.Attempts {
		if !wanted[item.AttemptID] || item.Canceled == nil || (item.Code == "" && item.ExpiresAt.IsZero()) {
			return nil, errInvalidBatchedCheck
		}
		out[item.AttemptID] = item
	}
	return out, nil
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

// report delivers a result. A server that predates the reason field refuses it as an unknown field (422): the result
// is then delivered without it, and the field is not sent again by this client. A server that knows the field but
// predates the value config_refused refuses that value as not_in_enum: the result is then delivered without the
// reason, and the value is not sent again by this client. Each refusal is retried once, without the reason.
func (a *apiClient) report(ctx context.Context, report resultReport) error {
	report.Reason = a.wireReason(report.Reason)
	_, err := a.post(ctx, a.attemptPath(report.attemptRef, "result"), report, nil, http.StatusNoContent)
	if report.Reason != "" && a.reasonRefused(report.Reason, err, "results", "result") {
		report.Reason = ""
		_, err = a.post(ctx, a.attemptPath(report.attemptRef, "result"), report, nil, http.StatusNoContent)
	}
	return err
}

// wireReason is the reason as sent to this server: serverReason, minus what this client learned the server refuses.
func (a *apiClient) wireReason(reason string) string {
	reason = serverReason(reason)
	if a.noReason.Load() || (reason == reasonConfigRefused && a.noConfigRefused.Load()) {
		return ""
	}
	return reason
}

// reasonRefused tells whether err is the server refusing the reason that was sent, and remembers what it says: an
// unknown field is the whole field (noReason), not_in_enum on config_refused is that value only (noConfigRefused).
// Any other refusal, and not_in_enum for another value, says nothing about the server and is not retried.
func (a *apiClient) reasonRefused(sent string, err error, what, noun string) bool {
	switch {
	case unknownFieldRefusal(err):
		a.noReason.Store(true)
		log.Printf("the server does not know the %s reason field; %s are reported without it", noun, what)
		return true
	case sent == reasonConfigRefused && reasonValueRefusal(err):
		a.noConfigRefused.Store(true)
		log.Printf("the server does not know the reason %s; it is reported without a reason", reasonConfigRefused)
		return true
	}
	return false
}

// serverReason is the reason as sent: only the values a server of this release accepts (its enum and the
// attempt_results CHECK), so a value that exists only in the runner never turns a result into a 422. config_refused
// is accepted since migration 00030; an older server refuses it and wireReason then drops it for good.
func serverReason(reason string) string {
	switch reason {
	case reasonKillSwitch, reasonDraining, reasonLauncherUnavailable, reasonConfigRefused:
		return reason
	}
	return ""
}

// reasonValueRefusal: a 422 that names /reason as not_in_enum.
func reasonValueRefusal(err error) bool {
	var refused *statusError
	return errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity && refused.reasonNotInEnum
}

func unknownFieldRefusal(err error) bool {
	var refused *statusError
	return errors.As(err, &refused) && refused.status == http.StatusUnprocessableEntity && refused.unknownField
}

// fetchedScript is the answer of the script fetch route (managed-scripts.md 6.9).
type fetchedScript struct {
	ProtocolVersion int             `json:"protocol_version"`
	VersionID       string          `json:"script_version_id"`
	SHA256          string          `json:"sha256"`
	Interpreter     string          `json:"interpreter"`
	Size            int             `json:"size"`
	Parameters      json.RawMessage `json:"parameters"`
	Content         string          `json:"content"`
}

// maxFetchBytes bounds the fetch answer: 256 KiB of content, JSON-escaped (at most six bytes per byte), and the rest.
const maxFetchBytes = 2 << 20

// fetchScript reads the code of a script version. The caller verifies it against the digest of its claim or grant.
func (a *apiClient) fetchScript(ctx context.Context, version string) (fetchedScript, error) {
	var out fetchedScript
	if !validUUID(version) {
		return out, errors.New("invalid script version id")
	}
	if _, err := a.postLimit(ctx, a.runnerPath()+"/scripts/"+version, a.runner, &out, maxFetchBytes, http.StatusOK); err != nil {
		return out, err
	}
	if out.ProtocolVersion != protocolVersion || out.VersionID != version {
		return out, errors.New("invalid script fetch response")
	}
	return out, nil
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

// localReport delivers one Local report. run_as (local_run_as/1) and reason are optional members a server before them
// refuses with 422 unknown_field: run_as is dropped first, for good (noRunAs; a server that knows it knows reason too),
// and the report is repeated; the reason then steps down as in report. Every step is one retry of the same event id.
func (a *apiClient) localReport(ctx context.Context, report localReport) error {
	var reply localReportReply
	report.Reason = a.wireReason(report.Reason)
	if a.noRunAs.Load() {
		report.RunAs = ""
	}
	_, err := a.post(ctx, a.runnerPath()+"/local/report", report, &reply, http.StatusOK)
	if report.RunAs != "" && unknownFieldRefusal(err) {
		a.noRunAs.Store(true)
		log.Printf("the server does not know run_as on a Local report; reports go without it")
		report.RunAs = ""
		_, err = a.post(ctx, a.runnerPath()+"/local/report", report, &reply, http.StatusOK)
	}
	if report.Reason != "" && a.reasonRefused(report.Reason, err, "Local reports", "report") {
		report.Reason = ""
		_, err = a.post(ctx, a.runnerPath()+"/local/report", report, &reply, http.StatusOK)
	}
	return err
}

func (a *apiClient) runnerPath() string {
	return "/api/v1/cronhub/runners/" + a.runner.RunnerID
}

func (a *apiClient) attemptPath(ref attemptRef, operation string) string {
	return a.runnerPath() + "/attempts/" + ref.AttemptID + "/" + operation
}

func (a *apiClient) post(ctx context.Context, path string, payload, response any, accepted ...int) (int, error) {
	return a.postLimit(ctx, path, payload, response, maxResponseBytes, accepted...)
}

func (a *apiClient) postLimit(ctx context.Context, path string, payload, response any, limit int64, accepted ...int) (int, error) {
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
		data, err := readBounded(resp.Body, limit)
		if err != nil || decodeJSON(bytes.NewReader(data), response) != nil {
			return 0, &bodyError{}
		}
		return code, nil
	}
	// The problem body carries the stable error code; keep it for the log, never trust it for a decision.
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	var problem struct {
		Code   string `json:"code"`
		Errors []struct {
			Pointer string `json:"pointer"`
			Code    string `json:"code"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(head, &problem)
	if !namePattern.MatchString(problem.Code) {
		problem.Code = ""
	}
	unknown, notInEnum := false, false
	for _, e := range problem.Errors {
		unknown = unknown || e.Code == "unknown_field"
		notInEnum = notInEnum || (e.Pointer == "/reason" && e.Code == "not_in_enum")
	}
	failure := &statusError{status: resp.StatusCode, code: problem.Code, unknownField: unknown, reasonNotInEnum: notInEnum}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		failure.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), a.now())
	}
	return 0, failure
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

func (c config) loadCredentials() (credentials, error) { return c.loadCredentialsAs(0) }

// loadCredentialsAs reads credentials.json from a state directory owned by owner (0 before Phase 3).
func (c config) loadCredentialsAs(owner uint32) (credentials, error) {
	var creds credentials
	data, err := readTrustedFileOwned(filepath.Join(c.StateDir, credentialFile), maxResponseBytes, true, owner, stateDirCheck(owner))
	if err != nil {
		return creds, fmt.Errorf("read enrolled credentials: %w", err)
	}
	if err := decodeJSON(bytes.NewReader(data), &creds); err != nil {
		return creds, errors.New("invalid enrolled credentials file")
	}
	return creds, nil
}
