package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"
)

// Root catalog entries in the heartbeat (managed-scripts.md 4.3, T13): each catalog entry carries root true when it
// runs as uid 0, and the heartbeat adds catalog_root/1. A server before the flag decodes strictly and refuses the
// member; the runner then steps down to the full level without the flags and without the capability, keeps its
// profile, and probes the newest level again later.

func rootCatalogRunner(t *testing.T) *scriptRunner {
	t.Helper()
	s := newScriptRunner(t, nil)
	s.config.Tasks = []task{
		{ID: "plain", Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 65534, GID: 65534, TimeoutSeconds: 60},
		{ID: "rooted", Version: "2", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 0, GID: 0, TimeoutSeconds: 60},
	}
	return s
}

func TestCatalogKeysMarkRootEntries(t *testing.T) {
	s := rootCatalogRunner(t)
	got := s.catalogKeys()
	sum := sha256.Sum256(mustReadFile(t, "/usr/bin/dash"))
	digest := hex.EncodeToString(sum[:])
	want := []heartbeatTask{
		{taskKey: taskKey{"plain", "1", "p", "1"}, SHA256: digest},
		{taskKey: taskKey{"rooted", "2", "p", "1"}, Root: true, SHA256: digest},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog keys %+v", got)
	}
	// A root entry that cannot run (launcher down, deny-root) is not advertised at all, so it is neither offered nor
	// marked: the center cannot start it.
	s.managed.setAvailable(false, "down")
	if got := s.catalogKeys(); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("launcher down: %+v", got)
	}
}

// rootUnawareServer is a 0.6 server before the flag: it decodes the heartbeat strictly into the fields it knows
// (capabilities and profile, but tasks without root), as backend decodeBody does.
type rootUnawareServer struct {
	mu       sync.Mutex
	aware    bool // the server was upgraded: it knows tasks[].root
	digest   bool // and tasks[].sha256
	withheld bool // and profile.root_withheld
	bodies   []map[string]any
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type rootOnlyTask struct {
	taskKey
	Root bool `json:"root,omitempty"`
}

func (f *rootUnawareServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		data := new(bytes.Buffer)
		_, _ = data.ReadFrom(req.Body)
		var loose map[string]any
		_ = json.Unmarshal(data.Bytes(), &loose)
		f.bodies = append(f.bodies, loose)
		var known struct {
			binding
			Tasks        []taskKey         `json:"tasks"`
			Capabilities []string          `json:"capabilities"`
			Profile      *heartbeatProfile `json:"profile"`
		}
		var into any = &known
		switch {
		case f.digest && f.withheld:
			into = &struct {
				binding
				Tasks        []heartbeatTask   `json:"tasks"`
				Capabilities []string          `json:"capabilities"`
				Profile      *heartbeatProfile `json:"profile"`
			}{}
		case f.digest:
			into = &struct {
				binding
				Tasks        []heartbeatTask `json:"tasks"`
				Capabilities []string        `json:"capabilities"`
				Profile      *struct {
					Slots          int      `json:"slots"`
					MaxRunSeconds  int      `json:"max_run_seconds"`
					Accounts       []string `json:"accounts"`
					Root           *bool    `json:"root"`
					Interpreters   []string `json:"interpreters"`
					ManagedScripts *bool    `json:"managed_scripts"`
					Launcher       *bool    `json:"launcher"`
				} `json:"profile"`
			}{}
		case f.aware:
			into = &struct {
				binding
				Tasks        []rootOnlyTask    `json:"tasks"`
				Capabilities []string          `json:"capabilities"`
				Profile      *heartbeatProfile `json:"profile"`
			}{}
		}
		if err := decodeJSON(bytes.NewReader(data.Bytes()), into); err != nil {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/root", "code": "unknown_field"}}})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *rootUnawareServer) last() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[len(f.bodies)-1]
}

func (f *rootUnawareServer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}

func bodyCaps(body map[string]any) []string {
	var out []string
	for _, c := range body["capabilities"].([]any) {
		out = append(out, c.(string))
	}
	return out
}

func bodyRootFlags(body map[string]any) map[string]any {
	out := map[string]any{}
	for _, item := range body["tasks"].([]any) {
		ref := item.(map[string]any)
		out[ref["task_id"].(string)] = ref["root"]
	}
	return out
}

func TestHeartbeatSendsRootFlagsToAServerThatKnowsThem(t *testing.T) {
	s := rootCatalogRunner(t)
	f := &rootUnawareServer{aware: true, digest: true, withheld: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	if f.count() != 1 || client.proto.Load() != protoRootWithheld || !client.slotsAccepted() {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
	if got := bodyRootFlags(body); !reflect.DeepEqual(got, map[string]any{"plain": nil, "rooted": true}) {
		t.Fatalf("root flags %v (only true is sent)", got)
	}
	if caps := bodyCaps(body); !slices.Contains(caps, catalogRootCapability) || !slices.Contains(caps, catalogDigestCapability) || !slices.Contains(caps, rootWithheldCapability) || body["profile"] == nil {
		t.Fatalf("capabilities %v profile %v", caps, body["profile"])
	}
	for _, item := range body["tasks"].([]any) {
		if d, _ := item.(map[string]any)["sha256"].(string); len(d) != 64 {
			t.Fatalf("digest %v", item)
		}
	}
}

func TestHeartbeatStepsDownWhenTheServerRefusesRootFlags(t *testing.T) {
	s := rootCatalogRunner(t)
	f := &rootUnawareServer{}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	client.clock = func() time.Time { return now }
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	// Refused at the newest level, accepted at the full one: references only, no catalog_root/1, the profile kept,
	// and the slots protocol stays on (the server does know it).
	body := f.last()
	if f.count() != 4 || client.proto.Load() != protoFull || !client.slotsAccepted() {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
	if got := bodyRootFlags(body); !reflect.DeepEqual(got, map[string]any{"plain": nil, "rooted": nil}) {
		t.Fatalf("root flags sent to a server that refused them: %v", got)
	}
	if caps := bodyCaps(body); slices.Contains(caps, catalogRootCapability) || !slices.Contains(caps, taskLauncherCapability) {
		t.Fatalf("capabilities after the step down %v", caps)
	}
	if profile, _ := body["profile"].(map[string]any); profile["root"] != true {
		t.Fatalf("the profile was dropped: %v", body)
	}
	// Before the probe is due: straight to the remembered level, one request.
	now = now.Add(heartbeatReprobe - time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || f.count() != 5 {
		t.Fatalf("remembered level: %v, %d requests", err, f.count())
	}
	// The server is upgraded: the due probe sends the flags again and the runner stays at the newest level.
	f.mu.Lock()
	f.aware, f.digest, f.withheld = true, true, true
	f.mu.Unlock()
	now = now.Add(2 * time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || client.proto.Load() != protoRootWithheld {
		t.Fatalf("probe: %v level %d", err, client.proto.Load())
	}
	if got := bodyRootFlags(f.last()); got["rooted"] != true {
		t.Fatalf("probe flags %v", got)
	}
}

// A server that knows the root flags but not the digests (the T13 release) refuses tasks[].sha256: the runner steps
// down by one level only. It keeps the root flags and catalog_root/1, drops the digests and catalog_digest/1, keeps
// the profile, and probes the digest level again later.
func TestHeartbeatStepsDownOneLevelWhenTheServerRefusesDigests(t *testing.T) {
	s := rootCatalogRunner(t)
	f := &rootUnawareServer{aware: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	client.clock = func() time.Time { return now }
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	if f.count() != 3 || client.proto.Load() != protoRootCatalog || !client.slotsAccepted() {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
	if got := bodyRootFlags(body); !reflect.DeepEqual(got, map[string]any{"plain": nil, "rooted": true}) {
		t.Fatalf("the root flags were lost with the digests: %v", got)
	}
	for _, item := range body["tasks"].([]any) {
		if _, has := item.(map[string]any)["sha256"]; has {
			t.Fatalf("a digest was sent to a server that refused it: %v", item)
		}
	}
	if caps := bodyCaps(body); !slices.Contains(caps, catalogRootCapability) || slices.Contains(caps, catalogDigestCapability) || body["profile"] == nil {
		t.Fatalf("capabilities %v profile %v", caps, body["profile"])
	}
	now = now.Add(heartbeatReprobe - time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || f.count() != 4 {
		t.Fatalf("remembered level: %v, %d requests", err, f.count())
	}
	f.mu.Lock()
	f.digest = true
	f.mu.Unlock()
	now = now.Add(2 * time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || client.proto.Load() != protoRootWithheld {
		t.Fatalf("probe: %v level %d", err, client.proto.Load())
	}
	if d, _ := f.last()["tasks"].([]any)[0].(map[string]any)["sha256"].(string); len(d) != 64 {
		t.Fatalf("probe sent no digest: %v", f.last()["tasks"])
	}
}

// A server that knows the digests but not profile.root_withheld (the release before this one) refuses the member only
// while the machine withholds root: the runner then steps down one level, keeps the digests, flags and profile, drops
// the member and root_withheld/1, and probes the top level again later. A machine that does not withhold root sends no
// member, so the same server accepts the top level at once.
func TestHeartbeatStepsDownOneLevelWhenTheServerRefusesRootWithheld(t *testing.T) {
	s := rootCatalogRunner(t)
	s.switches.state.Store(1) // deny-root kill switch: the launcher works, root is withheld
	f := &rootUnawareServer{aware: true, digest: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	client.clock = func() time.Time { return now }
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 || client.proto.Load() != protoCatalogDigest || !client.slotsAccepted() {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
	first, last := f.bodies[0], f.last()
	if p, _ := first["profile"].(map[string]any); p["root_withheld"] != rootWithheldDenyRoot {
		t.Fatalf("the top level did not carry the reason: %v", first["profile"])
	}
	if tasks, _ := first["profile"].(map[string]any)["root_withheld_tasks"].([]any); len(tasks) != 1 || tasks[0].(map[string]any)["task_id"] != "rooted" {
		t.Fatalf("the top level did not name the withheld root entry: %v", first["profile"])
	}
	p, _ := last["profile"].(map[string]any)
	if _, has := p["root_withheld_tasks"]; has {
		t.Fatalf("stepped-down profile still names the withheld entries: %v", p)
	}
	if _, has := p["root_withheld"]; has || p["root"] != false || p["slots"] == nil {
		t.Fatalf("stepped-down profile %v", p)
	}
	if caps := bodyCaps(last); slices.Contains(caps, rootWithheldCapability) || !slices.Contains(caps, catalogDigestCapability) || !slices.Contains(caps, catalogRootCapability) {
		t.Fatalf("stepped-down capabilities %v", caps)
	}
	for _, item := range last["tasks"].([]any) {
		if d, _ := item.(map[string]any)["sha256"].(string); len(d) != 64 {
			t.Fatalf("the digests were lost with the member: %v", item)
		}
	}
	// Before the probe is due: straight to the remembered level.
	now = now.Add(heartbeatReprobe - time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || f.count() != 3 {
		t.Fatalf("remembered level: %v, %d requests", err, f.count())
	}
	// The server is upgraded: the due probe carries the reason again.
	f.mu.Lock()
	f.withheld = true
	f.mu.Unlock()
	now = now.Add(2 * time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || client.proto.Load() != protoRootWithheld {
		t.Fatalf("probe: %v level %d", err, client.proto.Load())
	}
	if p, _ := f.last()["profile"].(map[string]any); p["root_withheld"] != rootWithheldDenyRoot {
		t.Fatalf("probe profile %v", p)
	}
}

// A root entry the host checks refused is not named as withheld (that is config_refused, not a root withdrawal), and the
// list is bounded at what the center takes.
func TestWithheldRootEntriesSkipRefusedEntriesAndStayBounded(t *testing.T) {
	s := rootCatalogRunner(t)
	s.switches.state.Store(1)
	s.config.refused = hostRefusals{catalog: map[taskKey]string{{"rooted", "2", "p", "1"}: "uid 0 holds the group docker"}}
	if _, profile := s.advertisement(); profile.RootWithheld != rootWithheldDenyRoot || len(profile.RootWithheldTasks) != 0 {
		t.Fatalf("a refused entry was named: %q %v", profile.RootWithheld, profile.RootWithheldTasks)
	}
	s.config.refused = hostRefusals{}
	s.config.Tasks = nil
	for i := 0; i < maxHeartbeatTasks+5; i++ {
		s.config.Tasks = append(s.config.Tasks, task{ID: fmt.Sprintf("root-%03d", i), Version: "1", PolicyID: "p", PolicyVersion: "1", Executable: "/usr/bin/dash", WorkingDir: "/", UID: 0, GID: 0, TimeoutSeconds: 60})
	}
	if got := s.withheldRootEntries(); len(got) != maxHeartbeatTasks {
		t.Fatalf("%d entries named, want the bound %d", len(got), maxHeartbeatTasks)
	}
}

// Why root is withheld, one cause at a time, and not at all while it is offered, never opted in to, or the launcher
// is down (profile.launcher false says that).
func TestAdvertisementSaysWhyRootIsWithheld(t *testing.T) {
	cases := []struct {
		name  string
		setup func(s *scriptRunner)
		root  bool
		why   string
	}{
		{"offered", func(s *scriptRunner) {}, true, ""},
		{"deny root", func(s *scriptRunner) { s.switches.state.Store(1) }, false, rootWithheldDenyRoot},
		{"refused root directory", func(s *scriptRunner) { s.config.refused.rootDir = "not owned by root" }, false, rootWithheldRootDir},
		{"memory cap unknown", func(s *scriptRunner) { s.managed.capUnknownRoot.Store(true) }, false, rootWithheldMemoryCap},
		{"deny root and refused directory report the switch", func(s *scriptRunner) {
			s.switches.state.Store(1)
			s.config.refused.rootDir = "x"
		}, false, rootWithheldDenyRoot},
		{"deny root wins over the memory cap", func(s *scriptRunner) {
			s.switches.state.Store(1)
			s.managed.capUnknownRoot.Store(true)
		}, false, rootWithheldDenyRoot},
		{"memory cap wins over the refused directory", func(s *scriptRunner) {
			s.config.refused.rootDir = "x"
			s.managed.capUnknownRoot.Store(true)
		}, false, rootWithheldMemoryCap},
		{"launcher down", func(s *scriptRunner) { s.managed.setAvailable(false, "down") }, false, ""},
		{"never opted in to root", func(s *scriptRunner) { s.config.Execution.AllowRoot = nil }, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := rootCatalogRunner(t)
			c.setup(s)
			_, profile := s.advertisement()
			if profile.Root == nil || *profile.Root != c.root || profile.RootWithheld != c.why {
				t.Fatalf("root %v withheld %q, want %v %q", profile.Root, profile.RootWithheld, c.root, c.why)
			}
			// The withheld root entries are named with the reason and only with it (the plain entry never is).
			// The entries named are exactly the root entries the heartbeat leaves out. A refused root directory alone
			// withholds root scripts only: the root catalog entry stays advertised, so it is not named.
			advertised := false
			for _, k := range s.catalogKeys() {
				advertised = advertised || k.ID == "rooted"
			}
			var want []taskKey
			if c.why != "" && !advertised {
				want = []taskKey{{"rooted", "2", "p", "1"}}
			}
			if !reflect.DeepEqual(profile.RootWithheldTasks, want) {
				t.Fatalf("withheld entries %v for %q, want %v", profile.RootWithheldTasks, c.why, want)
			}
			if c.name == "refused root directory" && (!advertised || want != nil) {
				t.Fatalf("a refused directory alone must keep the root catalog entry advertised and unnamed")
			}
		})
	}
}

// Every combination of the three causes reports the first of the precedence: deny_root, memory_cap_unknown,
// root_dir_refused (rootWithheldOrder, managed-scripts.md 4.3).
func TestRootWithheldPrecedenceOverEveryCombination(t *testing.T) {
	for mask := 0; mask < 8; mask++ {
		deny, dir, capUnknown := mask&1 != 0, mask&2 != 0, mask&4 != 0
		want := ""
		switch {
		case deny:
			want = rootWithheldDenyRoot
		case capUnknown:
			want = rootWithheldMemoryCap
		case dir:
			want = rootWithheldRootDir
		}
		t.Run(fmt.Sprintf("deny=%v dir=%v cap=%v", deny, dir, capUnknown), func(t *testing.T) {
			s := rootCatalogRunner(t)
			if deny {
				s.switches.state.Store(1)
			}
			if dir {
				s.config.refused.rootDir = "not owned by root"
			}
			s.managed.capUnknownRoot.Store(capUnknown)
			if got := s.rootWithheld(true, deny); got != want {
				t.Fatalf("rootWithheld = %q, want %q", got, want)
			}
			_, profile := s.advertisement()
			if profile.RootWithheld != want || (want == "") != (profile.Root != nil && *profile.Root) {
				t.Fatalf("advertised %q root %v, want %q", profile.RootWithheld, profile.Root, want)
			}
			// The cause blocks every job the incident cites: root catalog entries are withheld exactly when deny or the
			// cap holds (a refused directory alone withholds scripts only).
			if got := len(profile.RootWithheldTasks) > 0; got != (deny || capUnknown) {
				t.Fatalf("withheld entries %v, want non-empty %v", profile.RootWithheldTasks, deny || capUnknown)
			}
		})
	}
}

// The digest is sent for every entry, root or not, so unlike the root flag it costs a machine without root entries one
// step down against a server that does not know it (a 422 at the first heartbeat and at each probe), never more.
func TestHeartbeatWithoutRootEntriesStepsDownOnlyForTheDigest(t *testing.T) {
	s := rootCatalogRunner(t)
	s.config.Tasks = s.config.Tasks[:1]
	f := &rootUnawareServer{aware: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	if f.count() != 3 || client.proto.Load() != protoRootCatalog {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
}

// An entry whose executable cannot be hashed is still advertised, without a digest; the digest never blocks the entry.
func TestCatalogKeysWithoutADigestKeepTheEntry(t *testing.T) {
	s := rootCatalogRunner(t)
	if got := heartbeatTasks(s.catalogKeys(), protoRootCatalog); got[0].SHA256 != "" || got[1].SHA256 != "" || !got[1].Root {
		t.Fatalf("root level carries %+v", got)
	}
	if got := heartbeatTasks(s.catalogKeys(), protoFull); got[0].SHA256 != "" || got[1].Root {
		t.Fatalf("full level carries %+v", got)
	}
	if got := heartbeatTasks(s.catalogKeys(), protoCatalogDigest); got[0].SHA256 == "" || !got[1].Root {
		t.Fatalf("top level carries %+v", got)
	}
}

// The digest cache follows the catalog: an entry that left the configuration (or is withheld) loses its cached digest.
func TestCatalogKeysDropRemovedPathsFromTheDigestCache(t *testing.T) {
	s := rootCatalogRunner(t)
	s.config.Tasks[1].Executable = "/usr/bin/true"
	s.catalogKeys()
	s.digests.mu.Lock()
	before := len(s.digests.entries)
	s.digests.mu.Unlock()
	s.config.Tasks = s.config.Tasks[:1]
	s.catalogKeys()
	s.digests.mu.Lock()
	defer s.digests.mu.Unlock()
	if _, has := s.digests.entries["/usr/bin/true"]; has || len(s.digests.entries) >= before && before > 1 {
		t.Fatalf("cache %d -> %d entries, still has the removed path: %v", before, len(s.digests.entries), s.digests.entries)
	}
}
