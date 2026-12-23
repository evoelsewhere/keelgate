package triggers

import (
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// wallClockSchedule fires a schedule at wall-clock times once for each, across the changes of daylight saving: a
// time that a change repeats fires the first time only, and the times a change skips fire once, at the first moment
// after it (docs/guides/create-a-trigger.md).
type wallClockSchedule struct {
	// fields is the parsed expression, which is read against a clock with no changes.
	fields cron.Schedule
	loc    *time.Location
}

// atWallClockTimes reports whether an expression names hours of the day. One whose hour field starts with "*", or
// lists every hour, is an interval: it fires each hour that passes, a repeated one included.
func atWallClockTimes(expression string, sched cron.Schedule) bool {
	spec, ok := sched.(*cron.SpecSchedule)
	// A "TZ=" prefix sets a zone of its own, which the parser's schedule keeps to.
	if !ok || spec.Location != time.Local {
		return false
	}
	const everyHour = 1<<24 - 1
	parts := strings.Fields(expression)
	return !strings.HasPrefix(parts[1], "*") && !strings.HasPrefix(parts[1], "?") && spec.Hour&everyHour != everyHour
}

// Next returns the first time after t at which the schedule fires, zero when it has none.
func (s wallClockSchedule) Next(t time.Time) time.Time {
	wall := wallTime(t.In(s.loc))
	for {
		wall = s.fields.Next(wall)
		if wall.IsZero() {
			return wall
		}
		// A repeated or skipped wall time can name a moment that is not after t.
		if at := s.instant(wall); at.After(t) {
			return at.In(t.Location())
		}
	}
}

// wallTime is what the clock shows at t, as a time in UTC.
func wallTime(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
}

// instant is the first moment the clock of the schedule's zone shows wall, or, when a change skips wall, the moment
// of that change.
func (s wallClockSchedule) instant(wall time.Time) time.Time {
	// The offsets on both sides of any change near wall.
	_, before := wall.Add(-24 * time.Hour).In(s.loc).Zone()
	_, after := wall.Add(24 * time.Hour).In(s.loc).Zone()
	early, late := wall.Add(-time.Duration(max(before, after))*time.Second), wall.Add(-time.Duration(min(before, after))*time.Second)
	for _, at := range []time.Time{early, late} {
		if wallTime(at.In(s.loc)).Equal(wall) {
			return at
		}
	}
	change, _ := late.In(s.loc).ZoneBounds()
	return change
}
