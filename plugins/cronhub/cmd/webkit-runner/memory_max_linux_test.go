package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

// Per-job memory_max on the runner side (docs/architecture/runner-privilege.md 2.1, Q5): the claim and the Local grant
// carry it, the snapshot digest covers it, and the launcher request passes it on.

func TestScriptAssignmentMemoryMax(t *testing.T) {
	b := testBinding()
	for _, ok := range []int64{minJobMemory, 4 << 30, maxJobMemory} {
		a := scriptOffer(1)
		a.MemoryMax = &ok
		if err := a.validate(b); err != nil {
			t.Errorf("%d: %v", ok, err)
		}
		if a.memoryMax() != uint64(ok) {
			t.Errorf("memoryMax() = %d", a.memoryMax())
		}
	}
	for _, bad := range []int64{0, -1, minJobMemory - 1, maxJobMemory + 1} {
		a := scriptOffer(1)
		a.MemoryMax = &bad
		if err := a.validate(b); err == nil {
			t.Errorf("%d accepted", bad)
		}
	}
	// A catalog claim has no per-job limit.
	catalog := assignment{attemptRef: attemptN(1), TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", ExpiresAt: scriptOffer(1).ExpiresAt, MaxRunSeconds: defaultMaxRunSeconds}
	one := int64(1 << 30)
	catalog.MemoryMax = &one
	if err := catalog.validate(b); err == nil {
		t.Error("a catalog claim with memory_max was accepted")
	}
	if scriptOffer(1).memoryMax() != 0 {
		t.Error("no limit must be 0")
	}
}

// The claim is decoded strictly: this is why the center must not send memory_max to a runner without memory_max/1.
func TestClaimDecodingIsStrictAndKnowsMemoryMax(t *testing.T) {
	body := `{"memory_max":1073741824,"task_kind":"script"}`
	var a assignment
	if err := decodeJSON(strings.NewReader(body), &a); err != nil || a.MemoryMax == nil || *a.MemoryMax != 1<<30 {
		t.Fatalf("decode: %v %+v", err, a)
	}
	var old struct {
		TaskKind string `json:"task_kind"`
	}
	if err := decodeJSON(strings.NewReader(body), &old); err == nil {
		t.Fatal("a runner that does not know the member must refuse it (the reason for the capability gate)")
	}
}

// The digest literal is shared with backend TestLocalScriptDigestCoversMemoryMax, which computes it from the center's
// own format string: both sides must produce the same bytes.
const scriptDigestWithMemory = "81eb781b962e43bd10aaa7a561ba33c37ceca2ca4910624a2b63010fda8b08fa"

func TestLocalScriptDigestCoversMemoryMax(t *testing.T) {
	g := scriptGrant()
	without := localScriptDigestOf(g)
	mem := int64(512 << 20)
	g.MemoryMax = &mem
	with := localScriptDigestOf(g)
	if with == without || with != scriptDigestWithMemory {
		t.Fatalf("with %s, without %s", with, without)
	}
	if localDigestOf(g) != with {
		t.Fatal("localDigestOf must route a script grant to the script digest")
	}
	other := int64(1 << 30)
	g.MemoryMax = &other
	if localScriptDigestOf(g) == with {
		t.Fatal("changing memory_max must change the digest")
	}
	// A catalog grant cannot carry it: nothing covers it there.
	c := localGrant{JobID: "j", MemoryMax: &mem}
	if localDigestOf(c) != "" {
		t.Fatal("a catalog grant with memory_max has no valid digest")
	}
}

func TestLocalScriptGrantMemoryMax(t *testing.T) {
	for _, tc := range []struct {
		name   string
		value  int64
		accept bool
	}{{"within the bounds", 1 << 30, true}, {"the minimum", minJobMemory, true}, {"below the minimum", minJobMemory - 1, false}, {"above the maximum", maxJobMemory + 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLocalScriptFixture(t)
			f.cacheIt(t)
			f.grant = func(g *localGrant) { v := tc.value; g.MemoryMax = &v }
			f.offerOnly()
			if got := f.held(); got != tc.accept {
				t.Fatalf("held=%t, want %t", got, tc.accept)
			}
			if tc.accept {
				if job := f.s.st.Jobs[testJob]; job.MemoryMax != tc.value {
					t.Fatalf("the state keeps %d, want %d", job.MemoryMax, tc.value)
				}
			}
		})
	}
	// A grant whose limit was changed after the digest was made is refused.
	f := newLocalScriptFixture(t)
	f.cacheIt(t)
	f.grant = func(g *localGrant) { v := int64(1 << 30); g.MemoryMax = &v }
	g := f.scriptGrant()
	tampered := int64(64 << 30)
	g.MemoryMax = &tampered
	if localDigestOf(g) == g.Digest {
		t.Fatal("a tampered memory_max must not match the digest")
	}
}

func TestManagedStartCarriesTheJobMemory(t *testing.T) {
	fx := newManagedFixture(t)
	q := fx.request("echo hi")
	q.memory = 2 << 30
	if got := waitOutcome(t, fx.start(t.Context(), q)); got.status != "succeeded" {
		t.Fatalf("outcome %+v", got)
	}
	if err := <-fx.helperDone; err != nil {
		t.Fatalf("helper: %v", err)
	}
	start, ok := fx.launcher.request("start")
	if !ok || start.MemoryMax != 2<<30 {
		t.Fatalf("start request %+v", start)
	}
	// Without a limit the member is absent from the wire.
	raw, err := json.Marshal(launcherRequest{Op: "start"})
	if err != nil || strings.Contains(string(raw), "memory_max") {
		t.Fatalf("%s %v", raw, err)
	}
}

// memory_max/1 is advertised only once the launcher says it applies a per-job limit: a launcher that was not restarted
// by a package upgrade refuses the request member and would fail every limited start.
func TestMemoryMaxCapabilityFollowsTheLauncher(t *testing.T) {
	for name, tc := range map[string]struct {
		reply     func(launcherRequest) (launcherReply, error)
		advertise bool
	}{
		"a launcher that knows it": {func(launcherRequest) (launcherReply, error) {
			return launcherReply{V: 1, OK: true, Features: []string{launcherFeatureMemoryMax}}, nil
		}, true},
		"an older launcher (unknown op)": {func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, Error: launcherErrOp}, nil }, false},
		"a failed call":                  {func(launcherRequest) (launcherReply, error) { return launcherReply{}, errors.New("closed") }, false},
		"a launcher with other features": {func(launcherRequest) (launcherReply, error) {
			return launcherReply{V: 1, OK: true, Features: []string{"other"}}, nil
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			l := &fakeLauncher{}
			l.handle("features", tc.reply)
			s.managed.launcher = l
			s.managed.probe(t.Context())
			if !s.managed.available.Load() {
				t.Fatal("the launcher must stay available")
			}
			caps, _ := s.advertisement()
			if got := hasCapability(caps, memoryMaxCapability); got != tc.advertise {
				t.Fatalf("advertised=%t, want %t (%v)", got, tc.advertise, caps)
			}
		})
	}
	// It is withdrawn again when a later probe finds an older launcher, and the heartbeat is triggered.
	s := newScriptRunner(t, nil)
	changes := 0
	s.managed.onChange = func() { changes++ }
	l := &fakeLauncher{}
	l.handle("features", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, OK: true, Features: []string{launcherFeatureMemoryMax}}, nil
	})
	s.managed.launcher = l
	s.managed.probe(t.Context())
	l.handle("features", func(launcherRequest) (launcherReply, error) { return launcherReply{V: 1, Error: launcherErrOp}, nil })
	s.managed.probe(t.Context())
	if caps, _ := s.advertisement(); hasCapability(caps, memoryMaxCapability) {
		t.Fatalf("still advertised: %v", caps)
	}
	if changes != 2 { // advertised, withdrawn (the launcher was available already)
		t.Fatalf("changes %d", changes)
	}
}

// The limit of the claim reaches the launcher request (managedRequest.memory is what launcherRequest.MemoryMax carries,
// see TestManagedStartCarriesTheJobMemory), and without one the request has none.
func TestCentralScriptClaimCarriesMemoryMaxToTheLauncherRequest(t *testing.T) {
	const content = "echo hi\n"
	for name, limit := range map[string]*int64{"a limit": ptrInt64(3 << 30), "none": nil} {
		t.Run(name, func(t *testing.T) {
			offer := scriptOffer(1)
			offer.Script.SHA256, offer.Script.Size = digestHex([]byte(content)), len(content)
			offer.MemoryMax = limit
			c := newCentralScriptRun(t, offer, nil)
			c.cached(t, content)
			c.drive(t)
			reqs := c.hook.requests()
			if len(reqs) != 1 {
				t.Fatalf("runManaged calls: %d", len(reqs))
			}
			want := uint64(0)
			if limit != nil {
				want = uint64(*limit)
			}
			if reqs[0].memory != want {
				t.Fatalf("memory %d, want %d", reqs[0].memory, want)
			}
		})
	}
}

// The same for a Local tick: the grant's limit, kept in the state, reaches the request of the tick's run.
func TestLocalTickCarriesMemoryMaxToTheLauncherRequest(t *testing.T) {
	f := newLocalScriptFixture(t)
	f.grant = func(g *localGrant) { g.MemoryMax = ptrInt64(5 << 30) }
	f.own()
	f.advance(2 * time.Minute)
	f.tick()
	f.settle()
	reqs := f.hook.requests()
	if len(reqs) != 1 || reqs[0].memory != 5<<30 {
		t.Fatalf("requests %+v", reqs)
	}
}

func ptrInt64(v int64) *int64 { return &v }

// Format 4 (an overlap policy other than skip) with a limit: the line comes after the policy pair. The literal is the one
// of backend TestLocalScriptDigestCoversMemoryMax.
func TestLocalScriptDigestFormat4CoversMemoryMax(t *testing.T) {
	g := scriptGrant()
	policy, parallel := policyParallel, 4
	g.ConcurrencyPolicy, g.MaxParallel = &policy, &parallel
	mem := int64(512 << 20)
	g.MemoryMax = &mem
	if got := localScriptDigestOf(g); got != "ad8570efe4a31b4d54cd976c16efdc09e1a3a0ca37ef981fe5d216ce3b9f8c69" {
		t.Fatalf("format 4 with memory_max: %s", got)
	}
}

func capReply(features ...string) func(launcherRequest) (launcherReply, error) {
	return func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, OK: true, Features: features}, nil
	}
}

// A launcher that says it cannot compute the machine memory cap: nothing that needs the launcher is offered, the
// capabilities return when it can, and a plain in-process catalog is untouched.
func TestUncomputableMemoryCapWithdrawsManagedCapabilities(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	s := newScriptRunner(t, nil)
	changes := 0
	s.managed.onChange = func() { changes++ }
	l := &fakeLauncher{}
	s.managed.launcher = l
	gated := []string{taskLauncherCapability, managedScriptCapability, memoryMaxCapability}
	has := func() map[string]bool {
		caps, _ := s.advertisement()
		out := map[string]bool{}
		for _, c := range gated {
			out[c] = hasCapability(caps, c)
		}
		return out
	}
	l.handle("features", capReply(launcherFeatureMemoryMax))
	s.managed.probe(t.Context())
	for c, ok := range has() {
		if !ok {
			t.Fatalf("%s missing while the cap is computable", c)
		}
	}
	l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown))
	s.managed.probe(t.Context())
	s.managed.probe(t.Context()) // later polls: no more log lines and no more heartbeats
	for c, ok := range has() {
		if ok {
			t.Fatalf("%s still advertised", c)
		}
	}
	if !s.managed.available.Load() || s.managed.usable() {
		t.Fatal("the launcher answers but is not usable")
	}
	if n := strings.Count(logs.String(), "cannot compute the machine memory cap"); n != 1 {
		t.Fatalf("%d log lines:\n%s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "memory_max") {
		t.Fatal("the line must say how to fix it")
	}
	if changes != 2 { // advertised, withdrawn
		t.Fatalf("changes %d", changes)
	}
	l.handle("features", capReply(launcherFeatureMemoryMax))
	s.managed.probe(t.Context())
	for c, ok := range has() {
		if !ok {
			t.Fatalf("%s did not come back", c)
		}
	}
	if changes != 3 || strings.Count(logs.String(), "can compute the machine memory cap again") != 1 {
		t.Fatalf("changes %d\n%s", changes, logs.String())
	}
}

func TestUncomputableMemoryCapCases(t *testing.T) {
	for name, tc := range map[string]struct {
		features []string
		fixed    bool
		offered  bool
	}{
		"an older launcher, no report":      {[]string{launcherFeatureMemoryMax}, false, true},
		"reported, fixed runner.json cap":   {[]string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown}, true, true},
		"reported, no fixed cap":            {[]string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown}, false, false},
		"reported by a launcher w/o memmax": {[]string{launcherFeatureMemoryCapUnknown}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			s.managed.fixedCap = tc.fixed
			l := &fakeLauncher{}
			l.handle("features", capReply(tc.features...))
			s.managed.launcher = l
			s.managed.probe(t.Context())
			caps, _ := s.advertisement()
			if got := hasCapability(caps, managedScriptCapability); got != tc.offered {
				t.Fatalf("managed_script/1 advertised=%t (%v)", got, caps)
			}
		})
	}
	// The report is only read from an answered, OK reply.
	s := newScriptRunner(t, nil)
	l := &fakeLauncher{}
	l.handle("features", func(launcherRequest) (launcherReply, error) {
		return launcherReply{V: 1, Error: launcherErrOp, Features: []string{launcherFeatureMemoryCapUnknown}}, nil
	})
	s.managed.launcher = l
	s.managed.probe(t.Context())
	if s.managed.capUnknown.Load() {
		t.Fatal("a refused reply must not set it")
	}
}

func TestFixedMemoryCapConfig(t *testing.T) {
	g, p := unitLimit{MemoryMax: "3G"}, unitLimit{MemoryMax: "50%"}
	root := &allowRoot{}
	for name, tc := range map[string]struct {
		e    executionConfig
		want bool
	}{
		"none":                 {executionConfig{}, false},
		"fixed non-root":       {executionConfig{Limits: unitLimits{NonRoot: g}}, true},
		"percentage":           {executionConfig{Limits: unitLimits{NonRoot: p}}, false},
		"root needs its own":   {executionConfig{AllowRoot: root, Limits: unitLimits{NonRoot: g}}, false},
		"both fixed with root": {executionConfig{AllowRoot: root, Limits: unitLimits{NonRoot: g, Root: g}}, true},
		"root percentage":      {executionConfig{AllowRoot: root, Limits: unitLimits{NonRoot: g, Root: p}}, false},
	} {
		if got := tc.e.fixedMemoryCap(); got != tc.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}

// With the cap uncomputable, launcher catalog entries and managed starts are refused, in-process catalog is not.
func TestUncomputableMemoryCapCatalog(t *testing.T) {
	for _, model := range []string{catalogExecInProcess, catalogExecLauncher} {
		t.Run(model, func(t *testing.T) {
			s := newCatalogRunner(t, func(e *executionConfig) { e.CatalogExec = model })
			l := &fakeLauncher{}
			l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown))
			s.managed.launcher = l
			s.managed.needV2 = model == catalogExecLauncher
			s.managed.probe(t.Context())
			caps, _ := s.advertisement()
			// catalog_launcher/1 describes the model and stays (the unavailable-launcher incident needs it without
			// task_launcher/1).
			if hasCapability(caps, catalogLauncherCapability) != (model == catalogExecLauncher) || hasCapability(caps, taskLauncherCapability) {
				t.Fatalf("caps %v", caps)
			}
			keys := s.catalogKeys()
			if (model == catalogExecInProcess) != (len(keys) > 0) {
				t.Fatalf("catalog keys %v", keys)
			}
		})
	}
}

// A start is refused as launcher_unavailable while the cap is unknown, whatever the launcher answers otherwise.
func TestUncomputableMemoryCapRefusesStarts(t *testing.T) {
	const content = "echo hi\n"
	s := newScriptRunner(t, nil)
	s.cached(t, content)
	plan, _ := s.plan(content)
	l := &fakeLauncher{}
	l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown))
	s.managed.launcher = l
	s.managed.probe(t.Context())
	if _, refused := s.prepareManaged(t.Context(), plan); refused == nil {
		t.Fatal("started with the cap unknown")
	} else {
		wantDenied(t, refused, reasonLauncherUnavailable)
	}
	l.handle("features", capReply(launcherFeatureMemoryMax))
	s.managed.probe(t.Context())
	if _, refused := s.prepareManaged(t.Context(), plan); refused != nil {
		t.Fatalf("refused after recovery: %+v", refused)
	}
}

// A features call that gets no answer keeps the last report; an answer without it clears it.
func TestUncomputableMemoryCapKeptWithoutAnAnswer(t *testing.T) {
	s := newScriptRunner(t, nil)
	l := &fakeLauncher{}
	s.managed.launcher = l
	l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown))
	s.managed.probeFeatures(t.Context())
	l.handle("features", func(launcherRequest) (launcherReply, error) { return launcherReply{}, errors.New("closed") })
	s.managed.probeFeatures(t.Context())
	if !s.managed.capUnknown.Load() {
		t.Fatal("cleared by a failed call")
	}
	l.handle("features", capReply(launcherFeatureMemoryMax))
	s.managed.probeFeatures(t.Context())
	if s.managed.capUnknown.Load() {
		t.Fatal("not cleared by an answer")
	}
}

// Only the root class's cap is uncomputable (the launcher says memory_cap_unknown_root): the launcher works, so
// task_launcher/1, managed_script/1, memory_max/1 and non-root catalog entries stay; the heartbeat says root false, root
// catalog entries are withheld and a root start is refused as config_refused. Non-root starts are not.
func TestRootOnlyMemoryCapUnknownNarrows(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	const content = "echo hi\n"
	s := rootCatalogRunner(t)
	s.cached(t, content)
	changes := 0
	s.managed.onChange = func() { changes++ }
	l := &fakeLauncher{}
	s.managed.launcher = l
	rootPlan := func() managedPlan {
		p, _ := s.plan(content)
		p.runAs = runAsRoot
		return p
	}
	catalogRootPlan := func() managedPlan {
		return managedPlan{id: managedAttempt, jobID: execJob, runAs: runAsRoot, limit: time.Hour,
			catalog: &task{Executable: "/usr/bin/id", WorkingDir: "/"}}
	}

	l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown, launcherFeatureMemoryCapUnknownRoot))
	s.managed.probe(t.Context())
	s.managed.probe(t.Context()) // no more log lines and no more heartbeats
	caps, profile := s.advertisement()
	for _, c := range []string{taskLauncherCapability, managedScriptCapability, memoryMaxCapability} {
		if !hasCapability(caps, c) {
			t.Fatalf("%s withdrawn for a root-only report: %v", c, caps)
		}
	}
	if profile.Root == nil || *profile.Root || profile.Launcher == nil || !*profile.Launcher || profile.ManagedScripts == nil || !*profile.ManagedScripts {
		t.Fatalf("profile root=%v launcher=%v scripts=%v", profile.Root, profile.Launcher, profile.ManagedScripts)
	}
	if s.managed.capUnknown.Load() || !s.managed.capUnknownRoot.Load() || !s.managed.usable() || !s.managed.usableFor(false) || s.managed.usableFor(true) {
		t.Fatal("wrong state for a root-only report")
	}
	if keys := s.catalogKeys(); len(keys) != 1 || keys[0].ID != "plain" {
		t.Fatalf("catalog keys %+v: only the non-root entry stays", keys)
	}
	nonRoot, _ := s.plan(content)
	if _, refused := s.prepareManaged(t.Context(), nonRoot); refused != nil {
		t.Fatalf("non-root start refused: %+v", refused)
	}
	for name, p := range map[string]managedPlan{"root script": rootPlan(), "root catalog": catalogRootPlan()} {
		_, refused := s.prepareManaged(t.Context(), p)
		wantDenied(t, refused, reasonConfigRefused)
		if !strings.Contains(refused.log, "root.memory_max") {
			t.Fatalf("%s: the reason must say how to fix it: %q", name, refused.log)
		}
	}
	if n := strings.Count(logs.String(), "cannot compute the root memory cap"); n != 1 || changes != 2 { // memory_max/1 appeared, the root class withdrawn
		t.Fatalf("%d log lines, %d changes:\n%s", n, changes, logs.String())
	}

	// Recovery.
	l.handle("features", capReply(launcherFeatureMemoryMax))
	s.managed.probe(t.Context())
	if _, refused := s.prepareManaged(t.Context(), rootPlan()); refused != nil {
		t.Fatalf("root refused after recovery: %+v", refused)
	}
	if _, profile := s.advertisement(); !*profile.Root || len(s.catalogKeys()) != 2 {
		t.Fatal("root not offered again")
	}
	if changes != 3 || strings.Count(logs.String(), "can compute the root memory cap again") != 1 {
		t.Fatalf("changes %d\n%s", changes, logs.String())
	}
}

// Everything the report can be, as a new runner reads it (the old launcher sends nothing; a launcher with only the
// root string is the reply of choice (b), still narrowed).
func TestMemoryCapReportCases(t *testing.T) {
	for name, tc := range map[string]struct {
		features              []string
		unknown, rootOnly     bool
		nonRootOK, rootOK, tk bool // non-root managed start allowed, root start allowed, task_launcher/1
	}{
		"new runner, old launcher (no report)": {[]string{launcherFeatureMemoryMax}, false, false, true, true, true},
		"non-root unknown (root too or not)":   {[]string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown}, true, false, false, false, false},
		"root only":                            {[]string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown, launcherFeatureMemoryCapUnknownRoot}, false, true, true, false, true},
		"root only, root string alone":         {[]string{launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknownRoot}, false, true, true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newScriptRunner(t, nil)
			l := &fakeLauncher{}
			l.handle("features", capReply(tc.features...))
			s.managed.launcher = l
			s.managed.probe(t.Context())
			if s.managed.capUnknown.Load() != tc.unknown || s.managed.capUnknownRoot.Load() != tc.rootOnly {
				t.Fatalf("unknown=%t root-only=%t", s.managed.capUnknown.Load(), s.managed.capUnknownRoot.Load())
			}
			if s.managed.usableFor(false) != tc.nonRootOK || s.managed.usableFor(true) != tc.rootOK {
				t.Fatalf("usableFor false=%t true=%t", s.managed.usableFor(false), s.managed.usableFor(true))
			}
			caps, _ := s.advertisement()
			if hasCapability(caps, taskLauncherCapability) != tc.tk {
				t.Fatalf("caps %v", caps)
			}
		})
	}
	// The runner's own fixed cap ignores the report, the root string included; an unanswered probe keeps it.
	s := newScriptRunner(t, nil)
	s.managed.fixedCap = true
	l := &fakeLauncher{}
	l.handle("features", capReply(launcherFeatureMemoryMax, launcherFeatureMemoryCapUnknown, launcherFeatureMemoryCapUnknownRoot))
	s.managed.launcher = l
	s.managed.probeFeatures(t.Context())
	if s.managed.capUnknown.Load() || s.managed.capUnknownRoot.Load() {
		t.Fatal("a fixed runner.json cap must ignore the report")
	}
	s.managed.fixedCap = false
	s.managed.probeFeatures(t.Context())
	l.handle("features", func(launcherRequest) (launcherReply, error) { return launcherReply{}, errors.New("closed") })
	s.managed.probeFeatures(t.Context())
	if !s.managed.capUnknownRoot.Load() {
		t.Fatal("a failed call must keep the last root-only report")
	}
}
