package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

// How the runner decides, checks and starts managed scripts and root tasks (docs/architecture/managed-scripts.md 4.1,
// 4.2, 4.4, 4.5, 6.5, 6.6). The center's claim or grant says what to run; this machine's own configuration says
// whether and as whom. Every check here is repeated by the launcher from its own reading of runner.json.

const (
	managedScriptCapability = "managed_script/1"
	// taskLauncherCapability says the launcher works, whatever the script settings and kill switches: the center then
	// sends job_id in every claim, which a root catalog task needs for allow_root.job_ids (security review, P1-1). With
	// catalog_exec "launcher" it also needs launcher/2 (runner-privilege.md 2.5).
	taskLauncherCapability = "task_launcher/1"
	// catalogLauncherCapability says this runner's catalog model is the launcher (catalog_exec "launcher"), whether the
	// launcher is up or not: the center tells an outage (the catalog keys withheld) from an in-process runner by it
	// (runner-privilege.md 2.5, Q6 and Q10).
	catalogLauncherCapability = "catalog_launcher/1"
)

// managedPlan is a task that must run through the launcher: a managed script, a catalog entry with uid 0, or with
// catalog_exec "launcher" any catalog entry.
type managedPlan struct {
	id, jobID string
	script    *scriptRef
	runAs     string
	args      map[string]any
	catalog   *task // a catalog entry (its executable already checked by catalogTask)
	ids       map[string]string
	limit     time.Duration
	// memory is the job's memory_max in bytes (script only, 0: none); the launcher lowers the machine cap to it.
	memory uint64
	// cacheOnly: never fetch (a Local tick, under the scheduler lock); a missing entry is policy_denied.
	cacheOnly bool
	// fetchUntil bounds the retries of a transient fetch failure (the offer expiry for a Central claim); zero: none.
	fetchUntil time.Time
}

func (p managedPlan) root() bool { return p.runAs == runAsRoot }

// denied is a refusal before anything started: policy_denied with an optional reason.
func denied(reason string) *outcome { return &outcome{status: "policy_denied", reason: reason} }

// configRefused is a refusal by the host checks (L2) before anything started. The log says why on every server;
// the reason is sent too when the server accepts it (migration 00030), see apiClient.wireReason.
func configRefused(id, why string) *outcome {
	log.Printf("task %s: refused by the machine's host checks: %s", id, why)
	return &outcome{status: "policy_denied", reason: reasonConfigRefused,
		log: "not started: this machine's account and directory checks refused the task (config_refused): " + why + "\n"}
}

// refusedEntry is the host-check refusal of a catalog entry, if any.
func (r *runner) refusedEntry(id string, t task) *outcome {
	if why, ok := r.config.refused.entry(t.key()); ok {
		return configRefused(id, why)
	}
	return nil
}

// prepareManaged checks a plan against this machine and builds the launcher request. A refusal is returned as the
// outcome to report (policy_denied); nothing has been started then, so it is a valid answer before the Central start
// and for a Local tick.
func (r *runner) prepareManaged(ctx context.Context, p managedPlan) (managedRequest, *outcome) {
	e := r.config.Execution
	isScript := p.script != nil
	// pinned: a catalog entry through launcher/2, which needs neither managed_scripts nor allow_root (unless uid 0).
	pinned := p.catalog != nil && e.catalogLauncher()
	if r.managed == nil || (!e.optedIn() && !pinned) {
		log.Printf("task %s: this machine does not run managed scripts or root tasks", p.id)
		return managedRequest{}, denied("")
	}
	if p.catalog != nil && !p.root() && !pinned {
		// A non-root entry goes through the launcher only as launcher/2; in process it never comes here.
		log.Printf("task %s: a non-root catalog entry runs through the launcher only with execution.catalog_exec \"launcher\"", p.id)
		return managedRequest{}, denied("")
	}
	if r.switches.blocks(isScript, p.root()) {
		log.Printf("task %s: refused by the machine kill switch", p.id)
		return managedRequest{}, denied(reasonKillSwitch)
	}
	if isScript && !e.ManagedScripts {
		return managedRequest{}, denied("")
	}
	if r.managed.usable() && p.root() && !r.managed.usableFor(true) {
		// Only the root class's cap is uncomputable: the launcher works, so this is a host-configuration refusal
		// (config_refused), not "launcher unavailable"; non-root work is not affected.
		return managedRequest{}, configRefused(p.id, "the launcher cannot compute the memory cap of the root class (host RAM unreadable or the cap is below 64 MiB); set execution.limits.root.memory_max to a fixed size in runner.json")
	}
	if !r.managed.usable() {
		log.Printf("task %s: the task launcher is unavailable (%s)", p.id, r.managed.unavailableCause())
		return managedRequest{}, denied(reasonLauncherUnavailable)
	}
	if p.jobID == "" && (isScript || p.root()) {
		// The launcher needs the job id of a script or root task (allow_root.job_ids); a server before 0.6 R3 does not
		// send it in a claim. A non-root catalog entry has no use for it (runner-privilege.md 2.1).
		log.Printf("task %s: the assignment carries no job id; this server cannot hand managed tasks to this runner", p.id)
		return managedRequest{}, denied("")
	}
	q := managedRequest{id: p.id, jobID: p.jobID, script: isScript, account: p.runAs, limit: p.limit, memory: p.memory, logLimit: r.config.LogLimitBytes, patterns: r.patterns}
	var home string
	if p.root() {
		if e.AllowRoot == nil || (len(e.AllowRoot.JobIDs) > 0 && (p.jobID == "" || !e.AllowRoot.jobAllowed(p.jobID))) {
			log.Printf("task %s: root is not allowed for this job on this machine", p.id)
			return managedRequest{}, denied("")
		}
		if why := r.config.refused.rootDir; why != "" && p.catalog == nil {
			return managedRequest{}, configRefused(p.id, why)
		}
		q.dir, home = e.AllowRoot.rootDir(), e.AllowRoot.rootDir()
	} else if p.catalog == nil {
		a, ok := e.account(p.runAs)
		if !ok {
			log.Printf("task %s: the account %q is not configured on this machine", p.id, p.runAs)
			return managedRequest{}, denied("")
		}
		if why, refused := r.config.refused.account(p.runAs); refused {
			return managedRequest{}, configRefused(p.id, fmt.Sprintf("account %q: %s", p.runAs, why))
		}
		q.dir, home = a.WorkingDir, a.home()
	}
	if p.catalog != nil {
		if refused := r.refusedEntry(p.id, *p.catalog); refused != nil {
			return managedRequest{}, refused
		}
		if p.root() {
			// The directory was checked at runner start; a user could have taken it over since (it costs a few lstat calls).
			if err := rootDirProblem(r.hostView(), filepath.Clean(p.catalog.WorkingDir)); err != nil {
				return managedRequest{}, configRefused(p.id, fmt.Sprintf("the root working directory %s %v", filepath.Clean(p.catalog.WorkingDir), err))
			}
		}
		q.path, q.args = p.catalog.Executable, p.catalog.Args
		q.dir = p.catalog.WorkingDir
		q.env = slices.Clone(catalogEnvironment)
		q.capture = p.catalog.CaptureOutput
		if pinned {
			key := p.catalog.key()
			q.task = &key
		}
		return checkExecSize(q)
	}
	path, err := r.interpreterPath(p.script.Interpreter)
	if err != nil {
		log.Printf("task %s: interpreter %s is not usable here: %v", p.id, p.script.Interpreter, err)
		return managedRequest{}, denied("")
	}
	var content []byte
	if p.cacheOnly {
		var ok bool
		if content, ok = r.cache.get(p.script.SHA256); !ok || len(content) != p.script.Size {
			err = fmt.Errorf("script %s is not in the cache; it is fetched again at the next sync", p.script.SHA256)
		}
	} else {
		content, err = r.scriptContentRetrying(ctx, *p.script, p.fetchUntil)
	}
	if err != nil && retryable(err) {
		// The center could not be asked or was overloaded (503 plugin_unavailable, 429, network): nothing is wrong with the
		// script or the policy, and nothing ran. Not policy_denied, which would read as a verdict. The result is unknown,
		// as for a start that could not be confirmed: the server owns the lease and resolves it.
		log.Printf("task %s: the script could not be fetched, reporting unknown: %v", p.id, err)
		return managedRequest{}, &outcome{status: "unknown"}
	}
	if err != nil {
		log.Printf("task %s: the script cannot be verified: %v", p.id, err)
		return managedRequest{}, denied("")
	}
	q.path, q.args, q.content = path, scriptInterpreters[p.script.Interpreter], content
	q.env = scriptEnvironment(home, p.ids, p.args)
	q.capture = e.CaptureScriptOutput
	return checkExecSize(q)
}

// maxExecRequest bounds the exec request sent to the helper in one SOCK_SEQPACKET message: well below the helper's
// receive buffer (maxExecMessage) and the default socket send buffer (about 208 KiB).
const maxExecRequest = 128 << 10

// checkExecSize refuses, before anything starts, a request the helper would refuse or the socket could not carry.
func checkExecSize(q managedRequest) (managedRequest, *outcome) {
	data, err := json.Marshal(execRequest{V: execSchema, Kind: q.kind(), Path: q.path, Args: q.args, Dir: q.dir, Env: q.env})
	if err != nil || len(data) > maxExecRequest || len(q.env) > maxExecEnv || len(q.args) > maxExecArgs {
		log.Printf("task %s: the exec request is too large (%d bytes, %d environment entries, %d arguments)", q.id, len(data), len(q.env), len(q.args))
		return managedRequest{}, denied("")
	}
	return q, nil
}

// interpreterPath is the configured path of an interpreter, if it is a protected root-owned executable.
func (r *runner) interpreterPath(name string) (string, error) {
	path, ok := r.config.Execution.Interpreters[name]
	if !ok {
		return "", fmt.Errorf("%s is not in execution.interpreters", name)
	}
	return trustedExecutable(path)
}

// scriptContent returns the verified bytes of a script version: from the cache when an entry hashes to the digest,
// otherwise fetched from the center and checked against the digest of the claim or grant before it is cached. A
// mismatch is never run (6.5).
func (r *runner) scriptContent(ctx context.Context, ref scriptRef) ([]byte, error) {
	if content, ok := r.cache.get(ref.SHA256); ok {
		if len(content) != ref.Size {
			return nil, fmt.Errorf("cached script %s has an unexpected size", ref.SHA256)
		}
		return content, nil
	}
	fetched, err := r.api().fetchScript(ctx, ref.VersionID)
	if err != nil {
		return nil, fmt.Errorf("fetch script version %s: %w", ref.VersionID, err)
	}
	content := []byte(fetched.Content)
	if digestHex(content) != ref.SHA256 || fetched.SHA256 != ref.SHA256 || fetched.Interpreter != ref.Interpreter || len(content) != ref.Size || fetched.Size != ref.Size {
		return nil, fmt.Errorf("script version %s does not match the digest it was assigned with; it is not run", ref.VersionID)
	}
	if err := r.cache.put(ref.SHA256, content); err != nil {
		log.Printf("unable to cache script %s (it is fetched again next time): %v", ref.SHA256, err)
	}
	return content, nil
}

// scriptFetchBudget is the longest a Central claim waits for a script fetch to succeed (further bounded by the offer).
const scriptFetchBudget = 20 * time.Second

// scriptContentRetrying is scriptContent with bounded retries of a transient failure (network, 408, 429, 5xx),
// waiting the larger of the backoff and the server's Retry-After, never past until (a zero until: no retry). A
// definite answer (404, a digest mismatch) is returned at once.
func (r *runner) scriptContentRetrying(ctx context.Context, ref scriptRef, until time.Time) ([]byte, error) {
	for attempt := 0; ; attempt++ {
		content, err := r.scriptContent(ctx, ref)
		if err == nil || !retryable(err) || until.IsZero() || ctx.Err() != nil {
			return content, err
		}
		delay := max(backoffDelay(time.Second, 8*time.Second, attempt, r.jitterFunc()), retryAfterDelay(err, r.jitterFunc()))
		if !r.nowFunc()().Add(delay).Before(until) {
			return nil, err
		}
		if serr := r.sleepFunc()(ctx, delay); serr != nil {
			return nil, err
		}
	}
}

// runManagedTask runs a prepared request; tests replace runManaged.
func (r *runner) runManagedTask(ctx context.Context, q managedRequest) outcome {
	if r.runManaged != nil {
		return r.runManaged(ctx, q)
	}
	return r.managed.run(ctx, q)
}

// referencedScripts lists the digests held by Local grants and attempt records, which the cache keeps.
func (r *runner) referencedScripts() map[string]bool {
	refs := map[string]bool{}
	if records, err := r.state.readAttempts(r.api().runner, r.activeIDs()); err == nil {
		for _, rec := range records {
			if rec.Offer.Script != nil {
				refs[rec.Offer.Script.SHA256] = true
			}
		}
	}
	r.mu.Lock()
	local := r.local
	r.mu.Unlock()
	if local != nil {
		local.mu.Lock()
		for _, job := range local.st.Jobs {
			if job.Script != nil {
				refs[job.Script.SHA256] = true
			}
		}
		local.mu.Unlock()
	}
	return refs
}

// advertisement is what the heartbeat says about this machine (4.2, 4.4, 4.5). Managed scripts and root are offered
// only while the launcher works and their kill switch is off; the profile's script fields are sent only by a machine
// that opted in (an older server refuses them, and a machine that did not opt in has nothing to say).
//
// Catalog through the launcher (runner-privilege.md 2.5): catalog_launcher/1 whenever that is the model, and
// task_launcher/1 while the launcher works (with launcher/2), with no profile member on a machine that did not opt in.
// On an in-process machine task_launcher/1 keeps its meaning of the managed-scripts release: opted in and the launcher
// answers, so root catalog claims keep their job_id.
func (r *runner) advertisement() ([]string, *heartbeatProfile) {
	caps := advertisedCapabilities(r.config)
	profile := &heartbeatProfile{Slots: r.config.Execution.central(), MaxRunSeconds: r.config.Execution.maxRun()}
	e := r.config.Execution
	launcher := r.managed != nil && r.managed.usable()
	if e.catalogLauncher() {
		caps = append(caps, catalogLauncherCapability)
	}
	if !e.optedIn() {
		if e.catalogLauncher() && launcher {
			caps = append(caps, taskLauncherCapability)
		}
		return caps, profile
	}
	denyRoot, denyScripts := r.switches.last()
	interpreters := []string{}
	for name := range e.Interpreters {
		if _, err := r.interpreterPath(name); err == nil {
			interpreters = append(interpreters, name)
		}
	}
	sort.Strings(interpreters)
	accounts := []string{}
	for _, a := range e.Accounts {
		if _, refused := r.config.refused.account(a.Name); !refused {
			accounts = append(accounts, a.Name) // an account the host checks disabled is not offered (L2)
		}
	}
	scripts := e.ManagedScripts && !denyScripts
	root := e.AllowRoot != nil && !denyRoot && launcher && r.config.refused.rootDir == "" && !r.managed.capUnknownRoot.Load()
	if profile.RootWithheld = r.rootWithheld(launcher, denyRoot); profile.RootWithheld != "" {
		profile.RootWithheldTasks = r.withheldRootEntries()
	}
	profile.Accounts, profile.Interpreters = accounts, interpreters
	profile.ManagedScripts, profile.Root, profile.Launcher = &scripts, &root, &launcher
	if launcher {
		caps = append(caps, taskLauncherCapability)
	}
	if scripts && launcher && len(interpreters) > 0 {
		caps = append(caps, managedScriptCapability)
		// Only once the launcher confirmed it applies a per-job limit (managedExec.probeFeatures).
		if r.managed.memoryMax.Load() {
			caps = append(caps, memoryMaxCapability)
		}
	}
	return caps, profile
}

// rootWithheldOrder is the precedence when several causes hold at once; the runner reports the first that holds
// (managed-scripts.md 4.3). It is one list so the order is a decision, not an accident of an if chain:
//  1. deny_root: an explicit administrator act (the kill switch file), usually mid-incident. It names the intent, and
//     removing the file is never the whole fix if the other causes hold, so the operator must read it first.
//  2. root_dir_refused: a host-state fault that outlasts a restart and needs a change on disk (the directory's owner or
//     mode), then a runner restart.
//  3. memory_cap_unknown: a one-line runner.json setting (execution.limits.root.memory_max) or a host memory fix.
//
// Both faults block root even after the other is fixed, so the order among them only sets what the operator sees
// first: the one that needs the slower fix goes first, so the quick setting is not fixed in vain while the real
// blocker stays hidden behind it. The reported cause changes as each is fixed, until root is offered.
var rootWithheldOrder = []struct {
	cause string
	holds func(r *runner, denyRoot bool) bool
}{
	{rootWithheldDenyRoot, func(_ *runner, denyRoot bool) bool { return denyRoot }},
	{rootWithheldRootDir, func(r *runner, _ bool) bool { return r.config.refused.rootDir != "" }},
	{rootWithheldMemoryCap, func(r *runner, _ bool) bool { return r.managed.capUnknownRoot.Load() }},
}

// rootWithheld says why a machine that opted in to root and whose launcher works still offers none, or "" (root is
// offered, never was, or the launcher is down: profile.launcher false says that one). Several causes at once report
// the first of rootWithheldOrder.
func (r *runner) rootWithheld(launcher, denyRoot bool) string {
	if r.config.Execution.AllowRoot == nil || !launcher {
		return ""
	}
	for _, c := range rootWithheldOrder {
		if c.holds(r, denyRoot) {
			return c.cause
		}
	}
	return ""
}

// withheldRootEntries are the root catalog entries this machine does not advertise (catalogUsable is false) and that
// the host checks did not refuse (that is config_refused, another cause), within the bound the center takes. A refused
// root directory withholds root scripts only: a root catalog entry stays usable and advertised, so it is not listed.
func (r *runner) withheldRootEntries() []taskKey {
	var out []taskKey
	for _, entry := range r.config.Tasks {
		if _, refused := r.config.refused.entry(entry.key()); entry.root() && !refused && !r.catalogUsable(entry) && len(out) < maxHeartbeatTasks {
			out = append(out, entry.key())
		}
	}
	return out
}

// catalogViaLauncher: a catalog entry that runs through the launcher, every entry with catalog_exec "launcher" and
// otherwise one with uid 0 (configuration validation allows uid 0 only together with execution.allow_root).
func (r *runner) catalogViaLauncher(t task) bool {
	return r.config.Execution.catalogLauncher() || (t.root() && r.config.Execution.AllowRoot != nil)
}

// catalogUsable reports whether a catalog entry can run now: one through the launcher needs the launcher, and a root
// entry no deny-root.
func (r *runner) catalogUsable(t task) bool {
	if _, refused := r.config.refused.entry(t.key()); refused {
		return false // disabled by the host checks (L2)
	}
	if !r.catalogViaLauncher(t) {
		return true
	}
	if r.managed == nil || !r.managed.usableFor(t.root()) {
		return false
	}
	if t.root() {
		denyRoot, _ := r.switches.last()
		return !denyRoot
	}
	return true
}

// catalogRunAs is the managedPlan.runAs of a catalog entry through the launcher: root, or none (the entry's own uid).
func catalogRunAs(t task) string {
	if t.root() {
		return runAsRoot
	}
	return ""
}

// killSwitchLoop reads the kill-switch files every two seconds, on its own clock and without the network (4.5): it
// stops the running tasks they cover and makes the next heartbeat tell the center at once.
func (r *runner) killSwitchLoop(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		r.checkKillSwitches()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *runner) checkKillSwitches() {
	denyRoot, denyScripts, changed := r.switches.read()
	if r.managed != nil && (denyRoot || denyScripts) {
		r.managed.enforce(denyRoot, denyScripts)
	}
	if changed {
		log.Printf("kill switches: deny-root=%t deny-scripts=%t", denyRoot, denyScripts)
		r.heartbeatSoon()
	}
}

// heartbeatSoon makes the main loop send its next heartbeat at once.
func (r *runner) heartbeatSoon() {
	r.heartbeatNow.Store(true)
	r.wakeUp()
}

// scriptIDs are the CRONHUB_* identifiers of a Central attempt.
func scriptIDs(offer assignment) map[string]string {
	return map[string]string{
		"CRONHUB_JOB_ID": offer.JobID, "CRONHUB_EXECUTION_ID": offer.ExecutionID, "CRONHUB_ATTEMPT_ID": offer.AttemptID,
		"CRONHUB_SCHEDULED_FOR": formatTick(offer.ScheduledFor),
	}
}
