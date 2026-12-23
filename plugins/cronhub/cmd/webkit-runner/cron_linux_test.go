package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/hieunyit/plugins/cronhub/backend/calendar"
)

// The runner's evaluator is a port of backend/calendar (the runner image cannot import it). This keeps the two
// identical over expressions that hit the rules that differ most: day-of-month OR day-of-week, month names, steps,
// leap days and the DST gaps and repeats of several zones.
func TestCronMatchesBackendCalendar(t *testing.T) {
	expressions := []string{
		"* * * * *", "*/7 * * * *", "30 1 * * *", "30 2 * * *", "0 0 1 * 1", "15 3 29 2 *", "0 9 * * MON-FRI",
		"5 4 * jan,jul sun", "0 */3 * * *", "59 23 31 * *", "0,30 * * * 0", "10 2 * * 7", "45 1 1-7 * 6", "0 1-4 * * *",
	}
	ranges := []struct {
		zone       string
		start, end string
	}{
		{"UTC", "2026-02-27", "2026-03-02"},
		{"UTC", "2028-02-28", "2028-03-02"},
		{"Asia/Ho_Chi_Minh", "2026-12-30", "2027-01-02"},
		{"America/New_York", "2026-03-07", "2026-03-10"},
		{"America/New_York", "2026-10-31", "2026-11-03"},
		{"Europe/London", "2026-03-28", "2026-03-31"},
		{"Europe/London", "2026-10-24", "2026-10-27"},
		{"Australia/Lord_Howe", "2026-04-04", "2026-04-06"},
		{"Australia/Lord_Howe", "2026-10-03", "2026-10-05"},
		{"Pacific/Chatham", "2026-04-04", "2026-04-06"},
		{"America/Sao_Paulo", "2026-06-01", "2026-06-03"},
	}
	for _, rg := range ranges {
		start, _ := time.Parse("2006-01-02", rg.start)
		end, _ := time.Parse("2006-01-02", rg.end)
		for _, expression := range expressions {
			theirs, err := calendar.Parse(expression, rg.zone)
			if err != nil {
				t.Fatalf("%s %q: %v", rg.zone, expression, err)
			}
			ours, err := parseCron(expression, rg.zone)
			if err != nil {
				t.Fatalf("%s %q: %v", rg.zone, expression, err)
			}
			for from := start; from.Before(end); from = from.Add(12 * time.Hour) {
				until := from.Add(12 * time.Hour)
				want, err := theirs.Preview(from, until, 1000)
				if err != nil {
					t.Fatal(err)
				}
				got := ours.between(from, until.Add(-time.Minute))
				if fmt.Sprint(got) != fmt.Sprint(want) {
					t.Fatalf("%s %q from %s:\n got %v\nwant %v", rg.zone, expression, from.Format(time.RFC3339), got, want)
				}
			}
		}
	}
}

func TestCronRejectsWhatTheCalendarRejects(t *testing.T) {
	for _, bad := range []string{"", "* * * *", "* * * * * *", "61 * * * *", "*/0 * * * *", "1,* * * * *", "5/2 * * * *", "5-1 * * * *", "* * * * *\n*", "a * * * *"} {
		_, theirs := calendar.Parse(bad, "UTC")
		_, ours := parseCron(bad, "UTC")
		if (theirs == nil) != (ours == nil) {
			t.Fatalf("%q: calendar %v, runner %v", bad, theirs, ours)
		}
	}
	if _, err := parseCron("* * * * *", "Not/AZone"); err == nil {
		t.Fatal("unknown zone")
	}
}
