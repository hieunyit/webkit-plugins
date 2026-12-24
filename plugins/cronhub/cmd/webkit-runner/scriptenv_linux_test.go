package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseArgumentsAcceptsStringsIntegersAndBooleans(t *testing.T) {
	got, err := parseArguments(json.RawMessage(`{"big":9007199254740993,"max":9223372036854775807,"min":-9223372036854775808,"neg":-5,"zero":0,"on":true,"off":false,"name":"a b","empty":""}`))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"big": int64(9007199254740993), "max": int64(9223372036854775807), "min": int64(-9223372036854775808),
		"neg": int64(-5), "zero": int64(0), "on": true, "off": false, "name": "a b", "empty": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	// Above 2^53 the value is exact: a float64 would have rounded 9007199254740993 to ...992.
	if got["big"] != int64(9007199254740993) {
		t.Fatalf("integer not exact: %v", got["big"])
	}
	for _, none := range []json.RawMessage{nil, {}, json.RawMessage(`{}`)} {
		if got, err := parseArguments(none); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("%q: %v %v", none, got, err)
		}
	}
	// 64 arguments are the most.
	var b strings.Builder
	b.WriteString("{")
	for i := range maxArguments {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"p` + itoa(i) + `":1`)
	}
	b.WriteString("}")
	if got, err := parseArguments(json.RawMessage(b.String())); err != nil || len(got) != maxArguments {
		t.Fatalf("64 arguments: %d %v", len(got), err)
	}
	if _, err := parseArguments(json.RawMessage(strings.Replace(b.String(), "}", `,"extra":1}`, 1))); err == nil {
		t.Fatal("65 arguments accepted")
	}
}

func TestParseArgumentsRefusals(t *testing.T) {
	long := strings.Repeat("a", 4097)
	for name, raw := range map[string]string{
		"null":               "null",
		"array":              `[1,2]`,
		"string":             `"x"`,
		"number":             `7`,
		"null value":         `{"a":null}`,
		"float":              `{"a":1.5}`,
		"exponent":           `{"a":1e3}`,
		"integer with a dot": `{"a":1.0}`,
		"above int64":        `{"a":9223372036854775808}`,
		"below int64":        `{"a":-9223372036854775809}`,
		"nested object":      `{"a":{"b":1}}`,
		"array value":        `{"a":[1]}`,
		"upper case name":    `{"A":1}`,
		"name with a dash":   `{"a-b":1}`,
		"name with a digit":  `{"1a":1}`,
		"empty name":         `{"":1}`,
		"name too long":      `{"` + strings.Repeat("a", 33) + `":1}`,
		"name with a space":  `{"a b":1}`,
		"NUL in a string":    `{"a":"x\u0000y"}`,
		"string too long":    `{"a":"` + long + `"}`,
		"trailing object":    `{"a":1}{"b":2}`,
		"trailing garbage":   `{"a":1} x`,
		"trailing value":     `{"a":1} 2`,
		"truncated":          `{"a":1`,
		"not JSON":           `a=1`,
	} {
		if got, err := parseArguments(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted as %v", name, got)
		}
	}
	if _, err := parseArguments(json.RawMessage(`{"a":"` + strings.Repeat("a", 4096) + `"}`)); err != nil {
		t.Fatalf("4096 bytes is the limit: %v", err)
	}
}

func TestCanonicalArgumentsMatchTheServer(t *testing.T) {
	for _, tc := range []struct {
		in   map[string]any
		want string
	}{
		{nil, `{}`},
		{map[string]any{}, `{}`},
		{map[string]any{"b": true, "a": "x", "n": int64(9007199254740993)}, `{"a":"x","b":true,"n":9007199254740993}`},
		{map[string]any{"z": int64(-1), "m": "", "a": false}, `{"a":false,"m":"","z":-1}`},
		// Go's encoding/json escapes HTML characters, and the server's canonical JSON does the same.
		{map[string]any{"a": "<b>&'\"x\u2028"}, `{"a":"\u003cb\u003e\u0026'\"x\u2028"}`},
		{map[string]any{"a": "é\n\t"}, `{"a":"é\n\t"}`},
	} {
		if got := canonicalArguments(tc.in); got != tc.want {
			t.Errorf("%v: got %s, want %s", tc.in, got, tc.want)
		}
		if tc.in != nil {
			want, _ := json.Marshal(tc.in)
			if got := canonicalArguments(tc.in); got != string(want) {
				t.Errorf("not the encoding/json bytes: %s vs %s", got, want)
			}
		}
	}
	// A decoded and re-encoded argument set is canonical whatever the order or spacing it arrived in.
	args, err := parseArguments(json.RawMessage("{ \"b\" : 2,\n \"a\" : \"x\" }"))
	if err != nil || canonicalArguments(args) != `{"a":"x","b":2}` {
		t.Fatalf("%v %s", err, canonicalArguments(args))
	}
}

func TestScriptEnvironmentIsExactAndNeverInherited(t *testing.T) {
	t.Setenv("RUNNER_SECRET", "leak")
	t.Setenv("PATH", "/home/evil/bin")
	t.Setenv("HOME", "/home/runner")
	ids := map[string]string{"CRONHUB_JOB_ID": "job", "CRONHUB_EXECUTION_ID": "exec", "CRONHUB_ATTEMPT_ID": "att", "CRONHUB_SCHEDULED_FOR": "2026-12-24T10:00:00Z", "OTHER": "x"}
	args := map[string]any{"zeta": "last", "count": int64(42), "dry_run": false, "name": "a b=c\nd", "flag": true, "neg": int64(-3), "weird": 1.5}
	got := scriptEnvironment("/var/lib/backup", ids, args)
	want := []string{
		"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "HOME=/var/lib/backup",
		"CRONHUB_JOB_ID=job", "CRONHUB_EXECUTION_ID=exec", "CRONHUB_ATTEMPT_ID=att", "CRONHUB_SCHEDULED_FOR=2026-12-24T10:00:00Z",
		"CRONHUB_PARAM_COUNT=42", "CRONHUB_PARAM_DRY_RUN=false", "CRONHUB_PARAM_FLAG=true", "CRONHUB_PARAM_NAME=a b=c\nd",
		"CRONHUB_PARAM_NEG=-3", "CRONHUB_PARAM_ZETA=last",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
	// Identifiers that are empty are left out, and no argument means no CRONHUB_PARAM variable.
	got = scriptEnvironment("/root", map[string]string{"CRONHUB_JOB_ID": "j", "CRONHUB_SCHEDULED_FOR": ""}, nil)
	if want := []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8", "HOME=/root", "CRONHUB_JOB_ID=j"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	for _, e := range scriptEnvironment("/h", ids, args) {
		if strings.HasPrefix(e, "RUNNER_SECRET") || strings.Contains(e, "/home/evil") || strings.Contains(e, "/home/runner") {
			t.Fatalf("inherited from the runner: %q", e)
		}
	}
}

func TestFormatTick(t *testing.T) {
	at := time.Date(2026, 12, 24, 17, 0, 0, 0, time.FixedZone("x", 7*3600))
	if got := formatTick(&at); got != "2026-12-24T10:00:00Z" {
		t.Fatalf("got %s", got)
	}
	var zero time.Time
	if formatTick(nil) != "" || formatTick(&zero) != "" {
		t.Fatal("no tick is the empty string")
	}
}

// --- local script digest -------------------------------------------------------------------------------------------

// The literals were computed from the format strings of backend TestLocalScriptDigestFormats (localScriptDigest):
//
//	"%s\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\nscript=%s@sha256:%s\ninterpreter=%s\nrun_as=%s\n" +
//	"arguments=%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\n%s"
func scriptGrant() localGrant {
	maxRun := 7200
	return localGrant{JobID: "11111111-1111-1111-1111-111111111111", RevisionID: "22222222-2222-2222-2222-222222222222", Dialect: cronDialect,
		RulesVersion: cronRulesVersion, Schedule: "* * * * *", Timezone: "UTC", PolicyID: "p", PolicyVersion: "1", OfflineTTL: 600,
		TaskKind: taskKindScript, RunAs: "backup", MaxRunSeconds: &maxRun, Arguments: json.RawMessage(`{}`),
		Script: &scriptRef{VersionID: "33333333-3333-3333-3333-333333333333", SHA256: "ab", Interpreter: "bash"}}
}

func TestLocalScriptDigestVectors(t *testing.T) {
	const format2 = "b9a28553575af15f6efea5dda9414bcaacc2a9f45d8fcd7a0655f8872f2b581a"
	const format4Parallel = "f7df5a282696d4722a2b0e91487813c733e95d50cde0940c57a3bd60df9524a6"
	const format4Queue = "3d8d0d9ad2f256792f23c79437f1455aeb7f6668b7ccaf63e6569f020601f6bf"
	const bigArguments = "8efd430f37ed32ab00507fda78abd3ed509be1e997e69963ebfcd609097c6cb6"

	g := scriptGrant()
	if got := localScriptDigestOf(g); got != format2 {
		t.Fatalf("format 2: %s", got)
	}
	if got := localDigestOf(g); got != format2 {
		t.Fatalf("localDigestOf must route a script grant to the script digest: %s", got)
	}
	g.Arguments = nil // absent arguments are the empty object
	if got := localScriptDigestOf(g); got != format2 {
		t.Fatalf("no arguments: %s", got)
	}
	g = scriptGrant()
	policy, parallel := policyParallel, 4
	g.ConcurrencyPolicy, g.MaxParallel = &policy, &parallel
	if got := localScriptDigestOf(g); got != format4Parallel {
		t.Fatalf("format 4 parallel: %s", got)
	}
	queue, one := policyQueue, 1
	g.ConcurrencyPolicy, g.MaxParallel = &queue, &one
	if got := localScriptDigestOf(g); got != format4Queue {
		t.Fatalf("format 4 queue: %s", got)
	}
	g = scriptGrant()
	g.Arguments = json.RawMessage(` {"on":true, "mode":"fast", "limit": 9007199254740993} `)
	if got := localScriptDigestOf(g); got != bigArguments {
		t.Fatalf("arguments are hashed in canonical form: %s", got)
	}
}

func TestLocalScriptDigestRefusals(t *testing.T) {
	skip, queue, one, four := policySkip, policyQueue, 1, 4
	for name, edit := range map[string]func(g *localGrant){
		"a policy pair with skip":       func(g *localGrant) { g.ConcurrencyPolicy, g.MaxParallel = &skip, &one },
		"a policy without max_parallel": func(g *localGrant) { g.ConcurrencyPolicy = &queue },
		"max_parallel without a policy": func(g *localGrant) { g.MaxParallel = &four },
		"no max_run":                    func(g *localGrant) { g.MaxRunSeconds = nil },
		"task_id present":               func(g *localGrant) { g.TaskID = "demo" },
		"task_version present":          func(g *localGrant) { g.TaskVersion = "1" },
		"no script":                     func(g *localGrant) { g.Script = nil },
		"invalid arguments":             func(g *localGrant) { g.Arguments = json.RawMessage(`{"a":1.5}`) },
		"arguments not an object":       func(g *localGrant) { g.Arguments = json.RawMessage(`[1]`) },
	} {
		g := scriptGrant()
		edit(&g)
		if got := localScriptDigestOf(g); got != "" {
			t.Errorf("%s: digest %s, want none", name, got)
		}
		if got := localDigestOf(g); got != "" {
			t.Errorf("%s: localDigestOf %s, want none", name, got)
		}
	}
	// A catalog grant that carries script members is refused as well (and keeps its own digest otherwise).
	cat := localGrant{JobID: "11111111-1111-1111-1111-111111111111", RevisionID: "22222222-2222-2222-2222-222222222222", Dialect: cronDialect, RulesVersion: cronRulesVersion,
		Schedule: "*/5 * * * *", Timezone: "Asia/Ho_Chi_Minh", TaskID: "demo", TaskVersion: "1", PolicyID: "policy", PolicyVersion: "2", OfflineTTL: 600}
	if got := localDigestOf(cat); got != "dd32cc1e3aa82bb1da28da646ff2ccde19c0252a35abb93eb5a0d0b6adc6d66d" {
		t.Fatalf("catalog digest changed: %s", got)
	}
	for name, edit := range map[string]func(g *localGrant){
		"run_as":    func(g *localGrant) { g.RunAs = "backup" },
		"script":    func(g *localGrant) { g.Script = &scriptRef{} },
		"arguments": func(g *localGrant) { g.Arguments = json.RawMessage(`{}`) },
		"kind":      func(g *localGrant) { g.TaskKind = "shell" },
	} {
		g := cat
		edit(&g)
		if got := localDigestOf(g); got != "" {
			t.Errorf("a catalog grant with %s: digest %s", name, got)
		}
	}
}
