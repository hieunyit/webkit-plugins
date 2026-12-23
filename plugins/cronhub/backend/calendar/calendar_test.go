package calendar

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

func TestPreviewFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Dialect      string
		RulesVersion int
		TZData       string
		Cases        []struct {
			Name, Expression, Timezone string
			From, Until                time.Time
			Want                       []time.Time
		}
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Dialect != Dialect || fixture.RulesVersion != RulesVersion || fixture.TZData != TZDataVersion {
		t.Fatalf("fixture metadata is %s/%d/%s, want %s/%d/%s", fixture.Dialect, fixture.RulesVersion, fixture.TZData, Dialect, RulesVersion, TZDataVersion)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			schedule := mustParse(t, tc.Expression, tc.Timezone)
			got, err := schedule.Preview(tc.From, tc.Until, MaxPreviewCount)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.Want) {
				t.Fatalf("preview = %v, want UTC instants %v", got, tc.Want)
			}
		})
	}
}

func TestParseSupportedSyntax(t *testing.T) {
	expression := " 1,5-9/2 8-9 * jan-mAr 0,7 "
	schedule := mustParse(t, expression, "UTC")
	if schedule.Expression() != expression || schedule.Timezone() != "UTC" {
		t.Fatalf("source schedule = %q in %q", schedule.Expression(), schedule.Timezone())
	}
	start := time.Date(2026, time.January, 4, 8, 0, 30, 0, time.UTC)
	got, err := schedule.Preview(start, start.Add(20*time.Minute), MaxPreviewCount)
	if err != nil {
		t.Fatal(err)
	}
	want := []time.Time{start.Add(30 * time.Second), start.Add(4*time.Minute + 30*time.Second),
		start.Add(6*time.Minute + 30*time.Second), start.Add(8*time.Minute + 30*time.Second)}
	if !slices.Equal(got, want) {
		t.Fatalf("preview = %v, want %v", got, want)
	}
}

func TestParseRejectsUnsupportedSchedules(t *testing.T) {
	for _, expression := range []string{
		"", "@daily", "0 0 0 * * *", "0 0 * * * echo", "0 0\n* * *",
		"60 * * * *", "0 24 * * *", "0 0 0 * *", "0 0 * 13 *", "0 0 * * 8",
		"0 0 ? * *", "0 0 L * *", "0 0 * * MON#2", "0 0 1W * *",
		"*/0 * * * *", "2/3 * * * *", "4-2 * * * *", "1, * * * *", "+1 * * * *",
	} {
		if _, err := Parse(expression, "UTC"); err == nil {
			t.Errorf("accepted expression %q", expression)
		}
	}
	for _, location := range []string{"", "Local", "+07:00", "Unknown/Zone", "Asia/../UTC", "right/UTC"} {
		if _, err := Parse("* * * * *", location); err == nil {
			t.Errorf("accepted timezone %q", location)
		}
	}
}

func TestPreviewWindowAndClockSkew(t *testing.T) {
	schedule := mustParse(t, "* * * * *", "America/New_York")
	tick := time.Date(2026, time.June, 12, 13, 0, 0, 0, time.UTC)
	until := tick.Add(time.Minute)
	for _, from := range []time.Time{
		tick,
		tick.In(time.FixedZone("caller", 2*60*60)),
		tick.Add(-time.Nanosecond),
	} {
		got, err := schedule.Preview(from, until, 10)
		if err != nil || !slices.Equal(got, []time.Time{tick}) {
			t.Fatalf("preview from %s = %v, %v", from, got, err)
		}
	}
	got, err := schedule.Preview(tick.Add(time.Nanosecond), until, 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("preview after %s = %v, %v, want empty", tick, got, err)
	}
	got, err = schedule.Preview(tick, tick.Add(10*time.Minute), 1)
	if err != nil || !slices.Equal(got, []time.Time{tick}) {
		t.Fatalf("preview limited to one = %v, %v", got, err)
	}

	for _, tc := range []struct {
		from, until time.Time
		limit       int
	}{
		{tick, tick, 10},
		{until, tick, 10},
		{tick, tick.Add(MaxPreviewWindow + 1), 10},
		{tick, until, 0},
		{tick, until, MaxPreviewCount + 1},
	} {
		if _, err := schedule.Preview(tc.from, tc.until, tc.limit); err == nil {
			t.Errorf("accepted invalid preview parameters %+v", tc)
		}
	}
}

func TestCompareMigration(t *testing.T) {
	start := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	schedule := mustParse(t, "0 9 13 * FRI", "UTC")
	proposed, err := schedule.Preview(start, start.AddDate(0, 3, 0), MinimumMigrationOccurrences)
	if err != nil {
		t.Fatal(err)
	}
	shifted := slices.Clone(proposed)
	shifted[0] = shifted[0].Add(time.Second)
	duplicate := slices.Clone(proposed)
	duplicate[0] = duplicate[1]
	otherZone := slices.Clone(proposed)
	otherZone[0] = otherZone[0].In(time.FixedZone("UTC+7", 7*60*60))

	// The legacy parser intersects Friday and the thirteenth.
	legacy := []time.Time{time.Date(2026, time.November, 13, 9, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name             string
		source, proposed []time.Time
		want             MigrationComparison
	}{
		{"matching evidence", otherZone, proposed, MigrationMatches},
		{"clock skew changed the first instant", shifted, proposed, MigrationDiffers},
		{"legacy day rule differs", legacy, proposed, MigrationDiffers},
		{"extra source occurrence", proposed, proposed[:9], MigrationDiffers},
		{"insufficient evidence", proposed[:9], proposed[:9], MigrationInsufficient},
		{"duplicate evidence", duplicate, proposed, MigrationInvalidEvidence},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CompareMigration(tc.source, tc.proposed); got != tc.want {
				t.Fatalf("comparison = %q, want %q", got, tc.want)
			}
		})
	}
}

func mustParse(t *testing.T, expression, timezone string) Schedule {
	t.Helper()
	schedule, err := Parse(expression, timezone)
	if err != nil {
		t.Fatal(err)
	}
	return schedule
}
