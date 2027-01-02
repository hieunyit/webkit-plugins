//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// The runner decodes every server reply strictly (decodeJSON: DisallowUnknownFields), by design: a member the server
// adds must be gated by a capability the runner advertises. A runner struct that lacks a member the server sends for
// an advertising runner therefore turns the whole reply into a bodyError. This is how a batched check lost every
// answer once cancel_requested was missing from attemptCheck. These tests read the plugin's OpenAPI (the hand-written
// contract the server's replies are meant to follow; server against OpenAPI is not checked mechanically, only the
// runner against OpenAPI is) and require every reply struct of the runner to declare every property the
// OpenAPI gives that reply.
//
// Not checked here: the enrollment and renewal credential replies (the credentials struct). They belong to Webkit
// core, are not in this plugin's OpenAPI, and are covered by core's own contract: the reply is frozen at exactly
// certificate_pem, token, generation, expires_at, scope_id and env (webkit#213, TestMachineCredentialReplyFrozen in
// go/internal/core/auth), so the strict decoding of credentials stays safe. The launcher reply is a local
// socket protocol, not a server reply.

const openAPIPath = "../../api/cronhub.openapi.yaml"

type openAPIDoc struct {
	Components struct {
		Schemas map[string]openAPISchema `yaml:"schemas"`
	} `yaml:"components"`
}

type openAPISchema struct {
	Ref        string                   `yaml:"$ref"`
	Properties map[string]openAPISchema `yaml:"properties"`
	Items      *openAPISchema           `yaml:"items"`
}

func loadOpenAPI(t *testing.T) openAPIDoc {
	t.Helper()
	data, err := os.ReadFile(openAPIPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc openAPIDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// properties returns the property names of schema, resolved through a component $ref and an array items.
func (d openAPIDoc) properties(t *testing.T, s openAPISchema) []string {
	t.Helper()
	if s.Items != nil {
		return d.properties(t, *s.Items)
	}
	if s.Ref != "" {
		name := strings.TrimPrefix(s.Ref, "#/components/schemas/")
		resolved, ok := d.Components.Schemas[name]
		if !ok {
			t.Fatalf("OpenAPI has no schema %s", name)
		}
		return d.properties(t, resolved)
	}
	var names []string
	for name := range s.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// jsonMembers lists the JSON member names a struct type decodes, embedded structs flattened like encoding/json does.
func jsonMembers(typ reflect.Type, into map[string]bool) {
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		switch {
		case name == "-":
		case f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct:
			jsonMembers(f.Type, into)
		case name != "":
			into[name] = true
		case f.IsExported():
			into[f.Name] = true
		}
	}
}

// replyContract pairs a runner reply struct with the OpenAPI schemas whose properties it must all declare. Several
// schemas mean one struct serves several replies (lease: start/check and renewal), and then it must cover each.
type replyContract struct {
	name    string
	typ     reflect.Type
	schemas []string
	// item selects the property whose array items are the schema (the batch envelope's attempts); empty is the schema itself.
	item string
	// exact also requires that the struct declares nothing the schemas do not (all of them together), which keeps a
	// struct from silently accepting members the contract does not allow.
	exact bool
}

func replyContracts() []replyContract {
	return []replyContract{
		{name: "claim", typ: reflect.TypeOf(assignment{}), schemas: []string{"Claim"}, exact: true},
		{name: "script reference", typ: reflect.TypeOf(scriptRef{}), schemas: []string{"ScriptRef"}, exact: true},
		{name: "start, check and renew", typ: reflect.TypeOf(lease{}), schemas: []string{"Lease", "LeaseRenewal"}, exact: true},
		{name: "batched check envelope", typ: reflect.TypeOf(checkBatchReply{}), schemas: []string{"AttemptsCheckReply"}, exact: true},
		{name: "batched check item", typ: reflect.TypeOf(attemptCheck{}), schemas: []string{"AttemptsCheckReply"}, item: "attempts", exact: true},
		{name: "script fetch", typ: reflect.TypeOf(fetchedScript{}), schemas: []string{"ScriptFetch"}, exact: true},
		{name: "local sync", typ: reflect.TypeOf(localSyncReply{}), schemas: []string{"LocalSyncReply"}, exact: true},
		{name: "local grant", typ: reflect.TypeOf(localGrant{}), schemas: []string{"LocalGrant"}, exact: true},
		{name: "local report", typ: reflect.TypeOf(localReportReply{}), schemas: []string{"LocalReportReply"}, exact: true},
	}
}

func TestRunnerReplyStructsCoverTheOpenAPIProperties(t *testing.T) {
	doc := loadOpenAPI(t)
	for _, c := range replyContracts() {
		t.Run(c.name, func(t *testing.T) {
			declared := map[string]bool{}
			jsonMembers(c.typ, declared)
			union := map[string]bool{}
			for _, schema := range c.schemas {
				root, ok := doc.Components.Schemas[schema]
				if !ok {
					t.Fatalf("OpenAPI has no schema %s", schema)
				}
				if c.item != "" {
					root = root.Properties[c.item]
				}
				props := doc.properties(t, root)
				if len(props) == 0 {
					t.Fatalf("schema %s lists no properties (the test would pass vacuously)", schema)
				}
				for _, p := range props {
					union[p] = true
					if !declared[p] {
						t.Errorf("%s: the server may send %q (OpenAPI %s) but %s does not declare it, so the strict decoder would refuse the whole reply", c.name, p, schema, c.typ)
					}
				}
			}
			if c.exact {
				for m := range declared {
					if !union[m] {
						t.Errorf("%s: %s declares %q, which no OpenAPI schema %v has", c.name, c.typ, m, c.schemas)
					}
				}
			}
		})
	}
}

// The contract test reads real struct tags; this proves the reading itself: an embedded struct is flattened, an
// untagged exported field uses its name, and "-" is skipped.
func TestJSONMembersFlattensEmbeddedStructs(t *testing.T) {
	type inner struct {
		A string `json:"a"`
	}
	type outer struct {
		inner
		B string `json:"b,omitempty"`
		C string
		D string `json:"-"`
	}
	got := map[string]bool{}
	jsonMembers(reflect.TypeOf(outer{}), got)
	if len(got) != 3 || !got["a"] || !got["b"] || !got["C"] {
		t.Fatalf("members = %v", got)
	}
}

// A check answer the runner cannot decode is logged, at most every ten minutes, on the single route too.
func TestUnreadableSingleCheckIsLogged(t *testing.T) {
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/attempts/check") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"canceled": false, "expires_at": time.Now().Add(time.Minute), "member_from_the_future": 1})
	})
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := &runner{client: client, now: func() time.Time { return now }}
	w := newAttemptWorker(attemptN(1))
	w.setStarted(now)
	r.register(w)
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{0, 1}, {2 * time.Second, 1}, {10*time.Minute + 2*time.Second, 2}} {
		now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Add(step.after)
		r.checkRound(t.Context())
		if got := strings.Count(logs.String(), "check answer could not be used"); got != step.want {
			t.Fatalf("after %s: %d log lines, want %d:\n%s", step.after, got, step.want, logs.String())
		}
	}
	if v := w.take(); v.canceled || v.lost {
		t.Fatalf("an unreadable answer must not deliver a verdict: %+v", v)
	}
}

// A batched answer that decodes but does not describe the attempts asked about is logged too (once per budget), and
// the round still asks the attempt on its own route.
func TestSemanticallyInvalidBatchedCheckIsLogged(t *testing.T) {
	var singles int
	client := testHTTPS(t, func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/attempts/check") {
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol_version": 1, "attempts": []map[string]any{{
				"attempt_id": attemptN(9).AttemptID, "canceled": false, "expires_at": time.Now().Add(time.Minute),
			}}})
			return
		}
		singles++
		_ = json.NewEncoder(w).Encode(map[string]any{"canceled": true, "expires_at": time.Now().Add(time.Minute)})
	})
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	r := &runner{client: client, now: func() time.Time { return now }}
	w := newAttemptWorker(attemptN(1))
	w.setStarted(now)
	r.register(w)
	r.checkRound(t.Context())
	now = now.Add(2 * time.Second)
	r.checkRound(t.Context())
	if got := strings.Count(logs.String(), "does not describe the attempts asked about"); got != 1 {
		t.Fatalf("%d log lines, want 1:\n%s", got, logs.String())
	}
	if singles != 2 {
		t.Fatalf("%d single checks, want 2", singles)
	}
	if v := w.take(); !v.canceled {
		t.Fatalf("the single route's answer was not delivered: %+v", v)
	}
}

// The log budget survives a clock that steps back: a reading before the last line counts as due, so a step cannot
// silence the line for the length of the step.
func TestUnreadableCheckLogSurvivesAClockStepBack(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	now := start
	r := &runner{now: func() time.Time { return now }}
	for _, step := range []struct {
		at   time.Time
		want int
	}{
		{start, 1},
		{start.Add(time.Minute), 1},
		{start.Add(-time.Hour), 2},               // the clock stepped back an hour: due at once
		{start.Add(-time.Hour + time.Minute), 2}, // and the budget counts from the new reading
		{start.Add(-time.Hour + 11*time.Minute), 3},
	} {
		now = step.at
		r.logUnreadableCheck("check answer")
		if got := strings.Count(logs.String(), "check answer could not be used"); got != step.want {
			t.Fatalf("at %s: %d log lines, want %d", step.at, got, step.want)
		}
	}
}
