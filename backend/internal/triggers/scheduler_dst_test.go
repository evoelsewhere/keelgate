package triggers

import (
	"slices"
	"testing"
	"time"
)

// firedBetween is every minute from start to end at which the scheduler's minutely pass finds the schedule due.
func firedBetween(t *testing.T, expression string, start, end time.Time) []string {
	t.Helper()
	sched, loc, err := ParseSchedule(&ScheduleConfig{CronExpression: expression, Timezone: "America/New_York"})
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	var out []string
	for at := start; at.Before(end); at = at.Add(time.Minute) {
		if firesAt(sched, loc, at) {
			out = append(out, at.UTC().Format("02 15:04"))
		}
	}
	return out
}

// New York skips 02:00 to 03:00 on 8 March 2026 (07:00 UTC) and repeats 01:00 to 02:00 on 1 November 2026
// (05:00 and 06:00 UTC).
func TestSchedule_DaylightSaving(t *testing.T) {
	spring := time.Date(2026, 3, 8, 4, 0, 0, 0, time.UTC)
	autumn := time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name       string
		expression string
		start      time.Time
		hours      int
		want       []string
	}{
		{"a time the spring change skips fires right after it", "30 2 * * *", spring, 6, []string{"08 07:00"}},
		{"two skipped times fire once", "10,40 2 * * *", spring, 6, []string{"08 07:00"}},
		{"a skipped time and the first one after it fire once", "0 2,3 * * *", spring, 6, []string{"08 07:00"}},
		{"a repeated time fires the first time only", "30 1 * * *", autumn, 6, []string{"01 05:30"}},
		{"an hourly schedule fires each hour in spring", "30 * * * *", spring.Add(2 * time.Hour), 3, []string{"08 06:30", "08 07:30", "08 08:30"}},
		{"an hourly schedule fires each hour in autumn", "30 * * * *", autumn, 4, []string{"01 04:30", "01 05:30", "01 06:30", "01 07:30"}},
		{"an every-other-hour schedule keeps both repeated hours", "30 */1 * * *", autumn.Add(time.Hour), 2, []string{"01 05:30", "01 06:30"}},
		{"all hours written out are hourly", "30 0-23 * * *", autumn.Add(time.Hour), 2, []string{"01 05:30", "01 06:30"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := firedBetween(t, tc.expression, tc.start, tc.start.Add(time.Duration(tc.hours)*time.Hour))
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q fired at %v, want %v", tc.expression, got, tc.want)
			}
		})
	}
}

// The preview shows what the scheduler does.
func TestNextFires_AcrossDaylightSaving(t *testing.T) {
	for _, tc := range []struct {
		expression string
		from       time.Time
		want       []string
	}{
		{"30 2 * * *", time.Date(2026, 3, 7, 12, 0, 0, 0, time.UTC), []string{"08 07:00", "09 06:30"}},
		{"30 1 * * *", time.Date(2026, 11, 1, 4, 0, 0, 0, time.UTC), []string{"01 05:30", "02 06:30"}},
		{"30 1 * * *", time.Date(2026, 11, 1, 6, 10, 0, 0, time.UTC), []string{"02 06:30", "03 06:30"}},
	} {
		fires, err := NextFires(&ScheduleConfig{CronExpression: tc.expression, Timezone: "America/New_York"}, tc.from, 2)
		if err != nil {
			t.Fatalf("NextFires: %v", err)
		}
		got := make([]string, len(fires))
		for i, f := range fires {
			got[i] = f.UTC().Format("02 15:04")
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%q from %s: %v, want %v", tc.expression, tc.from, got, tc.want)
		}
	}
}
