// Package calendar implements the CronHub schedule dialect and preview rules.
package calendar

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	Dialect      = "cronhub-5-field"
	RulesVersion = 1
)

type Schedule struct {
	expression string
	timezone   string
	location   *time.Location
	minutes    []int
	days       field
	months     field
	weekdays   field
}

type field struct {
	values   uint64
	wildcard bool
}

func (f field) contains(value int) bool {
	return f.values&(uint64(1)<<value) != 0
}

// Parse accepts five fields with wildcards, lists, inclusive ranges and
// positive steps on wildcards or ranges. Month and weekday names are
// case-insensitive. Sunday can be written as 0 or 7.
func Parse(expression, timezone string) (Schedule, error) {
	if strings.ContainsAny(expression, "\r\n") {
		return Schedule{}, fmt.Errorf("expected a single cron line")
	}
	parts := strings.Fields(expression)
	if len(parts) != 5 {
		return Schedule{}, fmt.Errorf("expected five cron fields, got %d", len(parts))
	}

	specs := []struct {
		name     string
		min, max int
		names    []string
	}{
		{"minute", 0, 59, nil},
		{"hour", 0, 23, nil},
		{"day of month", 1, 31, nil},
		{"month", 1, 12, strings.Fields("JAN FEB MAR APR MAY JUN JUL AUG SEP OCT NOV DEC")},
		{"day of week", 0, 7, strings.Fields("SUN MON TUE WED THU FRI SAT")},
	}
	var fields [5]field
	for i, spec := range specs {
		parsed, err := parseField(parts[i], spec.min, spec.max, spec.names)
		if err != nil {
			return Schedule{}, fmt.Errorf("%s %q: %w", spec.name, parts[i], err)
		}
		fields[i] = parsed
	}

	location, err := loadLocation(timezone)
	if err != nil {
		return Schedule{}, err
	}

	if fields[4].contains(7) {
		fields[4].values |= 1
	}
	var minutes []int
	for hour := range 24 {
		if fields[1].contains(hour) {
			for minute := range 60 {
				if fields[0].contains(minute) {
					minutes = append(minutes, hour*60+minute)
				}
			}
		}
	}
	return Schedule{
		expression: expression,
		timezone:   timezone,
		location:   location,
		minutes:    minutes,
		days:       fields[2],
		months:     fields[3],
		weekdays:   fields[4],
	}, nil
}

func (s Schedule) Expression() string { return s.expression }

func (s Schedule) Timezone() string { return s.timezone }

func parseField(input string, minValue, maxValue int, names []string) (field, error) {
	result := field{wildcard: strings.HasPrefix(input, "*")}
	for _, item := range strings.Split(input, ",") {
		base, stepText, hasStep := strings.Cut(item, "/")
		step := 1
		if hasStep {
			var err error
			step, err = parseNumber(stepText)
			if err != nil || step == 0 {
				return field{}, fmt.Errorf("invalid step %q", stepText)
			}
		}

		first, last := minValue, maxValue
		if base == "*" {
			if strings.Contains(input, ",") {
				return field{}, fmt.Errorf("wildcards must be used outside lists")
			}
		} else {
			from, through, hasRange := strings.Cut(base, "-")
			if hasStep && !hasRange {
				return field{}, fmt.Errorf("steps require a wildcard or range")
			}
			var err error
			first, err = parseValue(from, minValue, maxValue, names)
			if err != nil {
				return field{}, err
			}
			last = first
			if hasRange {
				last, err = parseValue(through, minValue, maxValue, names)
				if err != nil {
					return field{}, err
				}
			}
			if last < first {
				return field{}, fmt.Errorf("descending range")
			}
		}

		for value := first; value <= last; value += min(step, last-first+1) {
			result.values |= uint64(1) << value
		}
	}
	return result, nil
}

func parseValue(input string, minValue, maxValue int, names []string) (int, error) {
	for i, name := range names {
		if strings.EqualFold(input, name) {
			return minValue + i, nil
		}
	}
	value, err := parseNumber(input)
	if err != nil || value < minValue || value > maxValue {
		return 0, fmt.Errorf("value %q outside supported values", input)
	}
	return value, nil
}

func parseNumber(input string) (int, error) {
	for _, r := range input {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("expected decimal digits")
		}
	}
	return strconv.Atoi(input)
}

func (s Schedule) matchesDay(day time.Time) bool {
	if !s.months.contains(int(day.Month())) {
		return false
	}
	dom := s.days.contains(day.Day())
	dow := s.weekdays.contains(int(day.Weekday()))
	// A leading wildcard, including a stepped wildcard, follows the
	// Vixie-style wildcard rule. Use OR only when both fields are restricted.
	if s.days.wildcard || s.weekdays.wildcard {
		return dom && dow
	}
	return dom || dow
}

// Location is the schedule's IANA time zone, for rendering a UTC occurrence in the zone it was planned in.
func (s Schedule) Location() *time.Location { return s.location }
