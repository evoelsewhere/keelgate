package triggers

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// spawn bounds concurrency: with a single slot, a second dispatch cannot start
// until the first releases. This is the cap that stops a per-minute tick from
// piling goroutines up under a database stall.
func TestScheduler_SpawnBoundsConcurrentWork(t *testing.T) {
	s := &Scheduler{sem: make(chan struct{}, 1)}

	firstRunning := make(chan struct{})
	release := make(chan struct{})
	s.spawn(context.Background(), func(context.Context) {
		close(firstRunning)
		<-release
	})
	<-firstRunning // the only slot is now held

	secondRan := make(chan struct{})
	go s.spawn(context.Background(), func(context.Context) { close(secondRan) })

	select {
	case <-secondRan:
		t.Fatal("a second op ran while the only slot was held; concurrency is not bounded")
	case <-time.After(50 * time.Millisecond):
		// Good: blocked on the semaphore.
	}

	close(release) // free the slot
	select {
	case <-secondRan:
	case <-time.After(2 * time.Second):
		t.Fatal("the second op did not run after the slot freed")
	}
}

// A canceled context skips the spawn entirely, so shutdown does not start new
// scheduled work.
func TestScheduler_SpawnSkipsWhenCanceled(t *testing.T) {
	s := &Scheduler{sem: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	ran := make(chan struct{})
	s.spawn(ctx, func(context.Context) { close(ran) })

	select {
	case <-ran:
		t.Error("spawn ran fn despite an already-canceled context")
	case <-time.After(30 * time.Millisecond):
		// Good: skipped.
	}
}

// The spawned op runs on a context with a deadline, so a stalled query gives up
// and frees its slot rather than blocking a goroutine forever.
func TestScheduler_SpawnAppliesTimeout(t *testing.T) {
	s := &Scheduler{sem: make(chan struct{}, 1)}

	gotDeadline := make(chan bool, 1)
	s.spawn(context.Background(), func(opCtx context.Context) {
		_, ok := opCtx.Deadline()
		gotDeadline <- ok
	})

	select {
	case ok := <-gotDeadline:
		if !ok {
			t.Error("a scheduled op ran without a deadline; a stalled query could hold its slot forever")
		}
	case <-time.After(time.Second):
		t.Fatal("the op did not run")
	}
}

// scheduledTrigger stores a scheduled trigger last changed at changed.
func scheduledTrigger(t *testing.T, deps *testDeps, cron string, catchUp bool, changed time.Time) Trigger {
	t.Helper()
	trig := newAdmissionTrigger(t, deps, OverflowWait, 4, 100)
	stored := deps.repo.triggers[trig.ID]
	stored.Kind = KindScheduled
	stored.ScheduleConfig = &ScheduleConfig{CronExpression: cron, Timezone: "UTC", CatchUp: catchUp}
	stored.CreatedAt, stored.UpdatedAt = changed.Add(-24*time.Hour), changed
	return *stored
}

// Creating, editing and enabling a trigger all move updated_at, and no minute
// before it was missed.
func TestScheduler_NoMissedMinutesFromBeforeTheLastChange(t *testing.T) {
	for name, age := range map[string]time.Duration{
		"a new schedule":                      0,
		"a schedule changed or enabled again": 10 * time.Minute,
	} {
		for _, catchUp := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, catch_up %v", name, catchUp), func(t *testing.T) {
				svc, deps := newTestService(t)
				now := time.Now().UTC()
				trig := scheduledTrigger(t, deps, "* * * * *", catchUp, now.Add(-age))
				sched, loc, err := ParseSchedule(trig.ScheduleConfig)
				if err != nil {
					t.Fatal(err)
				}

				NewScheduler(svc, deps.repo, silentLogger(), nil).reconcileMissed(context.Background(), trig, sched, loc, now)

				deliveries := deps.repo.allDeliveries()
				for _, d := range deliveries {
					if !d.ScheduledAt.After(trig.UpdatedAt) {
						t.Errorf("delivery for %s, which is before the change at %s", d.ScheduledAt, trig.UpdatedAt)
					}
				}
				// The minutes after the change and before the current one.
				want := max(int(now.Truncate(time.Minute).Sub(trig.UpdatedAt.Truncate(time.Minute))/time.Minute)-1, 0)
				if len(deliveries) != want {
					t.Errorf("deliveries = %d, want %d", len(deliveries), want)
				}
				if !catchUp && len(deps.repo.pending) != 0 {
					t.Errorf("fires queued = %d, want none without catch_up", len(deps.repo.pending))
				}
			})
		}
	}
}

// An outage may last longer than an hour. The look back goes to the last tick on
// record, at most a week, and a trigger that catches up runs the newest ones.
func TestScheduler_LooksBackToTheLastRecordedTick(t *testing.T) {
	now := time.Date(2026, 12, 23, 3, 10, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { return new(now.Add(-d)) }
	for _, tc := range []struct {
		name, cron, overflow string
		catchUp              bool
		last                 *time.Time
		missed, queued       int
		first                time.Time // the oldest one queued
	}{
		{name: "a nightly run missed for more than an hour", cron: "0 2 * * *", overflow: OverflowWait, catchUp: true,
			last: ago(25*time.Hour + 10*time.Minute), queued: 1, first: now.Add(-70 * time.Minute)},
		{name: "without catch-up it is recorded", cron: "0 2 * * *", overflow: OverflowWait,
			last: ago(25*time.Hour + 10*time.Minute), missed: 1},
		{name: "two days of an hourly schedule", cron: "0 * * * *", overflow: OverflowWait, catchUp: true,
			last: ago(48*time.Hour + 10*time.Minute), missed: 38, queued: 10, first: now.Add(-9*time.Hour - 10*time.Minute)},
		{name: "replace keeps the newest", cron: "0 * * * *", overflow: OverflowReplace, catchUp: true,
			last: ago(5*time.Hour + 10*time.Minute), missed: 4, queued: 1, first: now.Add(-10 * time.Minute)},
		{name: "replace leaves it to the minute that is due", cron: "*/10 * * * *", overflow: OverflowReplace, catchUp: true,
			last: ago(time.Hour), missed: 5},
		{name: "no further than a week", cron: "0 2 * * *", overflow: OverflowWait, catchUp: true,
			last: ago(20 * 24 * time.Hour), queued: 7, first: now.Add(-6*24*time.Hour - 70*time.Minute)},
		{name: "a bounded number of records", cron: "* * * * *", overflow: OverflowWait, catchUp: true,
			last: ago(24 * time.Hour), missed: 50, queued: 10, first: now.Add(-10 * time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, deps := newTestService(t)
			trig := scheduledTrigger(t, deps, tc.cron, tc.catchUp, now.Add(-30*24*time.Hour))
			trig.Overflow = tc.overflow
			sched, loc, err := ParseSchedule(trig.ScheduleConfig)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := deps.repo.InsertScheduledDelivery(context.Background(), &Delivery{ID: "last", TenantID: testTenant,
				TriggerID: &trig.ID, Kind: KindScheduled, Status: StatusDispatched, ScheduledAt: tc.last}); err != nil {
				t.Fatal(err)
			}
			s := NewScheduler(svc, deps.repo, silentLogger(), nil)

			// A second pass finds nothing the first one left out.
			for range 2 {
				s.reconcileMissed(context.Background(), trig, sched, loc, now)
			}

			var missed, queued int
			var first time.Time
			for _, d := range deps.repo.allDeliveries() {
				switch d.Status {
				case StatusMissed:
					missed++
				case StatusVerified:
					if queued++; first.IsZero() {
						first = *d.ScheduledAt
					}
				}
			}
			if missed != tc.missed || queued != tc.queued || !first.Equal(tc.first) {
				t.Errorf("missed %d, queued %d from %s; want %d, %d from %s", missed, queued, first, tc.missed, tc.queued, tc.first)
			}
		})
	}
}

// A schedule that is due every minute is never "not due", and still has missed
// minutes after downtime. A trigger that catches up fires the newest ones, oldest
// first and before the current minute.
func TestScheduler_EveryMinuteScheduleReconcilesBeforeItFires(t *testing.T) {
	for _, catchUp := range []bool{false, true} {
		t.Run(fmt.Sprintf("catch_up %v", catchUp), func(t *testing.T) {
			svc, deps := newTestService(t)
			before := time.Now().UTC()
			trig := scheduledTrigger(t, deps, "* * * * *", catchUp, before.Add(-30*time.Minute))
			s := NewScheduler(svc, deps.repo, silentLogger(), nil)

			s.tick(context.Background())
			// The pass runs in one goroutine, which gives its slot back when done.
			waitFor(t, func() bool { return len(s.sem) == 0 })

			deliveries := deps.repo.allDeliveries()
			if len(deliveries) < 30 {
				t.Fatalf("deliveries = %d, want the minutes of the downtime and the current one", len(deliveries))
			}
			last := deliveries[len(deliveries)-1]
			if last.ScheduledAt.Before(before.Truncate(time.Minute)) || last.Status != StatusVerified {
				t.Errorf("last delivery = %s %q, want the current minute fired", last.ScheduledAt, last.Status)
			}
			for i, d := range deliveries[:len(deliveries)-1] {
				wantStatus := StatusMissed
				if catchUp && i >= len(deliveries)-1-maxCatchUp {
					wantStatus = StatusVerified
				}
				if !d.ScheduledAt.Before(*deliveries[i+1].ScheduledAt) {
					t.Fatalf("delivery %d is for %s, not before the next one", i, d.ScheduledAt)
				}
				if d.Status != wantStatus {
					t.Fatalf("delivery for %s = %q, want %q", d.ScheduledAt, d.Status, wantStatus)
				}
			}
			pending := deps.repo.pendingFor(trig.ID)
			want := 1
			if catchUp {
				want = maxCatchUp + 1
			}
			if len(pending) != want {
				t.Fatalf("fires queued = %d, want %d", len(pending), want)
			}
			if pending[len(pending)-1].DeliveryID != last.ID {
				t.Error("the current minute's fire is not the newest one waiting")
			}
		})
	}
}

// The store counts minutes on its own clock, which may be past the minute of the
// tick. That minute is the tick's to fire, not one to record as missed.
func TestScheduler_ReconcileLeavesTheTickItsOwnMinute(t *testing.T) {
	svc, deps := newTestService(t)
	tickAt := time.Now().UTC().Add(-3 * time.Minute)
	trig := scheduledTrigger(t, deps, "* * * * *", false, tickAt.Add(-10*time.Minute))
	sched, loc, err := ParseSchedule(trig.ScheduleConfig)
	if err != nil {
		t.Fatal(err)
	}

	NewScheduler(svc, deps.repo, silentLogger(), nil).reconcileMissed(context.Background(), trig, sched, loc, tickAt)

	for _, d := range deps.repo.allDeliveries() {
		if !d.ScheduledAt.Before(tickAt.Truncate(time.Minute)) {
			t.Errorf("recorded %s as missed, at or after the tick at %s", d.ScheduledAt, tickAt)
		}
	}
}
