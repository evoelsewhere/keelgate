package triggers

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

// seedRoutedTrigger stores a routed webhook trigger over two candidates.
func seedRoutedTrigger(t *testing.T, r *postgresRepository, tenant, sourceID string) *Trigger {
	t.Helper()
	gid := "grant-" + uuid.NewString()
	tr := admissionDefaults(&Trigger{
		ID: uuid.NewString(), TenantID: tenant, Kind: KindWebhook, TargetKind: TargetKindRouted,
		SourceID: sourceID, Name: "routed", EventType: "issue_comment", PromptTemplate: "p",
		GrantID: &gid, Enabled: true,
		Routing: &RoutingConfig{
			Candidates: []string{"at-a", "at-b"}, Model: "liquid/d1", Confidence: ConfidenceStrict,
			FallbackAgentTypeID: new("at-b"), JoinRuns: new(true), JoinKey: "{{ issue.number }}",
			candidateSlugs: map[string]string{"at-a": "coder", "at-b": "reviewer"},
		},
	})
	if err := r.CreateTrigger(context.Background(), tr); err != nil {
		t.Fatalf("CreateTrigger: %v", err)
	}
	return tr
}

func seedRoutedDelivery(t *testing.T, r *postgresRepository, tenant, sourceID string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := r.InsertDelivery(context.Background(), &Delivery{
		ID: id, TenantID: tenant, SourceID: sourceID, Kind: KindWebhook, ProviderDeliveryID: id, Status: StatusVerified,
	}); err != nil {
		t.Fatalf("InsertDelivery: %v", err)
	}
	return id
}

func TestPostgres_RoutedTriggerRoundTrip(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)

	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil {
		t.Fatalf("GetTrigger: %v", err)
	}
	rt := got.Routing
	if got.TargetKind != TargetKindRouted || got.AgentTypeID != "" || rt == nil ||
		!slices.Equal(rt.Candidates, []string{"at-a", "at-b"}) || rt.candidateSlugs["at-b"] != "reviewer" ||
		rt.Model != "liquid/d1" || rt.Confidence != ConfidenceStrict || deref(rt.FallbackAgentTypeID) != "at-b" ||
		!rt.joins() || rt.JoinKey != "{{ issue.number }}" {
		t.Fatalf("round trip = %+v routing %+v", got, rt)
	}

	// A routed trigger lists under each of its candidates.
	listed, err := r.ListTriggers(ctx, tenant, "at-b")
	if err != nil || len(listed) != 1 || listed[0].Routing == nil {
		t.Fatalf("ListTriggers by candidate = %+v, %v", listed, err)
	}
	matchable, err := r.ListMatchableTriggersForSource(ctx, src.ID)
	if err != nil || len(matchable) != 1 || matchable[0].Routing.JoinKey == "" {
		t.Fatalf("matchable = %+v, %v; the join key must reach fan-out", matchable, err)
	}

	// An update replaces the candidates and the grant in one write.
	newGrant := "grant-" + uuid.NewString()
	got.GrantID = &newGrant
	got.Routing = &RoutingConfig{
		Candidates: []string{"at-c", "at-a"}, Model: "liquid/d1-ultra", Confidence: ConfidenceLoose, JoinRuns: new(false),
		candidateSlugs: map[string]string{"at-a": "coder", "at-c": "security"},
	}
	if err := r.UpdateTriggerGrant(ctx, got, false, tr.GrantID); err != nil {
		t.Fatalf("UpdateTriggerGrant: %v", err)
	}
	after, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if deref(after.GrantID) != newGrant || !slices.Equal(after.Routing.Candidates, []string{"at-a", "at-c"}) ||
		after.Routing.Model != "liquid/d1-ultra" || after.Routing.FallbackAgentTypeID != nil || after.Routing.joins() || after.Routing.JoinKey != "" {
		t.Errorf("after update = %+v routing %+v", after, after.Routing)
	}

	// The target switches to one agent and back, and leaves no routing rows behind.
	routing := after.Routing
	agentGrant := "grant-" + uuid.NewString()
	after.GrantID, after.TargetKind, after.AgentTypeID, after.AgentSlug, after.Routing = &agentGrant, TargetKindAgent, "at-b", "reviewer", nil
	if err := r.UpdateTriggerGrant(ctx, after, false, &newGrant); err != nil {
		t.Fatalf("switch to one agent: %v", err)
	}
	one, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if one.TargetKind != TargetKindAgent || one.AgentTypeID != "at-b" || one.AgentSlug != "reviewer" || one.Routing != nil {
		t.Errorf("one agent = %+v routing %+v", one, one.Routing)
	}
	if listed, err := r.ListTriggers(ctx, tenant, "at-c"); err != nil || len(listed) != 0 {
		t.Errorf("a former candidate still lists the trigger: %+v, %v", listed, err)
	}
	one.GrantID, one.TargetKind, one.AgentTypeID, one.AgentSlug, one.Routing = &newGrant, TargetKindRouted, "", "", routing
	if err := r.UpdateTriggerGrant(ctx, one, false, &agentGrant); err != nil {
		t.Fatalf("switch to routing: %v", err)
	}
	if back, _ := r.GetTrigger(ctx, tenant, tr.ID); back.TargetKind != TargetKindRouted || back.AgentTypeID != "" || !slices.Equal(back.Routing.Candidates, []string{"at-a", "at-c"}) {
		t.Errorf("routed again = %+v routing %+v", back, back.Routing)
	}
}

// The key-first lookup returns the newest decision of the same trigger with the
// key and a run, ignoring decisions without a run and keys of other triggers.
func TestPostgres_JoinKeyLookup(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	a := seedRoutedTrigger(t, r, tenant, src.ID)
	b := seedRoutedTrigger(t, r, tenant, src.ID)

	decide := func(tr *Trigger, key, runID, agentTypeID string, ageMinutes int) {
		t.Helper()
		d := &RoutingDecision{
			DeliveryID: seedRoutedDelivery(t, r, tenant, src.ID), TriggerID: tr.ID, TenantID: tenant,
			QuestionVersion: routingQuestionsVersion, Outcome: RouteOutcomeNewRun, JoinKey: &key,
			AgentTypeID: &agentTypeID,
		}
		if runID != "" {
			d.RunID = &runID
		} else {
			d.Outcome = RouteOutcomeNoRun
		}
		if _, err := r.InsertRoutingDecision(ctx, d); err != nil {
			t.Fatalf("InsertRoutingDecision: %v", err)
		}
		if _, err := r.pool.Exec(ctx, `UPDATE trigger_routing_decisions SET created_at = now() - make_interval(mins => $1) WHERE delivery_id = $2`,
			ageMinutes, d.DeliveryID); err != nil {
			t.Fatalf("age decision: %v", err)
		}
	}
	decide(a, "acme#7", "run-old", "at-a", 30)
	decide(a, "acme#7", "run-new", "at-b", 20)
	decide(a, "acme#7", "", "at-a", 10) // newest, but started nothing
	decide(b, "acme#7", "run-b", "at-a", 1)

	runID, agentTypeID, found, err := r.LatestJoinKeyRun(ctx, tenant, a.ID, "acme#7")
	if err != nil || !found || runID != "run-new" || agentTypeID != "at-b" {
		t.Errorf("lookup on a = %q %q %v %v, want run-new by at-b", runID, agentTypeID, found, err)
	}
	if runID, _, found, _ := r.LatestJoinKeyRun(ctx, tenant, b.ID, "acme#7"); !found || runID != "run-b" {
		t.Errorf("lookup on b = %q %v, want run-b", runID, found)
	}
	if _, _, found, err := r.LatestJoinKeyRun(ctx, tenant, a.ID, "acme#8"); found || err != nil {
		t.Errorf("unknown key found=%v err=%v", found, err)
	}
	if _, _, found, _ := r.LatestJoinKeyRun(ctx, "other-tenant", a.ID, "acme#7"); found {
		t.Error("lookup must be scoped to the tenant")
	}
}

// The decision is written once per delivery and trigger, and reads back on the
// delivery run row with its scores.
func TestPostgres_RoutingDecisionWrite(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)
	deliveryID := seedRoutedDelivery(t, r, tenant, src.ID)

	d := &RoutingDecision{
		DeliveryID: deliveryID, TriggerID: tr.ID, TenantID: tenant, QuestionVersion: routingQuestionsVersion,
		Outcome: RouteOutcomeJoinedRun, Model: new("liquid/d1"), JoinKey: new("acme#7"),
		AgentTypeID: new("at-b"), RunID: new("run-1"),
		Threshold: new(0.7), Probability: new(0.9137), Confidence: new(0.8),
		Scores: RoutingScores{Agents: map[string]float64{"at-a": 0.2, "at-b": 0.8}, Runs: map[string]float64{"run-1": 0.9137, "new": 0.0863}},
	}
	if _, err := r.InsertRoutingDecision(ctx, d); err != nil {
		t.Fatalf("InsertRoutingDecision: %v", err)
	}
	dup := *d
	dup.Outcome = RouteOutcomeNoRun
	if _, err := r.InsertRoutingDecision(ctx, &dup); err != nil {
		t.Fatalf("duplicate InsertRoutingDecision: %v", err)
	}
	noWork := RoutingDecision{
		DeliveryID: seedRoutedDelivery(t, r, tenant, src.ID), TriggerID: tr.ID, TenantID: tenant,
		QuestionVersion: routingQuestionsVersion, Outcome: RouteOutcomeNoWork,
	}
	if inserted, err := r.InsertRoutingDecision(ctx, &noWork); err != nil || !inserted {
		t.Fatalf("InsertRoutingDecision of no work = %v, %v", inserted, err)
	}
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: deliveryID, TriggerID: tr.ID,
		Status: RunStatusJoined, RunID: new("run-1"),
	}); err != nil {
		t.Fatalf("InsertDeliveryRun joined: %v", err)
	}

	runs, err := r.ListDeliveryRunsForDeliveries(ctx, tenant, []string{deliveryID})
	if err != nil || len(runs[deliveryID]) != 1 {
		t.Fatalf("ListDeliveryRunsForDeliveries = %+v, %v", runs, err)
	}
	got := runs[deliveryID][0].Routing
	if got == nil || got.Outcome != RouteOutcomeJoinedRun || deref(got.Model) != "liquid/d1" || deref(got.JoinKey) != "acme#7" ||
		deref(got.Probability) != 0.914 || deref(got.Threshold) != 0.7 || got.Scores.Agents["at-b"] != 0.8 || got.Scores.Runs["new"] != 0.0863 {
		t.Errorf("routing = %+v", got)
	}

	var version string
	if err := r.pool.QueryRow(ctx, `SELECT question_version FROM trigger_routing_decisions WHERE delivery_id = $1`, deliveryID).Scan(&version); err != nil || version != routingQuestionsVersion {
		t.Errorf("question_version = %q, %v", version, err)
	}

	// A joined delivery reads as dispatched.
	if err := r.DeriveDeliveryStatus(ctx, deliveryID); err != nil {
		t.Fatalf("DeriveDeliveryStatus: %v", err)
	}
	if del, _ := r.GetDelivery(ctx, tenant, deliveryID); del.Status != StatusDispatched {
		t.Errorf("joined delivery status = %s, want dispatched", del.Status)
	}

	// An unrouted delivery started nothing and reads as skipped.
	unrouted := seedRoutedDelivery(t, r, tenant, src.ID)
	if err := r.InsertDeliveryRun(ctx, &DeliveryRun{
		ID: uuid.NewString(), TenantID: tenant, DeliveryID: unrouted, TriggerID: tr.ID, Status: RunStatusUnrouted,
	}); err != nil {
		t.Fatalf("InsertDeliveryRun unrouted: %v", err)
	}
	_ = r.DeriveDeliveryStatus(ctx, unrouted)
	if del, _ := r.GetDelivery(ctx, tenant, unrouted); del.Status != StatusSkipped {
		t.Errorf("unrouted delivery status = %s, want skipped", del.Status)
	}
}

// The grant-guarded update lands only while the stored grant is the one the
// caller replaced.
func TestPostgres_UpdateTriggerGrantIsConditional(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)
	original := deref(tr.GrantID)

	winner, _ := r.GetTrigger(ctx, tenant, tr.ID)
	loser, _ := r.GetTrigger(ctx, tenant, tr.ID)

	winner.GrantID = new("grant-winner")
	if err := r.UpdateTriggerGrant(ctx, winner, false, &original); err != nil {
		t.Fatalf("first replacement: %v", err)
	}
	loser.GrantID = new("grant-loser")
	if err := r.UpdateTriggerGrant(ctx, loser, false, &original); !errors.Is(err, ErrTriggerConflict) {
		t.Fatalf("second replacement = %v, want ErrTriggerConflict", err)
	}
	if got, _ := r.GetTrigger(ctx, tenant, tr.ID); deref(got.GrantID) != "grant-winner" {
		t.Errorf("stored grant = %s, want grant-winner", deref(got.GrantID))
	}

	if err := r.DeleteTrigger(ctx, tenant, tr.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := r.UpdateTriggerGrant(ctx, loser, false, &original); !errors.Is(err, ErrTriggerNotFound) {
		t.Errorf("replacement on a deleted trigger = %v, want ErrTriggerNotFound", err)
	}
}

// An edit made from a read before a grant replacement is refused, so the
// replacement survives.
func TestPostgres_UpdateTriggerKeepsAConcurrentGrant(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)

	stale, _ := r.GetTrigger(ctx, tenant, tr.ID)
	swapped, _ := r.GetTrigger(ctx, tenant, tr.ID)
	swapped.GrantID = new("grant-swapped-in")
	if err := r.UpdateTriggerGrant(ctx, swapped, false, tr.GrantID); err != nil {
		t.Fatalf("UpdateTriggerGrant: %v", err)
	}
	stale.Name = "renamed"
	if err := r.UpdateTrigger(ctx, stale, false, false); !errors.Is(err, ErrTriggerConflict) {
		t.Fatalf("UpdateTrigger with a stale row = %v, want ErrTriggerConflict", err)
	}
	got, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if deref(got.GrantID) != "grant-swapped-in" || got.Name == "renamed" {
		t.Errorf("after the stale edit: grant %s, name %q", deref(got.GrantID), got.Name)
	}
}

// A rename made from a read before a routing change is refused, so it cannot
// revert the change.
func TestPostgres_UpdateTriggerKeepsAConcurrentRoute(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)

	stale, _ := r.GetTrigger(ctx, tenant, tr.ID)
	routed, _ := r.GetTrigger(ctx, tenant, tr.ID)
	routed.Routing = &RoutingConfig{
		Candidates: []string{"at-a", "at-c"}, Model: "liquid/d1", Confidence: ConfidenceLoose, JoinRuns: new(true),
		candidateSlugs: map[string]string{"at-a": "coder", "at-c": "security"},
	}
	if err := r.UpdateTrigger(ctx, routed, false, true); err != nil {
		t.Fatalf("UpdateTrigger routing: %v", err)
	}
	stale.Name = "renamed"
	if err := r.UpdateTrigger(ctx, stale, false, false); !errors.Is(err, ErrTriggerConflict) {
		t.Fatalf("UpdateTrigger rename with a stale row = %v, want ErrTriggerConflict", err)
	}
	got, _ := r.GetTrigger(ctx, tenant, tr.ID)
	if got.Name == "renamed" || got.Routing.Confidence != ConfidenceLoose ||
		!slices.Equal(got.Routing.Candidates, []string{"at-a", "at-c"}) {
		t.Errorf("after the stale rename: name %q routing %+v", got.Name, got.Routing)
	}
}

// A claimed fire that was not started is claimable again, at once or after a delay.
func TestPostgres_ReturnAlertPending(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, src.ID, "returned", 4)
	p := newPending(tenant, tr.ID)
	if err := r.EnqueuePending(ctx, p); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	for _, delay := range []time.Duration{0, time.Minute} {
		claimOwn(t, r, p.ID)
		if _, err := r.ReturnAlertPending(ctx, []PendingDelivery{*p}, delay); err != nil {
			t.Fatalf("ReturnAlertPending: %v", err)
		}
		var claimed, waits bool
		if err := r.pool.QueryRow(ctx, `SELECT claimed_at IS NOT NULL, COALESCE(dispatch_after > now(), false)
			FROM trigger_pending_deliveries WHERE id = $1`, p.ID).Scan(&claimed, &waits); err != nil {
			t.Fatalf("read returned row: %v", err)
		}
		if claimed || waits != (delay > 0) {
			t.Errorf("after a return with delay %s: claimed %v, waits %v", delay, claimed, waits)
		}
	}
}

// A held fire is back in the queue, not claimable until its delay passes, counts
// the hold, and its delivery says why it waits.
func TestPostgres_HoldPending(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedPendingTrigger(t, r, tenant, src.ID, "held-for-run", 4)
	p := newPending(tenant, tr.ID)
	p.DeliveryID = seedRoutedDelivery(t, r, tenant, src.ID)
	if err := r.EnqueuePending(ctx, p); err != nil {
		t.Fatalf("EnqueuePending: %v", err)
	}
	if _, err := r.HoldPending(ctx, *p, time.Minute, "waiting"); !errors.Is(err, ErrPendingNotClaimed) {
		t.Fatalf("hold of an unclaimed fire = %v, want ErrPendingNotClaimed", err)
	}

	claimed := claimOwn(t, r, p.ID)
	if claimed.HoldCount != 0 {
		t.Fatalf("hold count = %d, want 0", claimed.HoldCount)
	}
	if _, err := r.HoldPending(ctx, claimed, time.Minute, "waiting for run run-1 to start"); err != nil {
		t.Fatalf("HoldPending: %v", err)
	}
	var holdCount int16
	var claimedAt, dispatchAfter *time.Time
	if err := r.pool.QueryRow(ctx, `SELECT hold_count, claimed_at, dispatch_after FROM trigger_pending_deliveries WHERE id = $1`, p.ID).
		Scan(&holdCount, &claimedAt, &dispatchAfter); err != nil {
		t.Fatalf("read held row: %v", err)
	}
	if holdCount != 1 || claimedAt != nil || dispatchAfter == nil || time.Until(*dispatchAfter) < 50*time.Second {
		t.Errorf("held row: hold_count %d, claimed_at %v, dispatch_after %v", holdCount, claimedAt, dispatchAfter)
	}
	if del, _ := r.GetDelivery(ctx, tenant, p.DeliveryID); deref(del.Reason) != "waiting for run run-1 to start" {
		t.Errorf("delivery reason = %q", deref(del.Reason))
	}
	if err := r.ClearDeliveryReason(ctx, p.DeliveryID); err != nil {
		t.Fatalf("ClearDeliveryReason: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET dispatch_after = NULL WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("end the hold: %v", err)
	}
	// A wait for a platform fault uses up none of the holds, and its reason alone is cleared.
	retried := claimOwn(t, r, p.ID)
	if _, err := r.RetryAlertPending(ctx, retried, time.Minute, "a reason of another kind"); err != nil {
		t.Fatalf("RetryAlertPending: %v", err)
	}
	if err := r.pool.QueryRow(ctx, `SELECT hold_count FROM trigger_pending_deliveries WHERE id = $1 AND claimed_at IS NULL AND dispatch_after > now()`, p.ID).
		Scan(&holdCount); err != nil || holdCount != 1 {
		t.Errorf("retried row: hold_count %d (%v), want 1 and waiting", holdCount, err)
	}
	if err := r.ClearDeliveryReason(ctx, p.DeliveryID); err != nil {
		t.Fatalf("ClearDeliveryReason: %v", err)
	}
	if del, _ := r.GetDelivery(ctx, tenant, p.DeliveryID); deref(del.Reason) != "a reason of another kind" {
		t.Errorf("reason = %q, want it kept", deref(del.Reason))
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_deliveries SET reason = NULL WHERE id = $1`, p.DeliveryID); err != nil {
		t.Fatalf("clear the reason: %v", err)
	}
	if del, _ := r.GetDelivery(ctx, tenant, p.DeliveryID); del.Reason != nil {
		t.Errorf("cleared delivery reason = %q, want none", deref(del.Reason))
	}

	// Once the delay has passed it is claimable again and carries its count.
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET dispatch_after = now() - interval '1 second' WHERE id = $1`, p.ID); err != nil {
		t.Fatalf("expire hold: %v", err)
	}
	if again := claimOwn(t, r, p.ID); again.HoldCount != 1 {
		t.Errorf("reclaimed hold count = %d, want 1", again.HoldCount)
	}
}

// claimOwn claims pending rows until it finds pendingID, failing if it is not claimable.
func claimOwn(t *testing.T, r *postgresRepository, pendingID string) PendingDelivery {
	t.Helper()
	claimed, err := r.ClaimPending(context.Background(), 100)
	if err != nil {
		t.Fatalf("ClaimPending: %v", err)
	}
	for _, c := range claimed {
		if c.ID == pendingID {
			return c
		}
	}
	t.Fatalf("pending %s was not claimable", pendingID)
	return PendingDelivery{}
}

// A trigger stored before the routers upgrade reads as a decision router for one agent.
func TestPostgres_RouterColumnsDefaultForOldRows(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)
	// What an old writer left out.
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_route_candidates WHERE trigger_id = $1`, tr.ID); err != nil {
		t.Fatalf("clear candidates: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `DELETE FROM trigger_routes WHERE trigger_id = $1`, tr.ID); err != nil {
		t.Fatalf("clear route: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO trigger_routes (trigger_id, tenant_id, model, confidence) VALUES ($1, $2, 'liquid/d1', 'balanced')`,
		tr.ID, tenant); err != nil {
		t.Fatalf("old route: %v", err)
	}
	if _, err := r.pool.Exec(ctx, `INSERT INTO trigger_route_candidates (trigger_id, agent_type_id, agent_slug) VALUES ($1, 'at-a', 'coder')`, tr.ID); err != nil {
		t.Fatalf("old candidate: %v", err)
	}
	got, err := r.GetTrigger(ctx, tenant, tr.ID)
	if err != nil || got.Routing == nil || got.Routing.Router != RouterDecision || got.Routing.Multiple {
		t.Fatalf("trigger = %+v, %v", got, err)
	}
}

// The choice reads back as recorded, takes each result, and is written once.
func TestPostgres_RoutingDecisionResume(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)
	deliveryID := seedRoutedDelivery(t, r, tenant, src.ID)

	if got, err := r.GetRoutingDecision(ctx, deliveryID, tr.ID); got != nil || err != nil {
		t.Fatalf("before = %+v, %v", got, err)
	}
	d := &RoutingDecision{
		DeliveryID: deliveryID, TriggerID: tr.ID, TenantID: tenant, QuestionVersion: routingQuestionsVersion,
		Outcome: RouteOutcomeNewRun, Router: RouterChat, Preset: ConfidenceStrict,
		Candidates: []RoutePick{{AgentTypeID: "at-a", Chosen: true, Level: LevelHigh, Reason: "because"}, {AgentTypeID: "at-b"}},
	}
	for i, want := range []bool{true, false} {
		if inserted, err := r.InsertRoutingDecision(ctx, d); err != nil || inserted != want {
			t.Fatalf("insert #%d = %v, %v; want %v", i, inserted, err, want)
		}
	}
	d.Candidates[0].Status, d.Candidates[0].RunID, d.RunID = PickStarted, new("run-1"), new("run-1")
	if err := r.UpdateRoutingDecision(ctx, d); err != nil {
		t.Fatalf("UpdateRoutingDecision: %v", err)
	}
	got, err := r.GetRoutingDecision(ctx, deliveryID, tr.ID)
	if err != nil || got == nil || got.Router != RouterChat || got.Preset != ConfidenceStrict || len(got.Candidates) != 2 ||
		got.Candidates[0].Status != PickStarted || deref(got.Candidates[0].RunID) != "run-1" || got.Candidates[0].Reason != "because" {
		t.Fatalf("read back = %+v, %v", got, err)
	}
}

// A trigger that may start several agents is claimed only when 3 runs fit, and
// one delivery counts once in its stats however many runs it started.
func TestPostgres_SeveralAgentsWidthAndStats(t *testing.T) {
	r, tenant := testRepo(t)
	ctx := context.Background()
	src := seedSource(t, r, tenant)
	tr := seedRoutedTrigger(t, r, tenant, src.ID)
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_routes SET multiple_agents = true WHERE trigger_id = $1`, tr.ID); err != nil {
		t.Fatalf("multiple: %v", err)
	}
	enqueue := func(limit int) bool {
		t.Helper()
		ok, err := r.EnqueueWithinCeiling(ctx, &PendingDelivery{
			ID: uuid.NewString(), TenantID: tenant, TriggerID: tr.ID, DeliveryID: seedRoutedDelivery(t, r, tenant, src.ID),
		}, limit)
		if err != nil {
			t.Fatalf("EnqueueWithinCeiling: %v", err)
		}
		return ok
	}
	if enqueue(2) {
		t.Error("admitted with room for two of three")
	}
	if !enqueue(3) {
		t.Fatal("refused with room for three")
	}
	if enqueue(3) {
		t.Error("admitted beside a queued fire")
	}
	// Every waiting or claimed fire holds room for three.
	if !enqueue(6) {
		t.Fatal("refused with room for a second fire")
	}
	if enqueue(6) {
		t.Error("admitted a third fire beside two queued ones")
	}
	if _, err := r.pool.Exec(ctx, `UPDATE trigger_pending_deliveries SET claimed_at = now() WHERE trigger_id = $1`, tr.ID); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if enqueue(6) {
		t.Error("admitted a third fire beside two claimed ones")
	}

	deliveryID := seedRoutedDelivery(t, r, tenant, src.ID)
	for _, status := range []string{RunStatusDispatched, RunStatusDispatched, RunStatusFailed} {
		dr := &DeliveryRun{ID: uuid.NewString(), TenantID: tenant, DeliveryID: deliveryID, TriggerID: tr.ID, Status: status}
		if status == RunStatusDispatched {
			dr.RunID = new(uuid.NewString())
		}
		if err := r.InsertDeliveryRun(ctx, dr); err != nil {
			t.Fatalf("InsertDeliveryRun: %v", err)
		}
	}
	stats, _, err := r.TriggerStats(ctx, tenant, []string{tr.ID}, time.Now().Add(time.Minute), StatsWindow24h)
	if err != nil {
		t.Fatalf("TriggerStats: %v", err)
	}
	if got := stats[tr.ID]; got.Deliveries != 1 || got.Started != 1 || got.Failed != 0 {
		t.Errorf("stats = %+v, want one started delivery", got)
	}
}
