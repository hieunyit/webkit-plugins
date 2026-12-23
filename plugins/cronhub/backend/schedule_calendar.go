package backend

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/plugins/cronhub/backend/calendar"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// Calendar bounds (plugin-cronhub.md line 92: calendar is a read with a timezone-aware preview; every read is
// bounded). The window, the occurrences and the jobs considered are all capped so one request has a fixed cost.
const (
	calendarMaxWindow   = 31 * 24 * time.Hour
	calendarDefaultSpan = 7 * 24 * time.Hour
	calendarPastSlack   = 24 * time.Hour
	calendarMaxAhead    = 366 * 24 * time.Hour
	calendarMinLimit    = 100 // >= calendarMaxJobs so a page can always end on an instant boundary
	calendarMaxLimit    = 500
	calendarDefaultItem = 200
	calendarMaxJobs     = 100
)

type calendarJob struct {
	ID       uuid.UUID `json:"id"`
	Slug     string    `json:"slug"`
	Mode     string    `json:"mode"`
	Schedule string    `json:"schedule"`
	Timezone string    `json:"timezone"`
	// Paused jobs produce no occurrences: the schedule is not running.
	Paused bool `json:"paused"`
	// Invalid marks a stored schedule this plugin's calendar cannot read; it produces no occurrences.
	Invalid bool `json:"invalid"`
}

type calendarItem struct {
	JobID uuid.UUID `json:"job_id"`
	// ScheduledFor is the planned instant in UTC; LocalTime is the same instant in the job's time zone (RFC 3339 with
	// its offset), so a DST change is visible without the client carrying a time zone database.
	ScheduledFor time.Time `json:"scheduled_for"`
	LocalTime    string    `json:"local_time"`
}

type calendarResponse struct {
	From          time.Time      `json:"from"`
	Until         time.Time      `json:"until"`
	Jobs          []calendarJob  `json:"jobs"`
	JobsTruncated bool           `json:"jobs_truncated"`
	Items         []calendarItem `json:"items"`
	HasMore       bool           `json:"has_more"`
	// NextFrom is the `from` that continues after this page: the first instant not (fully) returned. It is omitted
	// when HasMore is true but that instant lies beyond the 366-day limit on `from`.
	NextFrom *time.Time `json:"next_from,omitempty"`
}

// listCalendar answers GET /cronhub/calendar: the upcoming occurrences of the scope's published scheduled jobs
// (central and local; manual jobs have no schedule) inside a bounded window, computed in each job's own time zone by
// backend/calendar (nonexistent local times skipped, repeated ones taken once). The planned occurrences are a preview
// of what the schedule means, not a record of what ran: executions are served by /cronhub/runs.
func (p *Plugin) listCalendar(w http.ResponseWriter, r *http.Request) {
	scope, err := exactScope(r)
	if err != nil {
		controlError(w, r, err)
		return
	}
	if err := p.authorize(r.Context(), cronhubReadPermission, scope); err != nil {
		controlError(w, r, err)
		return
	}
	now := time.Now().UTC()
	if p.deps.Clock != nil {
		now = p.deps.Clock.Now().UTC()
	}
	q := r.URL.Query()
	from, until, limit, jobID, err := parseCalendarQuery(q.Get("from"), q.Get("until"), q.Get("limit"), q.Get("job_id"), now)
	if err != nil {
		controlError(w, r, err)
		return
	}
	if p.deps.DB == nil {
		controlError(w, r, errUnavailable)
		return
	}
	rows, err := p.deps.DB.Query(r.Context(), `SELECT j.id,j.slug,rev.mode,rev.schedule,rev.timezone,j.pause_requested_at IS NOT NULL
 FROM cronhub.jobs j JOIN cronhub.job_revisions rev ON rev.id=j.active_revision_id
 WHERE j.scope_id=$1 AND j.archived_at IS NULL AND rev.schedule IS NOT NULL AND rev.mode IN ('central','local')
 AND ($2::uuid IS NULL OR j.id=$2) ORDER BY j.slug,j.id LIMIT $3`, scope.ID, nullableUUID(jobID), calendarMaxJobs+1)
	if err != nil {
		controlError(w, r, err)
		return
	}
	defer rows.Close()
	out := calendarResponse{From: from, Until: until, Jobs: []calendarJob{}, Items: []calendarItem{}}
	var items []calendarItem
	for rows.Next() {
		var job calendarJob
		var tz *string
		if err := rows.Scan(&job.ID, &job.Slug, &job.Mode, &job.Schedule, &tz, &job.Paused); err != nil {
			controlError(w, r, err)
			return
		}
		if len(out.Jobs) == calendarMaxJobs {
			out.JobsTruncated = true
			break
		}
		job.Timezone = "UTC"
		if tz != nil && *tz != "" {
			job.Timezone = *tz
		}
		schedule, err := calendar.Parse(job.Schedule, job.Timezone)
		if err != nil {
			job.Invalid = true
		}
		out.Jobs = append(out.Jobs, job)
		if job.Invalid || job.Paused {
			continue
		}
		// One more than the page is enough from each job: the merged page never needs deeper than `limit+1` of one job.
		times, err := schedule.Preview(from, until, limit+1)
		if err != nil {
			controlError(w, r, err)
			return
		}
		for _, at := range times {
			items = append(items, calendarItem{JobID: job.ID, ScheduledFor: at, LocalTime: at.In(schedule.Location()).Format(time.RFC3339)})
		}
	}
	if err := rows.Err(); err != nil {
		controlError(w, r, err)
		return
	}
	slices.SortFunc(items, func(a, b calendarItem) int {
		if c := a.ScheduledFor.Compare(b.ScheduledFor); c != 0 {
			return c
		}
		return strings.Compare(a.JobID.String(), b.JobID.String())
	})
	if len(items) > limit {
		// End the page on an instant boundary so the next page starts at an instant no job has been cut out of.
		cut := items[limit].ScheduledFor
		keep := limit
		for keep > 0 && items[keep-1].ScheduledFor.Equal(cut) {
			keep--
		}
		items, out.HasMore, out.NextFrom = items[:keep], true, &cut
		// A continuation beyond the 366-day horizon of `from` would be refused (422), so none is offered: the
		// client stops paging and narrows the window or the job filter instead.
		if cut.After(now.Add(calendarMaxAhead)) {
			out.NextFrom = nil
		}
	}
	if items != nil {
		out.Items = items
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// parseCalendarQuery validates the window and limits; every violation is a 422 naming its parameter.
func parseCalendarQuery(rawFrom, rawUntil, rawLimit, rawJob string, now time.Time) (from, until time.Time, limit int, jobID uuid.UUID, err error) {
	parse := func(name, raw string) (time.Time, error) {
		t, e := time.Parse(time.RFC3339, raw)
		if e != nil {
			return time.Time{}, invalidParam(name, apierr.FieldInvalidFormat, name+" must be an RFC 3339 timestamp")
		}
		return t.UTC().Truncate(time.Minute), nil
	}
	from = now.Truncate(time.Minute)
	if rawFrom != "" {
		if from, err = parse("from", rawFrom); err != nil {
			return
		}
	}
	until = from.Add(calendarDefaultSpan)
	if rawUntil != "" {
		if until, err = parse("until", rawUntil); err != nil {
			return
		}
	}
	switch {
	case from.Before(now.Add(-calendarPastSlack)) || from.After(now.Add(calendarMaxAhead)):
		err = invalidParam("from", apierr.FieldOutOfRange, "from must be within the last day and the next 366 days")
	case !until.After(from):
		err = invalidParam("until", apierr.FieldOutOfRange, "until must be after from")
	case until.Sub(from) > calendarMaxWindow:
		err = invalidParam("until", apierr.FieldOutOfRange, "the window must not exceed 31 days")
	}
	if err != nil {
		return
	}
	limit = calendarDefaultItem
	if rawLimit != "" {
		n, e := strconv.Atoi(rawLimit)
		if e != nil || n < calendarMinLimit || n > calendarMaxLimit {
			err = invalidParam("limit", apierr.FieldOutOfRange, "limit must be between 100 and 500")
			return
		}
		limit = n
	}
	if rawJob != "" {
		id, e := uuid.Parse(rawJob)
		if e != nil || id == uuid.Nil || id.String() != rawJob {
			err = invalidParam("job_id", apierr.FieldInvalidFormat, "job_id must be a canonical lowercase UUID")
			return
		}
		jobID = id
	}
	return
}
