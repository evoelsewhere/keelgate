package triggers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// seedAlertTrigger stores a trigger that follows its alerts, with room for maxParallel runs.
func seedAlertTrigger(t *testing.T, r *postgresRepository, tenant string, maxParallel int16) *Trigger {
	t.Helper()
	s := seedSource(t, r, tenant)
	tr := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID, Name: "alerts",
		AgentTypeID: "at-1", AgentSlug: "a", EventType: eventAlertFiring, PromptTemplate: "p", Enabled: true, AlertOver: AlertOverTell,
	})
	tr.MaxParallel = maxParallel
	if err := r.CreateTrigger(context.Background(), tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	return tr
}

// admitAlertNews stores a delivery of an alert and admits its fire.
func admitAlertNews(t *testing.T, r *postgresRepository, tr *Trigger, status, key string) string {
	t.Helper()
	ctx := context.Background()
	d := &Delivery{
		ID: uuid.NewString(), TenantID: tr.TenantID, SourceID: tr.SourceID, Kind: KindWebhook,
		ProviderDeliveryID: uuid.NewString(), EventType: alertEventPrefix + status, Status: StatusVerified,
	}
	if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
		t.Fatalf("InsertDelivery = %v, %v", inserted, err)
	}
	fields := map[string]string{alertNewsField: newAlertNews(integrations.Alert{Status: status, Key: key, Title: "t"}, false).encode()}
	if _, err := NewAdmission(r, silentLogger()).Admit(ctx, *tr, d.ID, fields); err != nil {
		t.Fatalf("Admit: %v", err)
	}
	return d.ID
}

// seedAlertRun stores a run in a state that a message of the alert started.
func seedAlertRun(t *testing.T, r *postgresRepository, tr *Trigger, key, state string) string {
	t.Helper()
	ctx := context.Background()
	run := seedRun(t, r, tr.TenantID, state)
	id := admitAlertNews(t, r, tr, "firing", key)
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE delivery_id = $1`, id); err != nil {
		t.Fatalf("delete pending: %v", err)
	}
	seedOutcome(t, r, tr.TenantID, id, tr.ID, RunStatusDispatched, run)
	return run
}

func claimedDeliveries(t *testing.T, r *postgresRepository, tenant string) []string {
	t.Helper()
	claimed, err := r.ClaimPending(context.Background(), 100)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	var out []string
	for _, p := range claimed {
		if p.TenantID == tenant {
			out = append(out, p.DeliveryID)
		}
	}
	return out
}

func TestPostgres_AlertOverIsStored(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 1)
	got, err := r.GetTrigger(context.Background(), tenant, tr.ID)
	if err != nil || got.AlertOver != AlertOverTell {
		t.Fatalf("stored = %+v, %v", got, err)
	}
	got.AlertOver = ""
	if err = r.UpdateTrigger(context.Background(), got, false, false); err != nil {
		t.Fatalf("UpdateTrigger: %v", err)
	}
	if got, err = r.GetTrigger(context.Background(), tenant, tr.ID); err != nil || got.AlertOver != "" {
		t.Errorf("after removing it: %q, %v", got.AlertOver, err)
	}
}

// The run of an alert may hold the last slot of its trigger. What it is told must
// not wait for that slot, and a fire of another alert must.
func TestPostgres_AlertMessagesNeedNoSlot(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 1)
	seedAlertRun(t, r, tr, "a", "active")

	other := admitAlertNews(t, r, tr, "firing", "b")
	repeat := admitAlertNews(t, r, tr, "firing", "a")
	if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{repeat}) {
		t.Fatalf("claimed %v, want the repeat %s alone, and not %s", got, repeat, other)
	}
	// The repeat is on its way, so the recovery waits until it arrived.
	over := admitAlertNews(t, r, tr, "resolved", "a")
	if got := claimedDeliveries(t, r, tenant); len(got) != 0 {
		t.Fatalf("claimed %v beside a message of the same alert", got)
	}
	if _, err := r.pool.Exec(context.Background(), `DELETE FROM trigger_pending_deliveries WHERE delivery_id = $1`, repeat); err != nil {
		t.Fatalf("release: %v", err)
	}
	if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{over}) {
		t.Fatalf("claimed %v, want the recovery %s", got, over)
	}
	// A message on its way takes no slot either: one is free as soon as the run settles.
	if _, err := r.pool.Exec(context.Background(), `UPDATE runs SET state = 'completed' WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatalf("settle the run: %v", err)
	}
	if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{other}) {
		t.Errorf("claimed %v, want the other alert %s", got, other)
	}
}

func TestPostgres_AlertRunsThatTakeAMessage(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 16)
	other := seedAlertTrigger(t, r, tenant, 16)
	var want []string
	for state, open := range map[string]bool{
		"pending": true, "starting": true, "active": true, "idle": true,
		"completing": false, "completed": false, "failed": false, "budget_exhausted": false, "terminated": false,
	} {
		if run := seedAlertRun(t, r, tr, "a", state); open {
			want = append(want, run)
		}
	}
	seedAlertRun(t, r, tr, "b", "active")
	seedAlertRun(t, r, other, "a", "active")
	// A run that took the alert beside its own work counts once, however many of its messages it took.
	joined := seedRun(t, r, tenant, "active")
	for range 2 {
		seedOutcome(t, r, tenant, admitAlertNews(t, r, tr, "firing", "a"), tr.ID, RunStatusJoined, joined)
	}
	want = append(want, joined)
	got, err := r.OpenAlertRuns(ctx, tr.ID, "a", "none")
	if slices.Sort(want); err != nil || !slices.Equal(got, want) {
		t.Errorf("open runs = %v, %v, want %v", got, err, want)
	}
	for key, want := range map[string]bool{"a": true, "c": false} {
		if known, err := r.AlertKnown(ctx, tr.ID, key); err != nil || known != want {
			t.Errorf("AlertKnown(%s) = %v, %v, want %v", key, known, err, want)
		}
	}
}

// However many messages of one alert come at once, one waits, and each of the
// others has its outcome.
func TestPostgres_AlertMessagesAtOnceLeaveOne(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	const n = 12
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() { admitAlertNews(t, r, tr, "firing", "a") })
	}
	wg.Wait()
	if waiting := pgCount(t, r, countPending, tenant); waiting != 1 {
		t.Fatalf("%d messages wait, want 1", waiting)
	}
	if replaced := pgCount(t, r, `SELECT count(*) FROM trigger_delivery_runs WHERE tenant_id = $1 AND status = 'superseded'`, tenant); replaced != n-1 {
		t.Errorf("%d outcomes, want %d", replaced, n-1)
	}
	claimed, err := r.ClaimPending(ctx, 100)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.TenantID == tenant })
	if i < 0 || claimed[i].CoalesceKey != "a" || !deref(claimed[i].AlertStarts) {
		t.Fatalf("claimed = %+v", claimed)
	}
	news, ok := readAlertNews(claimed[i].Fields)
	if !ok || len(news.Events) != n {
		t.Errorf("the message lists %d events, want %d", len(news.Events), n)
	}
}

// The outcome of a recovery that told nobody is one the table takes.
func TestPostgres_ARecoveryFoldedIntoItsAlert(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 1)
	tr.Coalesce = &CoalesceConfig{Key: "{{ alert.key }}", WindowSeconds: 60}
	fire := admitAlertNews(t, r, tr, "firing", "a")
	before := waitingFor(t, r, tr.ID, "a")
	over := admitAlertNews(t, r, tr, "resolved", "a")
	after := waitingFor(t, r, tr.ID, "a")
	if len(before) != 1 || len(after) != 1 || after[0].deliveryID != fire || !after[0].dispatchAfter.Equal(before[0].dispatchAfter) {
		t.Errorf("waiting before %+v and after %+v, want the fire with its window", before, after)
	}
	runs, err := r.ListDeliveryRunsForDeliveries(context.Background(), tenant, []string{over})
	if err != nil || len(runs[over]) != 1 || runs[over][0].Status != RunStatusAlertOver {
		t.Errorf("outcomes of the recovery = %+v, %v", runs[over], err)
	}
}

// The claim runs every second, so the lookup of an alert's runs has to use its index.
func TestPostgres_AlertRunsAreFoundByIndex(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 1)
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO trigger_deliveries (id, tenant_id, kind, status) SELECT $1 || '-' || n, $1, 'webhook', 'skipped' FROM generate_series(1, 5000) n
	`, tenant); err != nil {
		t.Fatalf("seed deliveries: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO trigger_delivery_keys (delivery_id, trigger_id, tenant_id, coalesce_key)
		SELECT $1 || '-' || n, $2, $1, 'key-' || n FROM generate_series(1, 5000) n
	`, tenant, tr.ID); err != nil {
		t.Fatalf("seed keys: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `ANALYZE trigger_delivery_keys`); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	rows, err := r.pool.Query(ctx, fmt.Sprintf(`EXPLAIN SELECT o.id FROM (VALUES ('%s', 'key-7', 'x')) AS p (trigger_id, coalesce_key, delivery_id) CROSS JOIN LATERAL (%s) o`,
		tr.ID, openAlertRunsSQL))
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatalf("scan: %v", err)
		}
		plan.WriteString(line + "\n")
	}
	if !strings.Contains(plan.String(), "idx_trigger_delivery_keys_key") {
		t.Errorf("plan reads the keys without their index:\n%s", plan.String())
	}
}

// An alert that repeats while it waits keeps its place, and is not the first that
// a full backlog drops.
func TestPostgres_ARepeatKeepsThePlaceOfItsAlert(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 1)
	admitAlertNews(t, r, tr, "firing", "first")
	second := admitAlertNews(t, r, tr, "firing", "second")
	third := admitAlertNews(t, r, tr, "firing", "third")
	first := admitAlertNews(t, r, tr, "firing", "first") // it still fires
	if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{first}) {
		t.Fatalf("claimed %v, want the alert that waits longest, %s", got, first)
	}
	// Its start failed, and it waits again. No slot is free then.
	if _, err := r.pool.Exec(t.Context(), `UPDATE trigger_pending_deliveries SET claimed_at = NULL WHERE delivery_id = $1`, first); err != nil {
		t.Fatalf("return the fire: %v", err)
	}
	seedAlertRun(t, r, tr, "other", "active")
	evicted, err := r.TrimPending(t.Context(), tr.ID, 3)
	if err != nil || len(evicted) != 1 || evicted[0].DeliveryID != second {
		t.Errorf("evicted %+v, %v, want the alert that is silent for longest, %s, and not %s or %s", evicted, err, second, first, third)
	}
}

// A recovery that came while its fire was being started waits for that fire,
// whichever way the fire goes back to the queue.
func TestPostgres_ARecoveryWaitsForItsFire(t *testing.T) {
	for name, giveBack := range map[string]func(r *postgresRepository, p PendingDelivery) error{
		"a fault that passes": func(r *postgresRepository, p PendingDelivery) error {
			return r.RetryPending(t.Context(), p.ID, p.DeliveryID, time.Minute, "waiting")
		},
		"a run that starts": func(r *postgresRepository, p PendingDelivery) error {
			return r.HoldPending(t.Context(), p.ID, p.DeliveryID, time.Minute, "waiting")
		},
		"a worker that stops": func(r *postgresRepository, p PendingDelivery) error {
			return r.ReturnPending(t.Context(), []string{p.ID}, time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, tenant := testRepo(t)
			tr := seedAlertTrigger(t, r, tenant, 4)
			fire := admitAlertNews(t, r, tr, "firing", "a")
			claimed, err := r.ClaimPending(t.Context(), 100)
			i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
			if err != nil || i < 0 {
				t.Fatalf("claim = %v, %v", claimed, err)
			}
			if waiting, err := r.WaitingAlert(t.Context(), tr.ID, "a"); err != nil || waiting != nil {
				t.Errorf("waiting = %+v, %v, want none", waiting, err)
			}
			over := admitAlertNews(t, r, tr, "resolved", "a")
			if waiting, err := r.WaitingAlert(t.Context(), tr.ID, "a"); err != nil || waiting == nil || waiting.DeliveryID != over || deref(waiting.AlertStarts) {
				t.Errorf("waiting = %+v, %v, want the recovery %s", waiting, err, over)
			}
			if err := giveBack(r, claimed[i]); err != nil {
				t.Fatalf("give back: %v", err)
			}
			if got := claimedDeliveries(t, r, tenant); len(got) != 0 {
				t.Fatalf("claimed %v before the fire of the alert, which waits", got)
			}
			if _, err := r.pool.Exec(t.Context(), `UPDATE trigger_pending_deliveries SET dispatch_after = NULL WHERE tenant_id = $1`, tenant); err != nil {
				t.Fatalf("pass time: %v", err)
			}
			for _, want := range []string{fire, over} {
				if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{want}) {
					t.Fatalf("claimed %v, want %s", got, want)
				}
				if _, err := r.pool.Exec(t.Context(), `DELETE FROM trigger_pending_deliveries WHERE delivery_id = $1`, want); err != nil {
					t.Fatalf("release: %v", err)
				}
			}
		})
	}
}

// A recovery at a worker is put together with the fire it overtook, on the row of
// that fire, and its own row goes when the worker releases it.
func TestPostgres_ARecoveryJoinsTheFireBehindIt(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 4)
	over := admitAlertNews(t, r, tr, "resolved", "a")
	if _, err := r.pool.Exec(t.Context(), `UPDATE trigger_pending_deliveries SET dispatch_after = NULL WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatalf("pass time: %v", err)
	}
	claimed, err := r.ClaimPending(t.Context(), 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == over })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	fire := admitAlertNews(t, r, tr, "firing", "a")
	again := claimed[i]
	again.ID = uuid.NewString()
	news, _ := readAlertNews(again.Fields)
	if result, err := NewAdmission(r, silentLogger()).admitAlert(t.Context(), *tr, &again, news); err != nil || result != AdmitSettled {
		t.Fatalf("admit = %v, %v", result, err)
	}
	if err := r.ReleasePending(t.Context(), claimed[i].ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	behind, err := r.WaitingAlert(t.Context(), tr.ID, "a")
	if err != nil || behind == nil || behind.DeliveryID != fire || !deref(behind.AlertStarts) {
		t.Fatalf("waiting = %+v, %v, want the fire", behind, err)
	}
	if n, _ := readAlertNews(behind.Fields); !n.over() || len(n.Events) != 2 {
		t.Errorf("the fire carries %+v, want both messages", n)
	}
	if waiting := pgCount(t, r, countPending, tenant); waiting != 1 {
		t.Errorf("%d messages wait, want 1", waiting)
	}
}

// What a run is told while it starts is no backlog: more alerts neither evict it,
// nor does it take a place from them.
func TestPostgres_AFullBacklogKeepsWhatAnOpenRunIsTold(t *testing.T) {
	for _, status := range []string{"resolved", "firing"} {
		t.Run(status, func(t *testing.T) {
			r, tenant := testRepo(t)
			tr := seedAlertTrigger(t, r, tenant, 1)
			tr.MaxQueueDepth = 5
			run := seedAlertRun(t, r, tr, "a", "starting")
			news := admitAlertNews(t, r, tr, status, "a")
			claimed, err := r.ClaimPending(t.Context(), 100)
			i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == news })
			if err != nil || i < 0 {
				t.Fatalf("claim = %v, %v", claimed, err)
			}
			// The run takes no message yet, so the message waits, as holdForAlertRun does it.
			if err := r.HoldPending(t.Context(), claimed[i].ID, news, 10*time.Second, "waiting for run "+run); err != nil {
				t.Fatal(err)
			}
			var fires []string
			for n := range 7 {
				fires = append(fires, admitAlertNews(t, r, tr, "firing", fmt.Sprintf("other-%d", n)))
			}
			runs, err := r.ListDeliveryRunsForDeliveries(t.Context(), tenant, append(fires, news))
			if err != nil || len(runs[news]) != 0 {
				t.Errorf("the message for the run has the outcome %+v, %v, want it to wait", runs[news], err)
			}
			for n, id := range fires {
				if evicted := len(runs[id]) != 0; evicted != (n < 2) {
					t.Errorf("fire %d evicted = %v, want only the two oldest of 7 at a depth of 5", n, evicted)
				}
			}
		})
	}
}

func TestPostgres_AlertOngoing(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 16)
	other := seedAlertTrigger(t, r, tenant, 16)
	seedAlertRun(t, r, tr, "open", "active")
	seedAlertRun(t, r, tr, "ended", "completed")
	admitAlertNews(t, r, tr, "firing", "waits")
	admitAlertNews(t, r, tr, "resolved", "over")
	seedAlertRun(t, r, other, "elsewhere", "active")
	for key, want := range map[string]bool{"open": true, "ended": false, "waits": true, "over": false, "elsewhere": false, "unknown": false} {
		if got, err := r.AlertOngoing(ctx, tr.ID, key); err != nil || got != want {
			t.Errorf("AlertOngoing(%s) = %v, %v, want %v", key, got, err, want)
		}
	}
}

// What the sender sent counts, also as a repeat, and what a person replayed does not.
func TestPostgres_ArrivedWithin(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	s := seedSource(t, r, tenant)
	insert := func(original *string, by string, ago time.Duration) string {
		t.Helper()
		d := &Delivery{
			ID: uuid.NewString(), TenantID: tenant, SourceID: s.ID, Kind: KindWebhook, ProviderDeliveryID: uuid.NewString(),
			EventType: eventAlertFiring, Status: StatusVerified, RedeliveryOf: original, FiredBy: by,
		}
		if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
			t.Fatalf("InsertDelivery = %v, %v", inserted, err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE trigger_deliveries SET received_at = now() - make_interval(secs => $2) WHERE id = $1`, d.ID, ago.Seconds()); err != nil {
			t.Fatalf("age the delivery: %v", err)
		}
		return d.ID
	}
	check := func(id string, want bool) {
		t.Helper()
		if got, err := r.ArrivedWithin(ctx, id, time.Minute); err != nil || got != want {
			t.Errorf("ArrivedWithin = %v, %v, want %v", got, err, want)
		}
	}
	check(insert(nil, "", 10*time.Second), true)
	id := insert(nil, "", time.Hour)
	check(id, false)
	insert(&id, "user-1", 0)
	check(id, false)
	insert(&id, "", 10*time.Second)
	check(id, true)
}
