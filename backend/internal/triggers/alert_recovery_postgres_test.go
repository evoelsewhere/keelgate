package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// seedAlertTrigger stores a trigger that follows its alerts, with room for maxParallel runs.
func seedAlertTrigger(t *testing.T, r *postgresRepository, tenant string, maxParallel int16) *Trigger {
	t.Helper()
	return seedAlertTriggerOver(t, r, tenant, maxParallel, AlertOverTell)
}

// seedAlertTriggerOver is seedAlertTrigger for a trigger that ends its alerts another way.
func seedAlertTriggerOver(t *testing.T, r *postgresRepository, tenant string, maxParallel int16, over string) *Trigger {
	t.Helper()
	s := seedSource(t, r, tenant)
	tr := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, SourceID: s.ID, Name: "alerts",
		AgentTypeID: "at-1", AgentSlug: "a", EventType: eventAlertFiring, PromptTemplate: "p", Enabled: true, AlertOver: over,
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
	id, err := admitAlertNewsTo(context.Background(), r, tr, status, key)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// admitAlertNewsTo is admitAlertNews for a caller that cannot stop the test, such as a goroutine.
func admitAlertNewsTo(ctx context.Context, r *postgresRepository, tr *Trigger, status, key string) (string, error) {
	d := &Delivery{
		ID: uuid.NewString(), TenantID: tr.TenantID, SourceID: tr.SourceID, Kind: KindWebhook,
		ProviderDeliveryID: uuid.NewString(), EventType: alertEventPrefix + status, Status: StatusVerified,
	}
	if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
		return "", fmt.Errorf("InsertDelivery = %v, %v", inserted, err)
	}
	fields := map[string]string{alertNewsField: newAlertNews(integrations.Alert{Status: status, Key: key, Title: "t"}, false).encode()}
	if _, err := NewAdmission(r, silentLogger()).Admit(ctx, *tr, d.ID, fields); err != nil {
		return "", fmt.Errorf("Admit: %w", err)
	}
	return d.ID, nil
}

// claimAlertMessage has the queue hand out the message of this delivery, as a
// worker's poll does. A message that waits out a delay is made ready first: a
// test cannot wait for it, and the delay says nothing about what is tried here.
func claimAlertMessage(t *testing.T, r *postgresRepository, deliveryID string) PendingDelivery {
	t.Helper()
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET dispatch_after = now() WHERE delivery_id = $1`, deliveryID); err != nil {
		t.Fatalf("end the wait of %s: %v", deliveryID, err)
	}
	claimed, err := r.ClaimPending(ctx, 100)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == deliveryID })
	if i < 0 {
		t.Fatalf("claim = %+v, want the message of %s", claimed, deliveryID)
	}
	return claimed[i]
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

// The queue on Postgres hands out the recovery while the fire of its alert waits.
func TestPostgres_ARecoveryWaitsForItsFire(t *testing.T) {
	r, tenant := testRepo(t)
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(t.Context(), 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	over := admitAlertNews(t, r, tr, "resolved", "a")
	if settled, err := r.RetryAlertPending(t.Context(), claimed[i], 10*time.Second, "waiting"); err != nil || len(settled) != 1 || settled[0].DeliveryID != over {
		t.Fatalf("settled = %+v, %v, want the recovery %s taken into its fire", settled, err, over)
	}
	if _, err := r.pool.Exec(t.Context(), `UPDATE trigger_pending_deliveries SET dispatch_after = NULL WHERE id = $1`, claimed[i].ID); err != nil {
		t.Fatalf("end the fire's wait: %v", err)
	}
	again, err := r.ClaimPending(t.Context(), 100)
	j := slices.IndexFunc(again, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || j < 0 {
		t.Fatalf("claim = %+v, %v, want the fire", again, err)
	}
	if news, ok := readAlertNews(again[j].Fields); !ok || !news.over() {
		t.Errorf("the fire carries %+v, want it over: the run starts with both facts", news)
	}
}

// A message of an alert that waits is held back while another of the same alert
// is being dispatched, however long the claim is: a run that takes a minute to
// answer opens no window in which the alert's recovery is settled for good.
func TestPostgres_AMessageWaitsWhileAnotherIsDispatched(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET claimed_at = now() - interval '1 hour' WHERE id = $1`, claimed[i].ID); err != nil {
		t.Fatalf("age the claim: %v", err)
	}
	admitAlertNews(t, r, tr, "resolved", "a")
	if got := claimedDeliveries(t, r, tenant); len(got) != 0 {
		t.Fatalf("claimed %v beside a message of the same alert that is being dispatched", got)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_pending_deliveries WHERE id = $1`, claimed[i].ID); err != nil {
		t.Fatalf("release: %v", err)
	}
	if got := claimedDeliveries(t, r, tenant); len(got) != 1 {
		t.Errorf("claimed %v, want the recovery once the dispatch has ended", got)
	}
}

// A claimed fire that goes back to the queue takes in the message of its alert
// that arrived while a worker held it, in one step. That message's outcome is
// returned for the caller to record.
func TestPostgres_ReturningAFireTakesInItsAlert(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	over := admitAlertNews(t, r, tr, "resolved", "a")
	settled, err := r.RetryAlertPending(ctx, claimed[i], 0, "waiting")
	if err != nil || len(settled) != 1 || settled[0].DeliveryID != over || settled[0].Status != RunStatusAlertOver || deref(settled[0].Error) != reasonAlertToldLater {
		t.Fatalf("settled = %+v, %v, want the recovery %s told later", settled, err, over)
	}
	waiting := waitingFor(t, r, tr.ID, "a")
	if len(waiting) != 1 || waiting[0].deliveryID != fire {
		t.Fatalf("waiting = %+v, want the fire %s alone", waiting, fire)
	}
	again, err := r.ClaimPending(ctx, 100)
	j := slices.IndexFunc(again, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || j < 0 || !deref(again[j].AlertStarts) {
		t.Fatalf("claimed = %+v, %v, want the fire", again, err)
	}
	news, ok := readAlertNews(again[j].Fields)
	if !ok || !news.over() || len(news.Events) != 2 {
		t.Errorf("the fire carries %+v, want it over with two events", news)
	}

	// With nothing of its alert arrived, the fire goes back as it was.
	if settled, err := r.RetryAlertPending(ctx, again[j], time.Minute, "waiting"); err != nil || len(settled) != 0 {
		t.Errorf("settled = %+v, %v, want none", settled, err)
	}
	if got := claimedDeliveries(t, r, tenant); len(got) != 0 {
		t.Errorf("claimed %v, want the fire to wait out its delay", got)
	}
}

// A claimed fire that a dying worker puts back without a delay does the same.
func TestPostgres_ReturnPendingTakesInItsAlert(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	admitAlertNews(t, r, tr, "resolved", "a")
	settled, err := r.ReturnAlertPending(ctx, []PendingDelivery{claimed[i]}, 0)
	if err != nil || len(settled) != 1 || deref(settled[0].Error) != reasonAlertToldLater {
		t.Fatalf("settled = %+v, %v, want the recovery told later", settled, err)
	}
	got, err := r.ClaimPending(ctx, 100)
	j := slices.IndexFunc(got, func(p PendingDelivery) bool { return p.TenantID == tenant })
	if err != nil || j < 0 || got[j].DeliveryID != fire || got[j].AlertStarts == nil || !*got[j].AlertStarts {
		t.Fatalf("claimed = %+v, %v, want the fire alone", got, err)
	}
	if news, ok := readAlertNews(got[j].Fields); !ok || !news.over() {
		t.Errorf("the fire carries %+v, want it over", news)
	}
}

// A worker that dies holds its claim until the sweep takes it back. The fire and
// the recovery that came meanwhile are then both in the queue, and only the fire
// is handed out: the recovery would find no run of its alert and be settled for good.
func TestPostgres_AStaleClaimLeavesOneMessageOfItsAlert(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	admitAlertNews(t, r, tr, "resolved", "a")
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET claimed_at = now() - interval '1 hour' WHERE id = $1`, claimed[i].ID); err != nil {
		t.Fatalf("age the claim: %v", err)
	}
	if _, err := r.ReclaimStalePending(ctx, StaleClaimWindow); err != nil {
		t.Fatalf("ReclaimStalePending: %v", err)
	}
	got := claimedDeliveries(t, r, tenant)
	if !slices.Equal(got, []string{fire}) {
		t.Fatalf("claimed %v, want the fire %s alone", got, fire)
	}
}

// A fire the queue took the claim of back is refused when it tries to take in
// what arrived of its alert, rather than answered with an empty message. An empty
// one would be read as the recovery of the alert, and settled against a delivery
// that has no id: the fire would start nothing and be recorded nowhere.
func TestPostgres_TakingInAnAlertNeedsTheClaim(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	admitAlertNews(t, r, tr, "resolved", "a")
	backdateClaim(t, r, claimed[i].ID, StaleClaimWindow+time.Minute)
	if reclaimed, err := r.ReclaimStalePending(ctx, StaleClaimWindow); err != nil || len(reclaimed) != 1 {
		t.Fatalf("reclaim = %v, %v, want the fire", reclaimed, err)
	}
	waiting, settled, err := r.TakeInAlertMessages(ctx, claimed[i])
	if !errors.Is(err, ErrPendingNotClaimed) {
		t.Fatalf("take in = %+v, %+v, %v, want ErrPendingNotClaimed", waiting, settled, err)
	}
	if len(settled) != 0 {
		t.Errorf("settled = %+v, want nothing recorded for a fire this worker no longer holds", settled)
	}
	// Both messages of the alert still wait, and the fire is the one handed out.
	if got := waitingFor(t, r, tr.ID, "a"); len(got) != 2 {
		t.Fatalf("waiting = %+v, want the fire and the recovery that arrived", got)
	}
	if got := claimedDeliveries(t, r, tenant); !slices.Equal(got, []string{fire}) {
		t.Errorf("claimed %v, want the fire %s alone", got, fire)
	}
}

// Every message of an alert that waits beside a claimed fire is taken in when
// the fire goes back to the queue, and each of them has its own outcome. A
// delivery that lost its outcome reads as in progress for good.
//
// Admission leaves one message of an alert waiting, so the second recovery below
// is stored as its own row by hand: the statement takes in what waits, and this
// holds it to that.
func TestPostgres_AReturnedFireTakesInEveryWaitingMessage(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	first := admitAlertNews(t, r, tr, "resolved", "a")
	second := seedWaitingAlertMessage(t, r, tr, "resolved", "a")

	settled, err := r.RetryAlertPending(ctx, claimed[i], 0, waitingReasonPrefix+"for a fault to pass")
	if err != nil || len(settled) != 2 {
		t.Fatalf("settled = %+v, %v, want the outcome of each of the two messages that waited", settled, err)
	}
	told := map[string]bool{}
	for _, dr := range settled {
		if dr.Status != RunStatusAlertOver || deref(dr.Error) != reasonAlertToldLater {
			t.Errorf("outcome of %s = %s (%q), want %s (%q)", dr.DeliveryID, dr.Status, deref(dr.Error), RunStatusAlertOver, reasonAlertToldLater)
		}
		told[dr.DeliveryID] = true
	}
	if !told[first] || !told[second] {
		t.Errorf("outcomes for %v, want both %s and %s", told, first, second)
	}
}

// seedWaitingAlertMessage stores a delivery and its queue row, as admission would
// for a message of an alert that arrives while none of its alert waits.
func seedWaitingAlertMessage(t *testing.T, r *postgresRepository, tr *Trigger, status, key string) string {
	t.Helper()
	ctx := context.Background()
	d := &Delivery{
		ID: uuid.NewString(), TenantID: tr.TenantID, SourceID: tr.SourceID, Kind: KindWebhook,
		ProviderDeliveryID: uuid.NewString(), EventType: alertEventPrefix + status, Status: StatusVerified,
	}
	if inserted, err := r.InsertDelivery(ctx, d); err != nil || !inserted {
		t.Fatalf("InsertDelivery = %v, %v", inserted, err)
	}
	news := newAlertNews(integrations.Alert{Status: status, Key: key, Title: "t"}, false)
	fields, err := json.Marshal(map[string]string{alertNewsField: news.encode()})
	if err != nil {
		t.Fatalf("marshal fields: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO trigger_pending_deliveries (id, tenant_id, trigger_id, delivery_id, fields, coalesce_key, alert_starts, dispatch_after)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now())
	`, uuid.NewString(), tr.TenantID, tr.ID, d.ID, fields, key, !news.over()); err != nil {
		t.Fatalf("store a waiting message of an alert: %v", err)
	}
	return d.ID
}

// A worker that puts back the copy of a fire it claimed before that fire took in
// a newer message of its alert writes nothing of the older copy. The row still
// carries the newer message's delivery and the news of both: writing the copy
// back would lose the message that was taken in, and its outcome is already
// recorded, so it cannot come back.
//
// It takes a message of the alert arriving after the take-in for that write to
// happen at all, which is why a third message arrives below before the fire goes
// back.
func TestPostgres_PuttingBackAnOlderCopyKeepsWhatWasTakenIn(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed, err := r.ClaimPending(ctx, 100)
	i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
	if err != nil || i < 0 {
		t.Fatalf("claim = %v, %v", claimed, err)
	}
	repeat := admitAlertNews(t, r, tr, "firing", "a")
	// The fire is about to start its run, and takes in the repeat that arrived meanwhile.
	waiting, settled, err := r.TakeInAlertMessages(ctx, claimed[i])
	if err != nil || waiting.DeliveryID != repeat || len(settled) != 1 || settled[0].DeliveryID != fire {
		t.Fatalf("take in = %+v, %+v, %v, want the repeat %s in the fire's place", waiting, settled, err, repeat)
	}
	// Another message of the alert arrives, and then the start fails: the worker puts back the copy it claimed before all that.
	admitAlertNews(t, r, tr, "resolved", "a")
	if _, err := r.ReturnAlertPending(ctx, []PendingDelivery{claimed[i]}, 0); err != nil {
		t.Fatalf("ReturnAlertPending: %v", err)
	}
	got := waitingFor(t, r, tr.ID, "a")
	if len(got) != 1 || got[0].deliveryID != repeat {
		t.Fatalf("waiting = %+v, want the repeat %s where it was", got, repeat)
	}
	again, err := r.ClaimPending(ctx, 100)
	j := slices.IndexFunc(again, func(p PendingDelivery) bool { return p.DeliveryID == repeat })
	if err != nil || j < 0 {
		t.Fatalf("claim = %+v, %v, want the repeat %s", again, err, repeat)
	}
	news, ok := readAlertNews(again[j].Fields)
	if !ok || len(news.Events) != 3 {
		t.Fatalf("the fire carries %+v, want the news of all three messages", news)
	}
	if !news.over() {
		t.Errorf("the fire carries %+v, want it over: the recovery that arrived is in it", news)
	}
}

// A worker gives back the fires of several triggers in one call, and each message
// of an alert takes in what arrived of its own alert. The triggers are locked in
// one order whichever order the fires are listed in, so two workers doing this at
// once cannot each hold the trigger the other asks for.
func TestPostgres_ReturningFiresOfSeveralTriggers(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	first, second := seedAlertTrigger(t, r, tenant, 4), seedAlertTrigger(t, r, tenant, 4)
	var fires []PendingDelivery
	for _, tr := range []*Trigger{first, second} {
		fire := admitAlertNews(t, r, tr, "firing", "a")
		claimed, err := r.ClaimPending(ctx, 100)
		i := slices.IndexFunc(claimed, func(p PendingDelivery) bool { return p.DeliveryID == fire })
		if err != nil || i < 0 {
			t.Fatalf("claim = %v, %v, want the fire of %s", claimed, err, tr.Name)
		}
		fires = append(fires, claimed[i])
		admitAlertNews(t, r, tr, "resolved", "a")
	}
	reversed := []PendingDelivery{fires[1], fires[0]}
	settled, err := r.ReturnAlertPending(ctx, reversed, 0)
	if err != nil || len(settled) != 2 {
		t.Fatalf("settled = %+v, %v, want one recovery of each trigger told later", settled, err)
	}
	got, err := r.ClaimPending(ctx, 100)
	if err != nil || len(got) != 2 {
		t.Fatalf("claim = %+v, %v, want the fire of each trigger", got, err)
	}
	for _, tr := range []*Trigger{first, second} {
		i := slices.IndexFunc(got, func(p PendingDelivery) bool { return p.TriggerID == tr.ID })
		if i < 0 || !deref(got[i].AlertStarts) {
			t.Fatalf("claimed %+v, want the fire of %s", got, tr.Name)
		}
		if news, ok := readAlertNews(got[i].Fields); !ok || !news.over() {
			t.Errorf("the fire of %s carries %+v, want it over", tr.Name, news)
		}
	}
}

// The triggers of a batch are locked in the order of their ids, whichever order
// the caller listed the fires in. Two workers that each took their own order could
// each hold the trigger row the other asks for, and Postgres would abort one.
func TestInTriggerOrder_OneOrderForEveryCaller(t *testing.T) {
	fires := []PendingDelivery{
		{ID: "p-3", TriggerID: "t-b"},
		{ID: "p-1", TriggerID: "t-c"},
		{ID: "p-2", TriggerID: "t-a"},
		{ID: "p-4", TriggerID: "t-b"},
	}
	var got []string
	for _, p := range inTriggerOrder(fires) {
		got = append(got, p.TriggerID+"/"+p.ID)
	}
	if want := []string{"t-a/p-2", "t-b/p-3", "t-b/p-4", "t-c/p-1"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if fires[0].ID != "p-3" {
		t.Errorf("the caller's slice was reordered: %+v", fires)
	}
}

// A claimed message of an alert that takes in what arrived of its alert is
// written on the row the worker claimed, and the rows of the messages it took in
// are removed in the same transaction. What the dispatch goes on with is that
// row, so the next write it makes has to find it by its id: a message naming one
// of the removed rows would have that write refused, and the fire lost for good.
func TestPostgres_ATakenInMessageStaysOnTheRowItWasClaimedOn(t *testing.T) {
	for _, c := range []struct {
		name string
		// over is what the trigger does when an alert is over, held and arrived the
		// status of the message a worker holds and of the one that arrives meanwhile.
		over          string
		held, arrived string
		// leftIsArrived says which of the two deliveries the message that is left
		// carries, and starts whether it starts a run.
		leftIsArrived bool
		starts        bool
	}{
		{"a newer fire takes the place of the fire", AlertOverTell, "firing", "firing", true, true},
		{"the recovery goes into the fire", AlertOverTell, "firing", "resolved", false, true},
		{"in cancel mode the recovery takes the place of the fire", AlertOverCancel, "firing", "resolved", true, false},
		{"a fire takes the place of the recovery", AlertOverTell, "resolved", "firing", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, tenant := testRepo(t)
			ctx := context.Background()
			tr := seedAlertTriggerOver(t, r, tenant, 4, c.over)
			held := admitAlertNews(t, r, tr, c.held, "a")
			claimed := claimAlertMessage(t, r, held)
			arrived := admitAlertNews(t, r, tr, c.arrived, "a")
			left := held
			if c.leftIsArrived {
				left = arrived
			}

			waiting, settled, err := r.TakeInAlertMessages(ctx, claimed)
			if err != nil {
				t.Fatalf("TakeInAlertMessages: %v", err)
			}
			if waiting.ID != claimed.ID {
				t.Errorf("the message is on row %s, want the row the worker claimed, %s: the rows it took in are gone", waiting.ID, claimed.ID)
			}
			if waiting.DeliveryID != left {
				t.Errorf("the delivery is %s, want %s", waiting.DeliveryID, left)
			}
			if deref(waiting.AlertStarts) != c.starts {
				t.Errorf("the message starts a run: %v, want %v", deref(waiting.AlertStarts), c.starts)
			}
			if len(settled) != 1 {
				t.Errorf("settled = %+v, want the outcome of the message that was taken in", settled)
			}

			if _, err := r.RetryAlertPending(ctx, waiting, 0, waitingReasonPrefix+"to be tried again after a platform fault"); err != nil {
				t.Fatalf("holding the message the take-in answered with: %v", err)
			}
			if got := waitingFor(t, r, tr.ID, "a"); len(got) != 1 || got[0].deliveryID != left {
				t.Fatalf("waiting = %+v, want the one message of the alert, %s", got, left)
			}
			again := claimAlertMessage(t, r, left)
			if again.ID != claimed.ID {
				t.Errorf("the queue handed out row %s, want the row the worker claimed, %s", again.ID, claimed.ID)
			}
		})
	}
}

// A worker puts a claimed message of an alert back under the lock of its trigger
// and then the lock of its row, the order admission takes them in. In the opposite
// order each of the two could hold what the other asks for, and Postgres would
// abort one of them. The trigger's lock is held here from a second connection, as
// admission holds it, and NOWAIT on the row says the return is not holding it.
func TestPostgres_APutBackLocksTheTriggerBeforeTheFire(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	tr := seedAlertTrigger(t, r, tenant, 4)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed := claimAlertMessage(t, r, fire)
	admitAlertNews(t, r, tr, "resolved", "a")

	held, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = held.Rollback(ctx) }()
	var lockedID string
	if err := held.QueryRow(ctx, `SELECT id FROM triggers WHERE id = $1 FOR UPDATE`, tr.ID).Scan(&lockedID); err != nil {
		t.Fatalf("lock the trigger: %v", err)
	}

	returned := make(chan error, 1)
	go func() {
		_, err := r.ReturnAlertPending(ctx, []PendingDelivery{claimed}, 0)
		returned <- err
	}()
	awaitLockWaiter(t, r, "%FROM triggers WHERE id = $1 FOR UPDATE%")

	row, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	_, locked := row.Exec(ctx, `SELECT 1 FROM trigger_pending_deliveries WHERE id = $1 FOR UPDATE NOWAIT`, claimed.ID)
	_ = row.Rollback(ctx)
	if locked != nil {
		t.Errorf("the fire is locked while the return waits for its trigger: %v", locked)
	}

	if err := held.Commit(ctx); err != nil {
		t.Fatalf("release the trigger: %v", err)
	}
	if err := <-returned; err != nil {
		t.Fatalf("ReturnAlertPending: %v", err)
	}
	if got := waitingFor(t, r, tr.ID, "a"); len(got) != 1 || got[0].deliveryID != fire {
		t.Errorf("waiting = %+v, want the fire %s alone, with the recovery taken in", got, fire)
	}
}

// awaitLockWaiter waits for a backend of this database to be blocked on a lock
// while running a statement that reads like query.
func awaitLockWaiter(t *testing.T, r *postgresRepository, query string) {
	t.Helper()
	for range 500 {
		var waiting int
		err := r.pool.QueryRow(context.Background(), `
			SELECT count(*) FROM pg_stat_activity
			WHERE  datname = current_database() AND wait_event_type = 'Lock' AND query LIKE $1
		`, query).Scan(&waiting)
		if err != nil {
			t.Fatalf("read pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing ever waited on a lock for %s", query)
}

func newServiceOnPostgres(t *testing.T, r *postgresRepository) (*Service, *agentsStub) {
	t.Helper()
	cipher, err := newSecretCipher(testCipherKey)
	if err != nil {
		t.Fatalf("newSecretCipher: %v", err)
	}
	policy, agents := newPolicyStub(), newAgentsStub()
	t.Cleanup(func() { policy.server.Close(); agents.server.Close() })
	svc := NewService(r, mustRegistry(), cipher,
		policyclient.NewClient(policy.server.URL, func(context.Context) (string, error) { return "system-tok", nil }, silentLogger()),
		agentsclient.NewClient(agents.server.URL, silentLogger()),
		nil, &fakeMinter{token: "minted-token"}, NewAdmission(r, silentLogger()), brand.MustNew("keelgate"), silentLogger(), nil)
	return svc, agents
}

// The case of the issue itself, through the real dispatch on the real queue: the
// start of a fire meets a fault of the platform, and a message of the same alert
// arrives while it is being asked for. The fire goes back to the queue to be tried
// again, carrying both messages, and its delivery says why it waits. A routed
// trigger that follows its alerts puts its fire back through the same write.
func TestPostgres_AFireThatTookInAMessageIsHeldByTheRealDispatch(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	svc, agents := newServiceOnPostgres(t, r)
	tr := seedAlertTriggerOver(t, r, tenant, 4, AlertOverTell)
	fire := admitAlertNews(t, r, tr, "firing", "a")
	claimed := claimAlertMessage(t, r, fire)
	repeat := admitAlertNews(t, r, tr, "firing", "a")
	agents.statusOnce = http.StatusServiceUnavailable

	held, err := svc.DispatchPending(ctx, claimed)
	if !held || err != nil {
		t.Fatalf("dispatch = %v, %v, want the fire to wait for the fault to pass", held, err)
	}
	got := waitingFor(t, r, tr.ID, "a")
	if len(got) != 1 || got[0].deliveryID != repeat {
		t.Fatalf("waiting = %+v, want the one message of the alert, the repeat %s that took the fire's place", got, repeat)
	}
	news, ok := readAlertNews(claimAlertMessage(t, r, repeat).Fields)
	if !ok || len(news.Events) != 2 {
		t.Errorf("the fire carries %+v, want the news of both messages", news)
	}
	if d, err := r.GetDelivery(ctx, tenant, repeat); err != nil || !strings.HasPrefix(deref(d.Reason), waitingReasonPrefix) {
		t.Errorf("the repeat's reason = %q, %v, want it to say why the fire waits", deref(d.Reason), err)
	}
}
