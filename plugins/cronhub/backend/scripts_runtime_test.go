package backend

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/governance"
	"github.com/hieunyit/plugins/cronhub/backend/internal/scripts"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

func int64p(v int64) *int64 { return &v }

func testPin() scriptPin {
	return scriptPin{contract: []scripts.Param{
		{Name: "path", Type: scripts.TypeString, Required: true, Manual: true, Pattern: "[a-z/._-]+"},
		{Name: "count", Type: scripts.TypeInteger, Min: int64p(-1 << 62), Max: int64p(1 << 62), Default: float64(5)},
		{Name: "mode", Type: scripts.TypeEnum, Values: []string{"a", "b"}, Manual: true},
		{Name: "dry", Type: scripts.TypeBoolean, Manual: true},
		{Name: "note", Type: scripts.TypeString, Default: "two words"},
	}}
}

func TestArgumentValidationAndCanonicalForm(t *testing.T) {
	pin := testPin()
	raw := map[string]json.RawMessage{"path": json.RawMessage(`"/var/db"`), "count": json.RawMessage(`4611686018427387903`)}
	values, errs := revisionArgumentErrors(pin, raw, "backup", governance.Central)
	if len(errs) != 0 {
		t.Fatalf("errors %v", errs)
	}
	// An integer keeps all 64 bits (no float rounding) and the stored form is canonical.
	if canonicalJSON(values) != `{"count":4611686018427387903,"path":"/var/db"}` {
		t.Fatalf("canonical %s", canonicalJSON(values))
	}
	// Integer forms that are not whole are refused; null is refused; unknown names are refused.
	for name, v := range map[string]string{"count": `1.5`, "path": `null`, "zzz": `1`} {
		_, errs := revisionArgumentErrors(pin, map[string]json.RawMessage{"path": json.RawMessage(`"/x"`), name: json.RawMessage(v)}, "backup", governance.Manual)
		if len(errs) == 0 {
			t.Fatalf("%s=%s accepted", name, v)
		}
	}
	// Root: the non-manual string default "two words" leaves the safe set, so the revision is refused at /parameters/4.
	_, errs = revisionArgumentErrors(pin, map[string]json.RawMessage{"path": json.RawMessage(`"/x"`)}, "root", governance.Manual)
	if len(errs) != 1 || errs[0].Pointer != "/parameters/4" {
		t.Fatalf("root default: %v", errs)
	}
	// Given a safe value it passes.
	_, errs = revisionArgumentErrors(pin, map[string]json.RawMessage{"path": json.RawMessage(`"/x"`), "note": json.RawMessage(`"ok"`)}, "root", governance.Manual)
	if len(errs) != 0 {
		t.Fatalf("root safe: %v", errs)
	}
}

func TestManualArgumentsAndEffectiveDigest(t *testing.T) {
	pin := testPin()
	revision := map[string]any{"count": int64(9)}
	manual, effective, errs := manualArgumentErrors(pin, revision, map[string]json.RawMessage{"path": json.RawMessage(`"/data"`), "dry": json.RawMessage(`true`)}, "backup")
	if len(errs) != 0 {
		t.Fatalf("errors %v", errs)
	}
	if canonicalJSON(manual) != `{"dry":true,"path":"/data"}` {
		t.Fatalf("manual %s", canonicalJSON(manual))
	}
	if canonicalJSON(effective) != `{"count":9,"dry":true,"note":"two words","path":"/data"}` {
		t.Fatalf("effective %s", canonicalJSON(effective))
	}
	// The digest is the SHA-256 of exactly that canonical JSON, whatever order the values came in.
	d1, _ := argumentsDigest(effective)
	d2, _ := argumentsDigest(map[string]any{"path": "/data", "note": "two words", "dry": true, "count": int64(9)})
	if hex.EncodeToString(d1) != hex.EncodeToString(d2) {
		t.Fatal("digest depends on order")
	}
	empty, _ := argumentsDigest(nil)
	if hex.EncodeToString(empty) != "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a" { // sha256("{}")
		t.Fatalf("digest of no values %x", empty)
	}
	// A fixed (non-manual) parameter cannot be set for a run; a required one must end up with a value.
	if _, _, errs := manualArgumentErrors(pin, revision, map[string]json.RawMessage{"path": json.RawMessage(`"/d"`), "count": json.RawMessage(`1`)}, "backup"); len(errs) != 1 || errs[0].Pointer != "/arguments/count" {
		t.Fatalf("fixed parameter: %v", errs)
	}
	if _, _, errs := manualArgumentErrors(pin, revision, nil, "backup"); len(errs) != 1 || errs[0].Pointer != "/arguments/path" {
		t.Fatalf("required: %v", errs)
	}
	// Root: a Manual string must match the safe set too.
	if _, _, errs := manualArgumentErrors(pin, revision, map[string]json.RawMessage{"path": json.RawMessage(`"/a b"`)}, "root"); len(errs) != 1 {
		t.Fatalf("root manual string: %v", errs)
	}
}

func TestHeartbeatProfileScriptFields(t *testing.T) {
	yes := true
	ok, err := heartbeatProfile(&runnerProfile{Accounts: []string{"backup", "_svc"}, Root: &yes, Interpreters: []string{"bash"}, ManagedScripts: &yes}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	_ = json.Unmarshal(ok, &stored)
	if stored["root"] != true || len(stored["accounts"].([]any)) != 2 || stored["managed_scripts"] != true {
		t.Fatalf("stored %s", ok)
	}
	for name, p := range map[string]*runnerProfile{
		"root in accounts":    {Accounts: []string{"root"}},
		"catalog in accounts": {Accounts: []string{"catalog"}},
		"duplicate account":   {Accounts: []string{"a", "a"}},
		"bad account":         {Accounts: []string{"Bad"}},
		"unknown interpreter": {Interpreters: []string{"perl"}},
		"duplicate interp":    {Interpreters: []string{"sh", "sh"}},
	} {
		if _, err := heartbeatProfile(p, nil); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

// manyRefs are n distinct, valid task references, so a bound test fails on the bound and not on the format.
func manyRefs(n int) []taskRef {
	out := make([]taskRef, n)
	for i := range out {
		out[i] = taskRef{TaskID: fmt.Sprintf("task-%03d", i), TaskVersion: "1", PolicyID: "p", PolicyVersion: "1"}
	}
	return out
}

// profile.root_withheld is validated and stored as sent (the protocol floor guarantees root_withheld/1).
func TestHeartbeatProfileRootWithheld(t *testing.T) {
	no := false
	for _, reason := range rootWithheldReasons {
		kept, err := heartbeatProfile(&runnerProfile{Root: &no, RootWithheld: reason}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var stored map[string]any
		_ = json.Unmarshal(kept, &stored)
		if stored["root_withheld"] != reason || stored["root"] != false {
			t.Fatalf("%s: stored %s", reason, kept)
		}
	}
	// The withheld root entries are stored with the reason and validated like tasks.
	ref := taskRef{TaskID: "rooted", TaskVersion: "2", PolicyID: "p", PolicyVersion: "1"}
	kept, err := heartbeatProfile(&runnerProfile{Root: &no, RootWithheld: "deny_root", RootWithheldTasks: []taskRef{ref}}, nil)
	if err != nil || string(kept) != `{"root":false,"root_withheld":"deny_root","root_withheld_tasks":[{"task_id":"rooted","task_version":"2","policy_id":"p","policy_version":"1"}]}` {
		t.Fatalf("stored %s %v", kept, err)
	}
	if _, err := heartbeatProfile(&runnerProfile{RootWithheld: "deny_root", RootWithheldTasks: manyRefs(128)}, nil); err != nil {
		t.Fatalf("128 valid references refused: %v", err)
	}
	for name, p := range map[string]*runnerProfile{
		"entries without a reason": {RootWithheldTasks: []taskRef{ref}},
		"bad reference":            {RootWithheld: "deny_root", RootWithheldTasks: []taskRef{{TaskID: "bad id"}}},
		"duplicate":                {RootWithheld: "deny_root", RootWithheldTasks: []taskRef{ref, ref}},
		"too many":                 {RootWithheld: "deny_root", RootWithheldTasks: manyRefs(129)},
	} {
		if _, err := heartbeatProfile(p, nil); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if _, err := heartbeatProfile(&runnerProfile{RootWithheld: "because"}, nil); err == nil {
		t.Fatal("an unknown reason was accepted")
	}
	// A withheld entry that is also advertised in tasks is refused: the lists must be disjoint.
	overlap := []heartbeatTask{{taskRef: ref, Root: true}}
	_, err = heartbeatProfile(&runnerProfile{RootWithheld: "deny_root", RootWithheldTasks: []taskRef{ref}}, overlap)
	var verr *apierr.Error
	if !errors.As(err, &verr) || len(verr.Fields) != 1 || verr.Fields[0].Pointer != "/profile/root_withheld_tasks/0" || verr.Fields[0].Code != apierr.FieldDuplicate {
		t.Fatalf("overlap not refused as duplicate: %v", err)
	}
	// Disjoint lists are accepted.
	other := taskRef{TaskID: "plain", TaskVersion: "1", PolicyID: "p", PolicyVersion: "1"}
	if _, err := heartbeatProfile(&runnerProfile{RootWithheld: "deny_root", RootWithheldTasks: []taskRef{ref}}, []heartbeatTask{{taskRef: other}}); err != nil {
		t.Fatalf("disjoint lists refused: %v", err)
	}
}

func TestLocalScriptDigestCoversEverySnapshotField(t *testing.T) {
	job, rev, ver := uuid.New(), uuid.New(), uuid.New()
	base := scriptDelivery{VersionID: ver, SHA256: "aa", Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{"x": int64(1)}}
	d0 := localScriptDigest(job, rev, "* * * * *", "UTC", base, "p", "1", 3600, 3600, policySkip, 1)
	variants := []string{
		localScriptDigest(job, rev, "* * * * *", "UTC", scriptDelivery{VersionID: ver, SHA256: "ab", Interpreter: "bash", RunAs: "backup", Arguments: base.Arguments}, "p", "1", 3600, 3600, policySkip, 1),
		localScriptDigest(job, rev, "* * * * *", "UTC", scriptDelivery{VersionID: ver, SHA256: "aa", Interpreter: "sh", RunAs: "backup", Arguments: base.Arguments}, "p", "1", 3600, 3600, policySkip, 1),
		localScriptDigest(job, rev, "* * * * *", "UTC", scriptDelivery{VersionID: ver, SHA256: "aa", Interpreter: "bash", RunAs: "root", Arguments: base.Arguments}, "p", "1", 3600, 3600, policySkip, 1),
		localScriptDigest(job, rev, "* * * * *", "UTC", scriptDelivery{VersionID: ver, SHA256: "aa", Interpreter: "bash", RunAs: "backup", Arguments: map[string]any{"x": int64(2)}}, "p", "1", 3600, 3600, policySkip, 1),
		localScriptDigest(job, rev, "* * * * *", "UTC", base, "p", "1", 3600, 7200, policySkip, 1),
	}
	if slices.Contains(variants, d0) {
		t.Fatal("a snapshot field is not covered by the digest")
	}
	// The catalog digest keeps its 0.4 format (snapshot version 1).
	if localDigest(job, rev, "* * * * *", "UTC", taskRef{"t", "1", "p", "1"}, 3600) == d0 {
		t.Fatal("catalog and script digests collide")
	}
}

func TestRootEnumValueSafeSet(t *testing.T) {
	p := scripts.Param{Name: "m", Type: scripts.TypeEnum, Values: []string{"ok", "a b"}}
	if scripts.ValidateValue(p, "a b", false) != nil || scripts.ValidateValue(p, "a b", true) == nil || scripts.ValidateValue(p, "ok", true) != nil {
		t.Fatal("enum root safe set")
	}
}
