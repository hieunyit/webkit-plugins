package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the runner image has no tz database of its own; Go's copy is embedded
)

// The runner evaluates a Local schedule with its own copy of the calendar rules. It cannot import
// backend/calendar: the runner image is built from the *_linux.go files of this directory alone. The two copies are
// held together by cron_linux_test.go, which compares them over many expressions, zones and DST changes
// (docs/architecture/local-mode.md section 2.7, plan line 23).
const (
	cronDialect      = "cronhub-5-field"
	cronRulesVersion = 1
)

type cronField struct {
	values   uint64
	wildcard bool
}

func (f cronField) contains(v int) bool { return f.values&(uint64(1)<<v) != 0 }

// cronSpec is a parsed five-field schedule in one IANA zone.
type cronSpec struct {
	loc                    *time.Location
	minutes, hours         cronField
	days, months, weekdays cronField
}

func parseCron(expression, timezone string) (*cronSpec, error) {
	if strings.ContainsAny(expression, "\r\n") {
		return nil, errors.New("expected a single cron line")
	}
	parts := strings.Fields(expression)
	if len(parts) != 5 {
		return nil, fmt.Errorf("expected five cron fields, got %d", len(parts))
	}
	specs := []struct {
		min, max int
		names    []string
	}{
		{0, 59, nil}, {0, 23, nil}, {1, 31, nil},
		{1, 12, strings.Fields("JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC")},
		{0, 7, strings.Fields("SUN MON TUE WED THU FRI SAT")},
	}
	var fields [5]cronField
	for i, spec := range specs {
		f, err := parseCronField(parts[i], spec.min, spec.max, spec.names)
		if err != nil {
			return nil, fmt.Errorf("field %d %q: %w", i+1, parts[i], err)
		}
		fields[i] = f
	}
	if timezone == "" || timezone == "Local" {
		return nil, errors.New("an explicit IANA timezone is required")
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, fmt.Errorf("unsupported IANA timezone %q", timezone)
	}
	if fields[4].contains(7) {
		fields[4].values |= 1
	}
	return &cronSpec{loc: loc, minutes: fields[0], hours: fields[1], days: fields[2], months: fields[3], weekdays: fields[4]}, nil
}

func parseCronField(input string, minValue, maxValue int, names []string) (cronField, error) {
	result := cronField{wildcard: strings.HasPrefix(input, "*")}
	for _, item := range strings.Split(input, ",") {
		base, stepText, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			var err error
			step, err = cronNumber(stepText)
			if err != nil || step == 0 {
				return cronField{}, fmt.Errorf("invalid step %q", stepText)
			}
		}
		first, last := minValue, maxValue
		if base == "*" {
			if strings.Contains(input, ",") {
				return cronField{}, errors.New("wildcards must be used outside lists")
			}
		} else {
			from, through, hasRange := strings.Cut(base, "-")
			if hasStep && !hasRange {
				return cronField{}, errors.New("steps require a wildcard or range")
			}
			var err error
			if first, err = cronValue(from, minValue, maxValue, names); err != nil {
				return cronField{}, err
			}
			last = first
			if hasRange {
				if last, err = cronValue(through, minValue, maxValue, names); err != nil {
					return cronField{}, err
				}
			}
			if last < first {
				return cronField{}, errors.New("descending range")
			}
		}
		for value := first; value <= last; value += min(step, last-first+1) {
			result.values |= uint64(1) << value
		}
	}
	return result, nil
}

func cronValue(input string, minValue, maxValue int, names []string) (int, error) {
	for i, name := range names {
		if strings.EqualFold(input, name) {
			return minValue + i, nil
		}
	}
	value, err := cronNumber(input)
	if err != nil || value < minValue || value > maxValue {
		return 0, fmt.Errorf("value %q outside supported values", input)
	}
	return value, nil
}

func cronNumber(input string) (int, error) {
	for _, r := range input {
		if r < '0' || r > '9' {
			return 0, errors.New("expected decimal digits")
		}
	}
	return strconv.Atoi(input)
}

// fires reports whether the minute starting at t (whole UTC minute) is a scheduled time. A wall-clock time that does
// not exist (spring forward) never occurs as an instant, so it is skipped by construction; a wall-clock time that
// occurs twice (fall back) fires only the first time.
func (s *cronSpec) fires(t time.Time) bool {
	local := t.In(s.loc)
	if !s.minutes.contains(local.Minute()) || !s.hours.contains(local.Hour()) || !s.months.contains(int(local.Month())) {
		return false
	}
	dom, dow := s.days.contains(local.Day()), s.weekdays.contains(int(local.Weekday()))
	if s.days.wildcard || s.weekdays.wildcard {
		if !dom || !dow {
			return false
		}
	} else if !dom && !dow {
		return false
	}
	return !s.repeatedWallTime(t, local)
}

// repeatedWallTime is true when the same wall-clock reading already happened in the zone interval before the latest
// transition, that is, after a fall back.
func (s *cronSpec) repeatedWallTime(t, local time.Time) bool {
	start, _ := local.ZoneBounds()
	if start.IsZero() || t.Sub(start) >= 48*time.Hour {
		return false
	}
	_, offset := local.Zone()
	previous := start.Add(-time.Nanosecond).In(s.loc)
	_, previousOffset := previous.Zone()
	if previousOffset <= offset {
		return false
	}
	earlier := t.Add(time.Duration(offset-previousOffset) * time.Second)
	previousStart, _ := previous.ZoneBounds()
	return earlier.Before(start) && (previousStart.IsZero() || !earlier.Before(previousStart))
}

// between lists the scheduled minutes in [from, until], both whole minutes, oldest first.
func (s *cronSpec) between(from, until time.Time) []time.Time {
	var out []time.Time
	for t := from; !t.After(until); t = t.Add(time.Minute) {
		if s.fires(t) {
			out = append(out, t)
		}
	}
	return out
}
