// Package usagewindow defines the reporting windows of the usage pages, so the
// inference gateway and keelgate-agents cut them the same way. A window of days
// holds whole calendar days of a time zone and ends with today.
package usagewindow

import (
	"errors"
	"time"
	_ "time/tzdata" // the service images have no time zone database
)

// Period names a reporting window.
type Period string

const (
	Period24h Period = "24h"
	Period7d  Period = "7d"
	Period30d Period = "30d"
	Period90d Period = "90d"
)

// ErrInvalidPeriod is returned by Parse for a value that is not a period.
var ErrInvalidPeriod = errors.New("period must be one of 24h, 7d, 30d, 90d")

// ErrInvalidZone is returned by ParseZone for a value that is not an IANA time zone.
var ErrInvalidZone = errors.New("time_zone must be an IANA time zone, such as Europe/Paris")

// sizes returns a period's days and the days of a chart bucket, which divide
// them. An unknown period gets the 7d sizes, so a bucket is never zero.
func sizes(p Period) (days, bucket int) {
	switch p {
	case Period30d:
		return 30, 3
	case Period90d:
		return 90, 6
	default:
		return 7, 1
	}
}

// ParseZone validates a time_zone query value. An empty value is UTC.
func ParseZone(raw string) (*time.Location, error) {
	// "Local" is the zone of the server, which no caller can mean.
	if raw == "Local" {
		return nil, ErrInvalidZone
	}
	loc, err := time.LoadLocation(raw)
	if err != nil {
		return nil, ErrInvalidZone
	}
	return loc, nil
}

// Parse validates a period query value. An empty value is 7d.
func Parse(raw string) (Period, error) {
	switch p := Period(raw); p {
	case "":
		return Period7d, nil
	case Period24h, Period7d, Period30d, Period90d:
		return p, nil
	}
	return "", ErrInvalidPeriod
}

// Window is a period's window [Start, End).
type Window struct {
	Start, End time.Time
	// Buckets are the starts of the chart buckets, the first at Start. A bucket
	// ends where the next one starts, the last at End.
	Buckets []time.Time
	// PreviousStart and PreviousEnd are the same stretch one period earlier. It
	// ends at the same time of day, so that a day that is not over is compared
	// with as much of a day.
	PreviousStart, PreviousEnd time.Time
}

// BucketEnd is where bucket i ends.
func (w Window) BucketEnd(i int) time.Time {
	if i+1 < len(w.Buckets) {
		return w.Buckets[i+1]
	}
	return w.End
}

// For returns a period's window ending at now. 24h is the last 24 hours. The
// longer periods are calendar days in now's location, today included.
func For(p Period, now time.Time) Window {
	if p == Period24h {
		const length, bucket = 24 * time.Hour, 3 * time.Hour
		w := Window{Start: now.Add(-length), End: now, PreviousStart: now.Add(-2 * length), PreviousEnd: now.Add(-length)}
		for at := w.Start; at.Before(now); at = at.Add(bucket) {
			w.Buckets = append(w.Buckets, at)
		}
		return w
	}
	days, bucket := sizes(p)
	w := Window{End: now, PreviousStart: Day(now, 1-2*days), PreviousEnd: now.AddDate(0, 0, -days)}
	for d := 1 - days; d <= 0; d += bucket {
		w.Buckets = append(w.Buckets, Day(now, d))
	}
	w.Start = w.Buckets[0]
	return w
}

// Day returns the first instant of the calendar day offset days from now's, in
// now's location.
func Day(now time.Time, offset int) time.Time {
	y, m, d := now.Date()
	return DayStart(y, m, d+offset, now.Location())
}

// DayStart returns the first instant of a calendar day. Where the clock changes
// at midnight, time.Date answers with the wrong hour or the second of two
// midnights, so the offset is taken from noon and from before a change that morning.
func DayStart(year int, month time.Month, day int, loc *time.Location) time.Time {
	midnight := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	noon := time.Date(year, month, day, 12, 0, 0, 0, loc)
	at := func(t time.Time) time.Time {
		_, offset := t.Zone()
		return midnight.Add(-time.Duration(offset) * time.Second).In(loc)
	}
	start := at(noon)
	change, _ := noon.ZoneBounds()
	if change.IsZero() || change.Before(start) {
		return start
	}
	if before := at(change.Add(-time.Second)); before.Before(change) {
		return before
	}
	return change // midnight itself was skipped
}
