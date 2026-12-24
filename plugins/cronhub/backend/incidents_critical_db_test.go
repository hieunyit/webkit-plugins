package backend

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/hieunyit/webkit/go/module"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// An operator action must never suppress a critical notification. The fixture opens one root_new_digest incident (or an
// attempt_failed one), lets the test act on it before the announcement, and then announces.
type criticalFixture struct {
	*incidentFixture
	scope, user uuid.UUID
	r           fxRunner
	j           fxJob
}

func newCriticalFixture(t *testing.T) *criticalFixture {
	f := newIncidentFixture(t)
	c := &criticalFixture{incidentFixture: f, scope: uuid.New(), user: uuid.New()}
	f.members[c.scope] = []uuid.UUID{c.user}
	f.authz.allow(c.user, c.scope, true)
	c.r = f.runner(c.scope, "db-1", ptr(f.at(time.Hour)))
	c.j = f.job(c.scope, "fix", c.r)
	return c
}

// rootStart records the first root start of code with the given arguments and runs one derivation pass.
func (c *criticalFixture) rootStart(code string, args byte) {
	c.t.Helper()
	attempt := c.attempt(c.scope, c.j, c.r, "succeeded", c.at(-time.Second))
	c.exec(`INSERT INTO cronhub.root_first_starts(runner_id,code_ref,run_as,effective_args_digest,first_started_at,attempt_id) VALUES($1,$2,'root',$3,$4,$5) ON CONFLICT DO NOTHING`,
		c.r.id, rootCodeRefPrefix+code, bytes.Repeat([]byte{args}, 32), c.now, attempt)
	c.tick(0)
}

func (c *criticalFixture) announce() {
	c.t.Helper()
	if err := c.p.announceIncidents(c.t.Context(), c.now); err != nil {
		c.t.Fatal(err)
	}
}

func (c *criticalFixture) sentKind(kind string) int {
	n := 0
	for _, s := range c.notifier.sent {
		if s.n.Data["kind"] == kind {
			n++
		}
	}
	return n
}

func TestRootNewDigestAcknowledgedBeforeAnnounceIsStillNotified(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	in := c.only(c.scope, "root_new_digest", "open")
	c.exec(`UPDATE cronhub.incidents SET status='acknowledged',acknowledged_at=$2,acknowledged_by=$3,version=version+1 WHERE id=$1`, in.ID, c.now, uuid.New())
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("acknowledged root_new_digest sent %d notifications, want 1", got)
	}
	if got := c.only(c.scope, "root_new_digest", "acknowledged"); got.Notified == nil {
		t.Fatal("notified_at not stamped")
	}
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("announced twice: %d", got)
	}
}

func TestRootNewDigestResolvedBeforeAnnounceIsStillNotified(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	in := c.only(c.scope, "root_new_digest", "open")
	c.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, in.ID, c.now, uuid.New())
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("manually resolved root_new_digest sent %d notifications, want 1", got)
	}
	// The manual resolution is still a floor: the same start does not reopen it, and nothing more is announced.
	c.tick(time.Minute)
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 || len(c.incidents(c.scope, `AND status<>'resolved'`)) != 0 {
		t.Fatalf("after the floor: %d notifications", got)
	}
}

// Even a 24 h auto resolution that happened before the first announcement (notifications were unavailable) is announced.
func TestRootNewDigestAutoResolvedBeforeAnnounceIsStillNotified(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	c.tick(25 * time.Hour)
	if got := c.only(c.scope, "root_new_digest", "resolved"); got.Notified != nil {
		t.Fatal("test setup: announced already")
	}
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("auto resolved root_new_digest sent %d notifications, want 1", got)
	}
}

func TestRootNewDigestsInsideTheIntervalAreEachNotified(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	c.announce()
	c.now = c.now.Add(time.Minute) // well inside incidentNotifyInterval
	c.rootStart("aa", 2)
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 2 {
		t.Fatalf("two digests 1 minute apart sent %d notifications, want 2", got)
	}
	// Digests opened in the same pass are one message; a warning kind stays coalesced.
	c.now = c.now.Add(time.Minute)
	c.rootStart("bb", 1)
	c.rootStart("bb", 2)
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 3 {
		t.Fatalf("digests of one pass sent %d notifications in total, want 3", got)
	}
	if n := c.notifier.sent[2].n.Data["count"]; n != 2 {
		t.Fatalf("grouped digests count = %v, want 2", n)
	}
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 3 {
		t.Fatalf("repeat pass announced again: %d", got)
	}
}

// The same rule for the other critical kinds: a user action does not suppress, an automatic resolution still does, and
// a warning acknowledged before its turn stays silent (TestIncidentNotificationSkipsClosedIncidentsAndFailureRollsBack).
func TestCriticalFailureAcknowledgedOrManuallyResolvedBeforeAnnounceIsNotified(t *testing.T) {
	for _, tc := range []struct {
		name, set string
		want      int
	}{
		{"acknowledged", `status='acknowledged',acknowledged_at=$2,acknowledged_by=$3,version=version+1`, 1},
		{"manual", `status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1`, 1},
		{"auto", `status='resolved',resolved_at=$2,resolution='auto',version=version+1`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCriticalFixture(t)
			c.attempt(c.scope, c.j, c.r, "failed", c.at(-10*time.Minute))
			c.tick(time.Minute)
			in := c.only(c.scope, "attempt_failed", "open")
			c.exec(`UPDATE cronhub.incidents SET `+tc.set+` WHERE id=$1 AND $3::uuid IS NOT NULL`, in.ID, c.now, uuid.New())
			c.announce()
			if got := c.sentKind("attempt_failed"); got != tc.want {
				t.Fatalf("%s: %d notifications, want %d", tc.name, got, tc.want)
			}
		})
	}
}

// A failing delivery is retried: the round stays pending and the next pass sends it once.
func TestRootNewDigestDeliveryFailureRetries(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	in := c.only(c.scope, "root_new_digest", "open")
	c.exec(`UPDATE cronhub.incidents SET status='resolved',resolved_at=$2,resolution='manual',resolved_by=$3,version=version+1 WHERE id=$1`, in.ID, c.now, uuid.New())
	c.notifier.fail = errors.New("outbox down")
	if err := c.p.announceIncidents(t.Context(), c.now); err == nil {
		t.Fatal("a failed send was reported as success")
	}
	if c.pendingRound(c.scope, "root_new_digest") != 1 || len(c.notifier.sent) != 0 {
		t.Fatalf("failed send: pending=%d sent=%d", c.pendingRound(c.scope, "root_new_digest"), len(c.notifier.sent))
	}
	c.notifier.fail = nil
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("retry sent %d, want 1", got)
	}
}

// The same through the real HTTP route (transitionIncident, audit, idempotency): acknowledge before the announcement.
func TestRootNewDigestAcknowledgedOverHTTPBeforeAnnounceIsStillNotified(t *testing.T) {
	c := newCriticalFixture(t)
	c.rootStart("aa", 1)
	in := c.only(c.scope, "root_new_digest", "open")
	var op operation
	for _, o := range operations {
		if o.op == "acknowledge_incident" {
			op = o
		}
	}
	actor := module.Actor{SubjectType: "user", ID: uuid.New(), SessionID: uuid.New()}
	body, _ := json.Marshal(map[string]string{"reason": "seen"})
	r := httptest.NewRequest(http.MethodPost, "/?scope_id="+c.scope.String(), bytes.NewReader(body)).WithContext(module.WithActor(t.Context(), actor))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", uuid.NewString())
	r.Header.Set("If-Match", `"v1"`)
	r.SetPathValue("id", in.ID.String())
	w := httptest.NewRecorder()
	c.p.humanChange(op)(w, r)
	if w.Code != 200 {
		t.Fatalf("acknowledge = %d %s", w.Code, w.Body.String())
	}
	c.only(c.scope, "root_new_digest", "acknowledged")
	c.announce()
	if got := c.sentKind("root_new_digest"); got != 1 {
		t.Fatalf("root_new_digest acknowledged over HTTP sent %d, want 1", got)
	}
	if link := c.notifier.sent[0].n.Link; strings.Contains(link, "status=open") || !strings.Contains(link, "kind=root_new_digest") {
		t.Fatalf("link %q must not narrow a root_new_digest list to open incidents", link)
	}
}

// A new digest arriving while a round is split over several passes (more recipients than one pass may send) is
// announced after that round, each reader gets each message exactly once, and the first round is not disturbed.
func TestRootNewDigestArrivingDuringAMultiPassRoundIsNotified(t *testing.T) {
	c := newCriticalFixture(t)
	users := c.readers(c.scope, 130)
	c.notifier.limit = 120
	c.rootStart("aa", 1)
	c.notifier.newMinute()
	c.announce()
	if c.pendingRound(c.scope, "root_new_digest") != 1 {
		t.Fatal("test setup: the first round should still be pending after one pass")
	}
	c.now = c.now.Add(time.Minute)
	c.rootStart("aa", 2)
	for pass := 0; pass < 12; pass++ {
		c.notifier.newMinute()
		c.announce()
	}
	all := append([]uuid.UUID{c.user}, users...)
	for _, u := range all {
		if got := len(c.notifier.to(u)); got != 2 {
			t.Fatalf("user %s got %d notifications, want 2 (one per digest)", u, got)
		}
	}
	if c.pendingRound(c.scope, "root_new_digest") != 0 || len(c.incidents(c.scope, `AND notified_at IS NULL`)) != 0 {
		t.Fatal("something is left unannounced")
	}
}

// Migration 00028 marks the historical rows that match the new announce rule and are not open as announced, so the
// upgrade does not announce the past; open rows and rows outside the rule are left alone.
func TestMigration00028BackfillsOnlyClosedAnnounceableRows(t *testing.T) {
	f := newIncidentFixture(t)
	scope := uuid.New()
	add := func(kind, severity, status, resolution string) uuid.UUID {
		id := uuid.New()
		var ack, res *time.Time
		var by *uuid.UUID
		switch status {
		case "acknowledged":
			ack = ptr(f.now)
		case "resolved":
			res = ptr(f.now)
		}
		if resolution == "manual" {
			u := uuid.New()
			by = &u
		}
		var resolution2 *string
		if resolution != "" {
			resolution2 = &resolution
		}
		f.exec(`INSERT INTO cronhub.incidents(id,scope_id,env,kind,severity,subject_type,subject_key,subject_label,status,first_seen_at,last_seen_at,acknowledged_at,resolved_at,resolved_by,resolution)
 VALUES($1,$2,'test',$3,$4,'job',$11,'x',$5,$6,$6,$7,$8,$9,$10)`, id, scope, kind, severity, status, f.now, ack, res, by, resolution2, id.String())
		return id
	}
	stamped := func(id uuid.UUID) bool {
		var n *time.Time
		if err := f.pool.QueryRow(t.Context(), `SELECT notified_at FROM cronhub.incidents WHERE id=$1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n != nil
	}
	want := map[string]struct {
		id    uuid.UUID
		stamp bool
	}{
		"ack critical":        {add("attempt_failed", "critical", "acknowledged", ""), true},
		"manual critical":     {add("attempt_failed", "critical", "resolved", "manual"), true},
		"root auto resolved":  {add("root_new_digest", "critical", "resolved", "auto"), true},
		"root acknowledged":   {add("root_new_digest", "critical", "acknowledged", ""), true},
		"open critical":       {add("attempt_failed", "critical", "open", ""), false},
		"open root":           {add("root_new_digest", "critical", "open", ""), false},
		"auto critical":       {add("attempt_failed", "critical", "resolved", "auto"), false},
		"warning acknowledge": {add("runner_offline", "warning", "acknowledged", ""), false},
	}
	raw, err := os.ReadFile("migrations/00028_incidents_announce_backfill.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	f.exec(strings.ReplaceAll(up, "-- +goose Up", ""))
	for name, w := range want {
		if stamped(w.id) != w.stamp {
			t.Errorf("%s: notified = %v, want %v", name, stamped(w.id), w.stamp)
		}
	}
	// Nothing historical is announced afterwards; the open ones still are.
	f.members[scope] = []uuid.UUID{uuid.New()}
	f.authz.allow(f.members[scope][0], scope, true)
	if err := f.p.announceIncidents(t.Context(), f.now); err != nil {
		t.Fatal(err)
	}
	for _, n := range f.notifier.sent {
		if n.n.Data["kind"] == "root_new_digest" && n.n.Data["count"] != 1 {
			t.Fatalf("root_new_digest count %v, want only the open one", n.n.Data["count"])
		}
	}
}
