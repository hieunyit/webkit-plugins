package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/jackc/pgx/v5/pgxpool"
)

var calendarNow = time.Date(2027, 3, 12, 0, 0, 30, 0, time.UTC)

func TestCalendarQueryBounds(t *testing.T) {
	ok := func(from, until, limit, job string) {
		t.Helper()
		if _, _, _, _, err := parseCalendarQuery(from, until, limit, job, calendarNow); err != nil {
			t.Fatalf("(%q,%q,%q,%q): %v", from, until, limit, job, err)
		}
	}
	bad := func(param, from, until, limit, job string) {
		t.Helper()
		_, _, _, _, err := parseCalendarQuery(from, until, limit, job, calendarNow)
		if err == nil {
			t.Fatalf("(%q,%q,%q,%q) accepted, want 422 on %s", from, until, limit, job, param)
		}
		if got := toProblem(err); got == nil || !containsParam(got, param) {
			t.Fatalf("(%q,%q,%q,%q): error %v does not name %s", from, until, limit, job, err, param)
		}
	}
	ok("", "", "", "")
	from, until, limit, _, _ := parseCalendarQuery("", "", "", "", calendarNow)
	if !from.Equal(calendarNow.Truncate(time.Minute)) || until.Sub(from) != 7*24*time.Hour || limit != 200 {
		t.Fatalf("defaults %v %v %d", from, until, limit)
	}
	ok("2027-03-12T00:00:00Z", "2027-04-12T00:00:00Z", "500", uuid.NewString()) // exactly 31 days
	ok("2027-03-11T01:00:00Z", "", "100", "")                                   // a day back is allowed
	bad("from", "tomorrow", "", "", "")
	bad("until", "", "x", "", "")
	bad("from", "2027-03-10T00:00:00Z", "", "", "")                      // older than the one-day slack
	bad("from", "2028-04-01T00:00:00Z", "", "", "")                      // more than a year ahead
	bad("until", "2027-03-12T00:00:00Z", "2027-03-12T00:00:00Z", "", "") // empty window
	bad("until", "2027-03-12T00:00:00Z", "2027-04-12T00:01:00Z", "", "") // 31 days and a minute
	bad("limit", "", "", "99", "")
	bad("limit", "", "", "501", "")
	bad("limit", "", "", "ten", "")
	bad("job_id", "", "", "", "not-a-uuid")
	bad("job_id", "", "", "", uuid.Nil.String())
}

func TestCalendarWithPostgres(t *testing.T) {
	dsn := testdb.Reset(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	seedPages(t, pool, pageScopeA, 8)
	seedPages(t, pool, pageScopeB, 2)
	slugs := map[string]uuid.UUID{}
	rows, err := pool.Query(ctx, `SELECT slug,id FROM cronhub.jobs WHERE scope_id=$1`, pageScopeA)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var slug string
		var id uuid.UUID
		if err := rows.Scan(&slug, &id); err != nil {
			t.Fatal(err)
		}
		slugs[slug] = id
	}
	rows.Close()
	set := func(slug, mode, schedule, tz string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE cronhub.job_revisions SET mode=$2,schedule=nullif($3,''),timezone=nullif($4,'') WHERE job_id=$1`, slugs[slug], mode, schedule, tz); err != nil {
			t.Fatal(err)
		}
	}
	set("job-00", "central", "30 2 * * *", "America/New_York") // 02:30 does not exist on 2027-03-14
	set("job-01", "local", "0 9 * * *", "Asia/Ho_Chi_Minh")
	set("job-02", "central", "0 12 * * *", "UTC") // paused below
	set("job-03", "central", "not a schedule", "UTC")
	// job-04..07 stay manual: no schedule, never in the calendar.
	if _, err := pool.Exec(ctx, `UPDATE cronhub.jobs SET pause_requested_by=$2,pause_requested_at=now(),pause_reason='maintenance' WHERE id=$1`, slugs["job-02"], uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE cronhub.job_revisions SET schedule='bad schedule' WHERE job_id=$1`, slugs["job-03"]); err != nil {
		t.Fatal(err)
	}

	authz := &mockAuthz{}
	p := &Plugin{deps: module.Deps{DB: pool, Authz: authz, Clock: module.ClockFunc(func() time.Time { return calendarNow })}}
	get := func(scope uuid.UUID, kv ...string) (int, calendarResponse) {
		t.Helper()
		q := url.Values{"scope_id": {scope.String()}}
		for i := 0; i+1 < len(kv); i += 2 {
			q.Set(kv[i], kv[i+1])
		}
		w := httptest.NewRecorder()
		p.listCalendar(w, httptest.NewRequest(http.MethodGet, "/?"+q.Encode(), nil))
		var out calendarResponse
		if w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, out
	}
	locals := func(out calendarResponse, job uuid.UUID) []string {
		var got []string
		for _, it := range out.Items {
			if it.JobID == job {
				got = append(got, it.LocalTime)
			}
		}
		return got
	}

	code, out := get(pageScopeA, "from", "2027-03-12T00:00:00Z", "until", "2027-03-16T00:00:00Z")
	if code != 200 || authz.gotPerm != "cronhub:read" {
		t.Fatalf("%d perm %q", code, authz.gotPerm)
	}
	if len(out.Jobs) != 4 || out.JobsTruncated {
		t.Fatalf("jobs = %+v", out.Jobs)
	}
	byID := map[uuid.UUID]calendarJob{}
	for _, j := range out.Jobs {
		byID[j.ID] = j
	}
	if !byID[slugs["job-02"]].Paused || !byID[slugs["job-03"]].Invalid || byID[slugs["job-01"]].Mode != "local" || byID[slugs["job-01"]].Timezone != "Asia/Ho_Chi_Minh" {
		t.Fatalf("job summaries %+v", out.Jobs)
	}
	// DST: 02:30 New York is skipped on the spring-forward day and keeps its wall time (new offset) afterwards.
	wantNY := []string{"2027-03-12T02:30:00-05:00", "2027-03-13T02:30:00-05:00", "2027-03-15T02:30:00-04:00"}
	if got := locals(out, slugs["job-00"]); !slices.Equal(got, wantNY) {
		t.Fatalf("New York occurrences = %v, want %v", got, wantNY)
	}
	var utc []string
	for _, it := range out.Items {
		if it.JobID == slugs["job-00"] {
			utc = append(utc, it.ScheduledFor.Format(time.RFC3339))
		}
	}
	if want := []string{"2027-03-12T07:30:00Z", "2027-03-13T07:30:00Z", "2027-03-15T06:30:00Z"}; !slices.Equal(utc, want) {
		t.Fatalf("New York in UTC = %v, want %v", utc, want)
	}
	if got := locals(out, slugs["job-01"]); len(got) != 4 || got[0] != "2027-03-12T09:00:00+07:00" {
		t.Fatalf("Ho Chi Minh occurrences = %v", got)
	}
	if len(locals(out, slugs["job-02"]))+len(locals(out, slugs["job-03"])) != 0 {
		t.Fatal("a paused or unreadable schedule produced occurrences")
	}
	if !sortedBy(out.Items) || out.HasMore || out.NextFrom != nil {
		t.Fatalf("items not ordered or cut: more=%v", out.HasMore)
	}

	// Another workspace's job and a job filter.
	if code, other := get(pageScopeB); code != 200 || len(other.Jobs) != 0 || len(other.Items) != 0 {
		t.Fatalf("scope B = %d %+v", code, other)
	}
	if code, only := get(pageScopeA, "job_id", slugs["job-01"].String(), "from", "2027-03-12T00:00:00Z", "until", "2027-03-14T00:00:00Z"); code != 200 || len(only.Jobs) != 1 || len(only.Items) != 2 {
		t.Fatalf("job filter = %d %+v", code, only)
	}
	if code, _ := get(pageScopeA, "until", "2027-05-01T00:00:00Z"); code != http.StatusUnprocessableEntity {
		t.Fatalf("window beyond 31 days = %d, want 422", code)
	}
	authz.err = &module.PermissionError{Permission: "cronhub:read"}
	if code, _ := get(pageScopeA); code != http.StatusForbidden {
		t.Fatalf("without cronhub:read = %d", code)
	}
	authz.err = nil

	// Paging: three jobs due every minute give three items per instant; a page ends on an instant boundary and next_from
	// continues at the first instant that was not fully returned.
	for _, slug := range []string{"job-04", "job-05", "job-06"} {
		set(slug, "central", "* * * * *", "UTC")
	}
	set("job-00", "manual", "", "")
	set("job-01", "manual", "", "")
	code, first := get(pageScopeA, "from", "2027-03-12T01:00:00Z", "until", "2027-03-12T05:00:00Z", "limit", "100")
	if code != 200 || !first.HasMore || first.NextFrom == nil || len(first.Items) != 99 {
		t.Fatalf("first page: %d more=%v next=%v n=%d", code, first.HasMore, first.NextFrom, len(first.Items))
	}
	last := first.Items[len(first.Items)-1].ScheduledFor
	if want := last.Add(time.Minute); !first.NextFrom.Equal(want) {
		t.Fatalf("next_from = %v, want %v", first.NextFrom, want)
	}
	_, second := get(pageScopeA, "from", first.NextFrom.Format(time.RFC3339), "until", "2027-03-12T05:00:00Z", "limit", "100")
	if len(second.Items) == 0 || !second.Items[0].ScheduledFor.Equal(*first.NextFrom) {
		t.Fatalf("second page does not start at next_from: %+v", second.Items[:1])
	}
	// At the far edge of the horizon a cut page has no continuation: next_from would be refused as a `from`, so it
	// is omitted (has_more stays true) and the client stops paging with the same `until` in hand.
	edge := calendarNow.Add(calendarMaxAhead).Truncate(time.Minute)
	code, last2 := get(pageScopeA, "from", edge.Format(time.RFC3339), "until", edge.Add(4*time.Hour).Format(time.RFC3339), "limit", "100")
	if code != 200 || !last2.HasMore || last2.NextFrom != nil || len(last2.Items) != 99 {
		t.Fatalf("page at the horizon: %d more=%v next=%v n=%d", code, last2.HasMore, last2.NextFrom, len(last2.Items))
	}
	atFirst := 0
	for _, it := range second.Items {
		if it.ScheduledFor.Equal(*first.NextFrom) {
			atFirst++
		}
	}
	if atFirst != 3 {
		t.Fatalf("the instant at the page boundary has %d of 3 jobs on the next page", atFirst)
	}
}

func sortedBy(items []calendarItem) bool {
	return slices.IsSortedFunc(items, func(a, b calendarItem) int {
		if c := a.ScheduledFor.Compare(b.ScheduledFor); c != 0 {
			return c
		}
		if a.JobID.String() < b.JobID.String() {
			return -1
		}
		return 1
	})
}

// containsParam reports whether the 422 problem names the query parameter.
func containsParam(err error, param string) bool {
	e, ok := apierr.As(err)
	if !ok || e.Status != http.StatusUnprocessableEntity {
		return false
	}
	for _, f := range e.Fields {
		if f.Parameter == param {
			return true
		}
	}
	return false
}
