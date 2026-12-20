package calendar

import (
	"fmt"
	"sort"
	"time"
)

const (
	MaxPreviewWindow = 8 * 366 * 24 * time.Hour
	MaxPreviewCount  = 1000
)

// Preview returns up to limit occurrences in UTC, in the half-open instant
// interval [from, until). A short result means the window contained fewer
// occurrences. Nonexistent local minutes are skipped. Only the first instant
// of any repeated local minute is eligible, even if it precedes from.
func (s Schedule) Preview(from, until time.Time, limit int) ([]time.Time, error) {
	if s.location == nil {
		return nil, fmt.Errorf("expected a parsed schedule")
	}
	if !from.Before(until) || until.Sub(from) > MaxPreviewWindow {
		return nil, fmt.Errorf("expected a positive preview window of at most %s", MaxPreviewWindow)
	}
	if limit < 1 || limit > MaxPreviewCount {
		return nil, fmt.Errorf("preview limit must be between 1 and %d", MaxPreviewCount)
	}

	from, until = from.UTC(), until.UTC()
	result := make([]time.Time, 0, limit)
	for start := from; start.Before(until); {
		end := start.Truncate(24 * time.Hour).Add(24 * time.Hour)
		if until.Before(end) {
			end = until
		}
		zones := s.zoneIntervals(start, end)
		for i := len(zones) - 1; i >= 0; i-- {
			zone := zones[i]
			first := zone.start
			if first.Before(start) {
				first = start
			}
			if !first.Before(zone.end) {
				continue
			}
			wallFirst, wallEnd := first.Add(zone.offset), zone.end.Add(zone.offset)
			for day := wallFirst.Truncate(24 * time.Hour); day.Before(wallEnd); day = day.AddDate(0, 0, 1) {
				if !s.matchesDay(day) {
					continue
				}
				firstMinute := 0
				if day.Before(wallFirst) {
					firstMinute = int((wallFirst.Sub(day) + time.Minute - 1) / time.Minute)
				}
				for _, minute := range s.minutes[sort.SearchInts(s.minutes, firstMinute):] {
					wall := day.Add(time.Duration(minute) * time.Minute)
					if !wall.Before(wallEnd) {
						break
					}
					if seenWallTime(wall, zones[i+1:]) {
						continue
					}
					result = append(result, wall.Add(-zone.offset))
					if len(result) == limit {
						return result, nil
					}
				}
			}
		}
		start = end
	}
	return result, nil
}

type zoneInterval struct {
	start  time.Time
	end    time.Time
	offset time.Duration
}

// zoneIntervals visits constant-offset periods from newest to oldest. The
// extra lookback includes any earlier mapping of a repeated wall time.
// Every offset in the embedded IANA database has magnitude below 24 hours.
func (s Schedule) zoneIntervals(from, until time.Time) []zoneInterval {
	lookback := from.Add(-48 * time.Hour)
	var intervals []zoneInterval
	for end := until; lookback.Before(end); {
		last := end.Add(-time.Nanosecond).In(s.location)
		_, seconds := last.Zone()
		start, _ := last.ZoneBounds()
		start = start.UTC()
		if start.IsZero() || start.Before(lookback) {
			start = lookback
		}
		intervals = append(intervals, zoneInterval{start, end, time.Duration(seconds) * time.Second})
		end = start
	}
	return intervals
}

func seenWallTime(wall time.Time, earlier []zoneInterval) bool {
	for _, zone := range earlier {
		instant := wall.Add(-zone.offset)
		if !instant.Before(zone.start) && instant.Before(zone.end) {
			return true
		}
	}
	return false
}
