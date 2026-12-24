package main

import (
	"encoding/json"
	"errors"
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
	catalog := assignment{attemptRef: attemptN(1), TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "1", ExpiresAt: scriptOffer(1).ExpiresAt}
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
