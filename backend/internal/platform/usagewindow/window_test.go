package usagewindow

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Period
		err  error
	}{
		{"", Period7d, nil},
		{"24h", Period24h, nil},
		{"90d", Period90d, nil},
		{"1y", "", ErrInvalidPeriod},
		{"7D", "", ErrInvalidPeriod},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if got, err := Parse(tc.raw); got != tc.want || err != tc.err {
				t.Errorf("Parse(%q) = %q, %v; want %q, %v", tc.raw, got, err, tc.want, tc.err)
			}
		})
	}
}

func TestParseZone(t *testing.T) {
	for raw, want := range map[string]string{"": "UTC", "UTC": "UTC", "Asia/Ho_Chi_Minh": "Asia/Ho_Chi_Minh", "Asia/Saigon": "Asia/Saigon"} {
		if loc, err := ParseZone(raw); err != nil || loc.String() != want {
			t.Errorf("ParseZone(%q) = %v, %v; want %s", raw, loc, err, want)
		}
	}
	for _, raw := range []string{"Local", "Mars/Olympus", "+07:00", "../etc/passwd"} {
		if loc, err := ParseZone(raw); err != ErrInvalidZone {
			t.Errorf("ParseZone(%q) = %v, %v; want ErrInvalidZone", raw, loc, err)
		}
	}
}

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := ParseZone(name)
	if err != nil {
		t.Fatalf("zone %s: %v", name, err)
	}
	return loc
}

// On a Thursday evening at UTC+7 the last bucket is that Thursday from its own
// midnight, and a request at 00:16 on the 23rd is of the 23rd.
func TestForHoldsCalendarDaysAndEndsWithToday(t *testing.T) {
	loc := zone(t, "Asia/Ho_Chi_Minh")
	now := time.Date(2026, 12, 24, 19, 43, 0, 0, loc)
	w := For(Period7d, now)
	if len(w.Buckets) != 7 || w.Start != w.Buckets[0] || !w.End.Equal(now) {
		t.Fatalf("window = %+v", w)
	}
	for i, at := range w.Buckets {
		if want := time.Date(2026, 12, 18+i, 0, 0, 0, 0, loc); !at.Equal(want) {
			t.Errorf("bucket %d starts %v, want %v", i, at, want)
		}
	}
	early := time.Date(2026, 12, 23, 0, 16, 0, 0, loc)
	if early.Before(w.Buckets[5]) || !early.Before(w.BucketEnd(5)) || w.Buckets[5].Day() != 23 {
		t.Errorf("00:16 on the 23rd is not in the bucket [%v, %v)", w.Buckets[5], w.BucketEnd(5))
	}
	if !w.PreviousStart.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, loc)) || !w.PreviousEnd.Equal(time.Date(2026, 12, 17, 19, 43, 0, 0, loc)) {
		t.Errorf("previous = [%v, %v), want the same days and time of day a week earlier", w.PreviousStart, w.PreviousEnd)
	}
}

func TestForCutsWholeDays(t *testing.T) {
	now := time.Date(2026, 10, 3, 14, 23, 5, 0, time.UTC)
	for _, tc := range []struct {
		period              Period
		days, buckets, size int
	}{{Period7d, 7, 7, 1}, {Period30d, 30, 10, 3}, {Period90d, 90, 15, 6}, {"unknown", 7, 7, 1}} {
		t.Run(string(tc.period), func(t *testing.T) {
			w := For(tc.period, now)
			if len(w.Buckets) != tc.buckets || !w.Start.Equal(time.Date(2026, 10, 4-tc.days, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("%d buckets from %v, want %d over %d days", len(w.Buckets), w.Start, tc.buckets, tc.days)
			}
			// The last bucket holds today and the days before it.
			if last := w.Buckets[len(w.Buckets)-1]; !last.Equal(time.Date(2026, 10, 4-tc.size, 0, 0, 0, 0, time.UTC)) {
				t.Errorf("last bucket starts %v", last)
			}
		})
	}
}

func TestFor24hIsTheLast24Hours(t *testing.T) {
	now := time.Date(2026, 10, 3, 14, 23, 5, 0, time.UTC)
	w := For(Period24h, now)
	if len(w.Buckets) != 8 || !w.Start.Equal(now.Add(-24*time.Hour)) || !w.PreviousStart.Equal(now.Add(-48*time.Hour)) || !w.PreviousEnd.Equal(w.Start) {
		t.Errorf("window = %+v", w)
	}
}

// A day with a clock change is as long as it is, and starts at its first instant
// where midnight is skipped or comes twice.
func TestDayWithAClockChange(t *testing.T) {
	for _, tc := range []struct {
		name, zone string
		month      time.Month
		day        int
		start      string // UTC
		hours      float64
	}{
		{"spring forward", "America/New_York", time.March, 8, "2026-03-08T05:00:00Z", 23},
		{"fall back", "America/New_York", time.November, 1, "2026-11-01T04:00:00Z", 25},
		{"east of UTC", "Europe/Berlin", time.March, 29, "2026-03-28T23:00:00Z", 23},
		{"midnight is skipped", "America/Santiago", time.September, 6, "2026-09-06T04:00:00Z", 23},
		{"midnight comes twice", "Atlantic/Azores", time.October, 25, "2026-10-25T00:00:00Z", 25},
		{"half an hour", "Australia/Lord_Howe", time.October, 4, "2026-10-03T13:30:00Z", 23.5},
		{"no change", "Asia/Ho_Chi_Minh", time.December, 24, "2026-12-23T17:00:00Z", 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc := zone(t, tc.zone)
			start, next := DayStart(2026, tc.month, tc.day, loc), DayStart(2026, tc.month, tc.day+1, loc)
			if got := start.UTC().Format(time.RFC3339); got != tc.start {
				t.Errorf("starts %s, want %s", got, tc.start)
			}
			if got := next.Sub(start).Hours(); got != tc.hours {
				t.Errorf("%v hours long, want %v", got, tc.hours)
			}
			if _, m, d := start.Date(); m != tc.month || d != tc.day {
				t.Errorf("starts on %v %d", m, d)
			}
			if before := start.Add(-time.Nanosecond); before.Day() == tc.day {
				t.Errorf("%v is of the same day", before)
			}
		})
	}
}
