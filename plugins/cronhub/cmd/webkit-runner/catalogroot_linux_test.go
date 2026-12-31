package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Root catalog entries in the heartbeat (managed-scripts.md 4.3, T13): each catalog entry carries root true when it
// runs as uid 0, and the heartbeat adds catalog_root/1 (always, with the digests and root_withheld/1). A refusal is
// never answered with a smaller body.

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

// heartbeatServer decodes the heartbeat strictly into the members of the current body, as backend decodeBody does,
// and refuses it with a 422 naming the first member it cannot decode while refuse is set.
type heartbeatServer struct {
	mu     sync.Mutex
	refuse bool
	bodies []map[string]any
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func (f *heartbeatServer) handler(t *testing.T) http.HandlerFunc {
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
			Tasks        []heartbeatTask   `json:"tasks"`
			Capabilities []string          `json:"capabilities"`
			Profile      *heartbeatProfile `json:"profile"`
		}
		if f.refuse || decodeJSON(bytes.NewReader(data.Bytes()), &known) != nil {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": "validation_failed", "status": 422,
				"errors": []map[string]any{{"pointer": "/tasks/0/root", "code": "unknown_field"}, {"pointer": "bad pointer\n", "code": "x y"}}})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *heartbeatServer) last() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[len(f.bodies)-1]
}

func (f *heartbeatServer) count() int {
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

func TestHeartbeatSendsRootFlagsDigestsAndCapabilities(t *testing.T) {
	s := rootCatalogRunner(t)
	f := &heartbeatServer{}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	if f.count() != 1 {
		t.Fatalf("%d requests", f.count())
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

// A refusal of the heartbeat (422 included) is an error and nothing else: the next heartbeat carries the same members,
// whatever the server named, and the fields the answer names reach the log only in the shape refusedFields allows.
func TestHeartbeatRefusalNeverReducesTheBody(t *testing.T) {
	s := rootCatalogRunner(t)
	f := &heartbeatServer{refuse: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	var refused *statusError
	for i := 0; i < 2; i++ {
		err := client.heartbeat(t.Context(), s.catalogKeys())
		if !errors.As(err, &refused) || refused.status != http.StatusUnprocessableEntity || retryable(err) {
			t.Fatalf("heartbeat %d: %v", i, err)
		}
	}
	if f.count() != 2 || !reflect.DeepEqual(f.bodies[0], f.bodies[1]) {
		t.Fatalf("%d requests, bodies differ: %v", f.count(), f.bodies)
	}
	if !reflect.DeepEqual(refused.problems, []string{"/tasks/0/root unknown_field"}) {
		t.Fatalf("problems %q", refused.problems)
	}
	caps := bodyCaps(f.last())
	for _, want := range []string{catalogRootCapability, catalogDigestCapability, rootWithheldCapability} {
		if !slices.Contains(caps, want) {
			t.Fatalf("capabilities %v lack %s", caps, want)
		}
	}
}

// The refusal is logged with the fields it names, at most once per heartbeatRefusedLogEvery, and only for a 422.
func TestRefusedHeartbeatIsLoggedOncePerInterval(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	r := &runner{now: func() time.Time { return now }}
	refused := &statusError{status: http.StatusUnprocessableEntity, code: "validation_failed", problems: []string{"/tasks/0/root unknown_field"}}
	r.logRefusedHeartbeat(&statusError{status: http.StatusServiceUnavailable})
	r.logRefusedHeartbeat(&transportError{})
	if out.Len() != 0 {
		t.Fatalf("logged a failure that is not a refusal: %q", out.String())
	}
	r.logRefusedHeartbeat(refused)
	now = now.Add(heartbeatRefusedLogEvery - time.Second)
	r.logRefusedHeartbeat(refused)
	if got := strings.Count(out.String(), "refused the heartbeat"); got != 1 || !strings.Contains(out.String(), "/tasks/0/root unknown_field") {
		t.Fatalf("%d lines before the interval ended: %q", got, out.String())
	}
	now = now.Add(2 * time.Second)
	r.logRefusedHeartbeat(refused)
	if got := strings.Count(out.String(), "refused the heartbeat"); got != 2 {
		t.Fatalf("%d lines after the interval: %q", got, out.String())
	}
}

// The floor refusal (the runner is older than the server accepts) is named in the log line, with its code and fields.
func TestProtocolFloorRefusalIsNamedInTheLog(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := &runner{now: func() time.Time { return time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC) }}
	r.logRefusedHeartbeat(&statusError{status: http.StatusUnprocessableEntity, code: "runner_protocol_too_old", problems: []string{"/capabilities required"}})
	for _, want := range []string{"runner_protocol_too_old", "/capabilities required", "older than the server accepts"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("log %q lacks %q", out.String(), want)
		}
	}
}

// A machine that withholds root says why, and which root entries it leaves out, in every heartbeat.
func TestHeartbeatCarriesTheRootWithheldReason(t *testing.T) {
	s := rootCatalogRunner(t)
	s.switches.state.Store(1) // deny-root kill switch: the launcher works, root is withheld
	f := &heartbeatServer{}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || f.count() != 1 {
		t.Fatalf("%v, %d requests", err, f.count())
	}
	p, _ := f.last()["profile"].(map[string]any)
	if p["root_withheld"] != rootWithheldDenyRoot || p["root"] != false || p["slots"] == nil {
		t.Fatalf("profile %v", p)
	}
	if tasks, _ := p["root_withheld_tasks"].([]any); len(tasks) != 1 || tasks[0].(map[string]any)["task_id"] != "rooted" {
		t.Fatalf("the withheld root entry is not named: %v", p)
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
			if got := s.rootWithheld(s.takeSnapshot(), true); got != want {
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

// disjoint reports a task reference named both in the heartbeat's tasks and in profile.root_withheld_tasks.
func disjoint(tasks []heartbeatTask, profile *heartbeatProfile) (taskKey, bool) {
	for _, t := range tasks {
		if slices.Contains(profile.RootWithheldTasks, t.taskKey) {
			return t.taskKey, false
		}
	}
	return taskKey{}, true
}

// One heartbeat reads the deny-root switch and the launcher's cap report once. A flip between building the catalog
// and building the profile (the digests can be slow) must not name a root entry in both lists: the server refuses
// such a heartbeat with 422 duplicate.
func TestHeartbeatListsAreDisjointWhenTheInputsFlipBetweenThem(t *testing.T) {
	rooted := taskKey{"rooted", "2", "p", "1"}
	flips := map[string]struct {
		before func(s *scriptRunner) // state when the snapshot is taken
		flip   func(s *scriptRunner) // change made after the catalog was built, before the profile
	}{
		"deny-root set":        {func(s *scriptRunner) {}, func(s *scriptRunner) { s.switches.state.Store(1) }},
		"deny-root cleared":    {func(s *scriptRunner) { s.switches.state.Store(1) }, func(s *scriptRunner) { s.switches.state.Store(0) }},
		"root cap unknown":     {func(s *scriptRunner) {}, func(s *scriptRunner) { s.managed.capUnknownRoot.Store(true) }},
		"root cap known again": {func(s *scriptRunner) { s.managed.capUnknownRoot.Store(true) }, func(s *scriptRunner) { s.managed.capUnknownRoot.Store(false) }},
	}
	for name, tc := range flips {
		t.Run(name, func(t *testing.T) {
			s := rootCatalogRunner(t)
			tc.before(s)
			snap := s.takeSnapshot()
			tasks := s.catalogKeysIn(snap)
			tc.flip(s) // the slow part of the heartbeat is over; the inputs changed
			_, profile := s.advertisementIn(snap)
			if key, ok := disjoint(tasks, profile); !ok {
				t.Fatalf("%v is in tasks and in root_withheld_tasks", key)
			}
			inTasks := slices.ContainsFunc(tasks, func(h heartbeatTask) bool { return h.taskKey == rooted })
			inWithheld := slices.Contains(profile.RootWithheldTasks, rooted)
			if inTasks == inWithheld {
				t.Fatalf("the root entry must be in exactly one list: tasks %t, withheld %t", inTasks, inWithheld)
			}
			// The old way (a fresh read for the profile) overlaps, which is what the snapshot prevents.
			if _, fresh := s.advertisement(); inTasks && !slices.Contains(fresh.RootWithheldTasks, rooted) {
				t.Fatal("the flip did not change the fresh profile, so this case proves nothing")
			}
		})
	}
}

// sendHeartbeat sends disjoint lists, and drops a withheld reference that still reached tasks.
func TestSendHeartbeatListsAreDisjointAndWithheldIsSubtracted(t *testing.T) {
	s := rootCatalogRunner(t)
	s.switches.state.Store(1)
	f := &heartbeatServer{}
	s.client = testHTTPS(t, f.handler(t))
	s.client.advertise = s.advertisement
	if err := s.sendHeartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	if got := bodyRootFlags(body); !reflect.DeepEqual(got, map[string]any{"plain": nil}) {
		t.Fatalf("tasks %v", got)
	}
	profile := body["profile"].(map[string]any)
	if profile["root_withheld"] != rootWithheldDenyRoot || len(profile["root_withheld_tasks"].([]any)) != 1 {
		t.Fatalf("profile %v", profile)
	}
	tasks := []heartbeatTask{{taskKey: taskKey{"plain", "1", "p", "1"}}, {taskKey: taskKey{"rooted", "2", "p", "1"}, Root: true}}
	got := withoutWithheld(tasks, []taskKey{{"rooted", "2", "p", "1"}})
	if len(got) != 1 || got[0].ID != "plain" {
		t.Fatalf("subtracted %+v", got)
	}
}
