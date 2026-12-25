package main

import (
	"bytes"
	"encoding/json"
	"net/http"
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
	want := []heartbeatTask{
		{taskKey: taskKey{"plain", "1", "p", "1"}},
		{taskKey: taskKey{"rooted", "2", "p", "1"}, Root: true},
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
	mu     sync.Mutex
	aware  bool // the server was upgraded: it knows tasks[].root
	bodies []map[string]any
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
		if f.aware {
			into = &struct {
				binding
				Tasks        []heartbeatTask   `json:"tasks"`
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
	f := &rootUnawareServer{aware: true}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	body := f.last()
	if f.count() != 1 || client.proto.Load() != protoRootCatalog || !client.slotsAccepted() {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
	if got := bodyRootFlags(body); !reflect.DeepEqual(got, map[string]any{"plain": nil, "rooted": true}) {
		t.Fatalf("root flags %v (only true is sent)", got)
	}
	if caps := bodyCaps(body); !slices.Contains(caps, catalogRootCapability) || body["profile"] == nil {
		t.Fatalf("capabilities %v profile %v", caps, body["profile"])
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
	if f.count() != 2 || client.proto.Load() != protoFull || !client.slotsAccepted() {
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
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || f.count() != 3 {
		t.Fatalf("remembered level: %v, %d requests", err, f.count())
	}
	// The server is upgraded: the due probe sends the flags again and the runner stays at the newest level.
	f.mu.Lock()
	f.aware = true
	f.mu.Unlock()
	now = now.Add(2 * time.Second)
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil || client.proto.Load() != protoRootCatalog {
		t.Fatalf("probe: %v level %d", err, client.proto.Load())
	}
	if got := bodyRootFlags(f.last()); got["rooted"] != true {
		t.Fatalf("probe flags %v", got)
	}
}

// Without a root entry the newest level differs from the full one only by catalog_root/1, which every server that
// takes capabilities stores: an older server accepts it, so a machine without root catalog entries never steps down.
func TestHeartbeatWithoutRootEntriesNeverStepsDown(t *testing.T) {
	s := rootCatalogRunner(t)
	s.config.Tasks = s.config.Tasks[:1]
	f := &rootUnawareServer{}
	client := testHTTPS(t, f.handler(t))
	client.advertise = s.advertisement
	if err := client.heartbeat(t.Context(), s.catalogKeys()); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 || client.proto.Load() != protoRootCatalog {
		t.Fatalf("%d requests, level %d", f.count(), client.proto.Load())
	}
}
