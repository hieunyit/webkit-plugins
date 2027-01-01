package backend

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// floorBeat posts a heartbeat exactly as given (no lift to the floor) and returns the status and the problem body.
func floorBeat(r *longRunner, caps []string, profile *runnerProfile) (int, map[string]json.RawMessage) {
	m := r.base()
	m.Tasks, m.Capabilities, m.Profile = tasksOf(systemCheck), caps, profile
	return r.sendRaw("heartbeat", m)
}

func fullFloor(extra ...string) []string { return append(slices.Clone(baselineCapabilities), extra...) }

// A heartbeat below the protocol floor is refused with 422 runner_protocol_too_old, names what is missing, and
// records nothing: the stored catalog, capabilities, profile and last_seen_at stay as the last accepted one left them.
func TestHeartbeatBelowTheProtocolFloorIsRefusedAndRecordsNothing(t *testing.T) {
	h := newLongRunHarness(t)
	r := h.bind("floor-1")
	if code, body := floorBeat(r, fullFloor(), &runnerProfile{}); code != 204 {
		t.Fatalf("a heartbeat at the floor: %d %v", code, body)
	}
	state := func() string {
		var s string
		h.scalar(`SELECT b.catalog::text||b.capabilities::text||b.profile::text||ru.last_seen_at::text
 FROM cronhub.runner_bindings b JOIN cronhub.runners ru ON ru.id=b.runner_id WHERE b.runner_id=$1`, &s, r.id)
		return s
	}
	before := state()
	code := func(body map[string]json.RawMessage) string {
		var c string
		_ = json.Unmarshal(body["code"], &c)
		return c
	}
	for _, missing := range baselineCapabilities {
		caps := slices.DeleteFunc(fullFloor(), func(c string) bool { return c == missing })
		got, body := floorBeat(r, caps, &runnerProfile{})
		if got != 422 || code(body) != codeRunnerProtocolTooOld || !bytes.Contains(body["errors"], []byte("/capabilities")) || !bytes.Contains(body["detail"], []byte(missing)) {
			t.Fatalf("without %s: %d %s", missing, got, body)
		}
	}
	// The Local capabilities are baseline only next to local_schedule/1.
	for _, missing := range localBaselineCapabilities {
		caps := slices.DeleteFunc(fullFloor(localCapability, localOverlapCapability, localRunAsCapability), func(c string) bool { return c == missing })
		if got, body := floorBeat(r, caps, &runnerProfile{}); got != 422 || code(body) != codeRunnerProtocolTooOld || !bytes.Contains(body["detail"], []byte(missing)) {
			t.Fatalf("local_schedule/1 without %s: %d %s", missing, got, body)
		}
	}
	if got, body := floorBeat(r, fullFloor(), nil); got != 422 || code(body) != codeRunnerProtocolTooOld || !bytes.Contains(body["errors"], []byte("/profile")) {
		t.Fatalf("without a profile: %d %s", got, body)
	}
	if got, body := floorBeat(r, nil, nil); got != 422 || !bytes.Contains(body["errors"], []byte("/profile")) || !bytes.Contains(body["errors"], []byte("/capabilities")) {
		t.Fatalf("an empty heartbeat: %d %s", got, body)
	}
	if after := state(); after != before {
		t.Fatalf("a refused heartbeat changed the stored state:\n%s\n%s", before, after)
	}
	// Local capabilities are not demanded of a runner that is not local.
	if got, body := floorBeat(r, fullFloor(), &runnerProfile{}); got != 204 {
		t.Fatalf("a non-local runner at the floor: %d %s", got, body)
	}
	if got, body := floorBeat(r, fullFloor(localCapability, localOverlapCapability, localRunAsCapability), &runnerProfile{}); got != 204 {
		t.Fatalf("a local runner at the floor: %d %s", got, body)
	}
}

// The refusal is logged once a second with allowlisted keys and never names the runner, the scope or the path.
func TestProtocolFloorRefusalIsLoggedWithAllowlistedKeysAndRateLimited(t *testing.T) {
	var buf bytes.Buffer
	unavailableLog.Store(slog.New(slog.NewJSONHandler(&buf, nil)))
	floorLastLog.Store(0)
	floorSkipped.Store(0)
	t.Cleanup(func() { unavailableLog.Store(nil) })
	for range 3 {
		w := httptest.NewRecorder()
		controlError(w, httptest.NewRequest(http.MethodPost, "/api/v1/cronhub/runners/secret-id/heartbeat", nil), protocolFloor(nil, nil))
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("answer %d", w.Code)
		}
	}
	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 1 {
		t.Fatalf("a storm must log once a second, got %d records: %s", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal(lines[0], &rec); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"time": true, "level": true, "msg": true, "reason": true, "method": true, "err": true, "count": true}
	for k := range rec {
		if !allowed[k] {
			t.Fatalf("log key %q is not allowlisted: %v", k, rec)
		}
	}
	if bytes.Contains(buf.Bytes(), []byte("secret-id")) || rec["reason"] != codeRunnerProtocolTooOld {
		t.Fatalf("record %v", rec)
	}
}

// local_sync answers from the capabilities of the last accepted heartbeat. A binding below the floor (including one
// that never had a heartbeat, whose capabilities are '{}') is refused with the same 422 and records nothing, so an
// old Local runner cannot look online through the Local path; one at the floor keeps syncing and is seen.
func TestLocalSyncBelowTheProtocolFloorIsRefusedAndRecordsNothing(t *testing.T) {
	h := newLongRunHarness(t)
	lastSeen := func(id any) (s string) {
		h.scalar(`SELECT coalesce(last_seen_at::text,'never') FROM cronhub.runners WHERE id=$1`, &s, id)
		return
	}
	code := func(body map[string]json.RawMessage) (c string) {
		_ = json.Unmarshal(body["code"], &c)
		return
	}

	// Never sent an accepted heartbeat.
	res, _ := h.call("bind", uuid.Nil, uuid.Nil, "", changeRequest{Env: "test", Name: "floor-never", Reason: "bind"}, 200)
	never := &longRunner{h: h, id: res.ID}
	if got, body := never.sendRaw("local_sync", never.base()); got != 422 || code(body) != codeRunnerProtocolTooOld || !bytes.Contains(body["errors"], []byte("/capabilities")) {
		t.Fatalf("local_sync before any heartbeat: %d %s", got, body)
	}
	if s := lastSeen(never.id); s != "never" {
		t.Fatalf("a refused local_sync set last_seen_at: %s", s)
	}

	// Accepted at the floor, then stored below it (a runner of an older release whose capabilities were stored).
	r := h.bind("floor-local", localCapability, localOverlapCapability, localRunAsCapability)
	if got, body := r.sendRaw("local_sync", r.base()); got != 200 {
		t.Fatalf("local_sync at the floor: %d %s", got, body)
	}
	for _, missing := range []string{catalogRootCapability, localRunAsCapability} {
		h.exec(`UPDATE cronhub.runner_bindings SET capabilities=array_remove(capabilities,$2) WHERE runner_id=$1`, r.id, missing)
		h.exec(`UPDATE cronhub.runners SET last_seen_at=NULL WHERE id=$1`, r.id)
		if got, body := r.sendRaw("local_sync", r.base()); got != 422 || code(body) != codeRunnerProtocolTooOld || !bytes.Contains(body["detail"], []byte(missing)) {
			t.Fatalf("local_sync without %s: %d %s", missing, got, body)
		}
		if s := lastSeen(r.id); s != "never" {
			t.Fatalf("a refused local_sync without %s set last_seen_at: %s", missing, s)
		}
		h.exec(`UPDATE cronhub.runner_bindings SET capabilities=array_append(capabilities,$2) WHERE runner_id=$1`, r.id, missing)
	}
	if got, body := r.sendRaw("local_sync", r.base()); got != 200 || lastSeen(r.id) == "never" {
		t.Fatalf("local_sync back at the floor: %d %s seen=%s", got, body, lastSeen(r.id))
	}
}
