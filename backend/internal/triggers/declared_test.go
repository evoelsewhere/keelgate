package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

func sourceItem(t *testing.T, uid, provider, secret string) declarative.Item {
	t.Helper()
	spec, err := json.Marshal(v1alpha1.TriggerSourceSpec{
		Provider: provider, Enabled: true,
		SigningSecretRef: v1alpha1.SecretKeyRef{Name: "github-webhook", Key: "secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return declarative.Item{TenantID: testTenant, Name: "github-org", UID: uid, Generation: 1, Spec: spec, Secret: []byte(secret)}
}

func triggerItem(t *testing.T, uid string, spec v1alpha1.TriggerSpec, refs map[string]string) declarative.Item {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	return declarative.Item{TenantID: testTenant, Name: "review-on-pr", UID: uid, Generation: 1, Spec: raw, Refs: refs, Repository: "github.com/acme/triggers"}
}

func webhookSpec(agent string) v1alpha1.TriggerSpec {
	return v1alpha1.TriggerSpec{
		Kind: KindWebhook, Source: "github-org", EventType: "pull_request", Agent: agent,
		PromptTemplate: "Review {{ payload.number }}", Enabled: true,
	}
}

func agentRefs(sourceID string) map[string]string {
	return map[string]string{
		declarative.RefAgent("code-reviewer"): "at-1",
		declarative.RefAgent("fixer"):         "at-2",
		declarative.RefSource("github-org"):   sourceID,
	}
}

func mustApply(t *testing.T, a declarative.Applier, item declarative.Item, want string) declarative.Result {
	t.Helper()
	res, err := a.Apply(context.Background(), item)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if res.Outcome != want {
		t.Fatalf("outcome = %s (%s), want %s", res.Outcome, res.Message, want)
	}
	return res
}

// projectedSource applies the TriggerSource the trigger tests name.
func projectedSource(t *testing.T, deps *testDeps, uid string) *WebhookSource {
	t.Helper()
	res := mustApply(t, deps.sources, sourceItem(t, uid, ProviderGitHub, " s3cret "), declarative.OutcomeProjected)
	src, err := deps.repo.GetSource(context.Background(), testTenant, res.ID)
	if err != nil {
		t.Fatalf("GetSource: %v", err)
	}
	return src
}

func TestSourceApply(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()

	src := projectedSource(t, deps, "uid-1")
	if src.Source != declarative.SourceDeclared || src.ResourceUID != "uid-1" || !src.Enabled {
		t.Errorf("stored = %+v", src)
	}
	if plain, err := deps.sources.cipher.decrypt(src.SecretCiphertext); err != nil || plain != "s3cret" {
		t.Errorf("secret = %q (%v), want the trimmed value", plain, err)
	}
	if src.GrantID == nil || deps.policy.created[*src.GrantID] != "trigger-source:"+src.ID {
		t.Errorf("source principal grant missing: %+v", deps.policy.created)
	}

	// An unchanged apply keeps the id and the secret date.
	again := mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderGitHub, "s3cret"), declarative.OutcomeProjected)
	got, _ := deps.repo.GetSource(ctx, testTenant, src.ID)
	if again.ID != src.ID || !got.SecretRotatedAt.Equal(*src.SecretRotatedAt) {
		t.Error("an unchanged apply rewrote the source")
	}

	// A new repository is stored under the same id.
	moved := sourceItem(t, "uid-1", ProviderGitHub, "s3cret")
	moved.Repository = "github.com/acme/triggers"
	mustApply(t, deps.sources, moved, declarative.OutcomeProjected)
	if got, _ = deps.repo.GetSource(ctx, testTenant, src.ID); got.Repository != "github.com/acme/triggers" {
		t.Errorf("repository = %q", got.Repository)
	}

	// The owning Integration is stored under the same id, and cleared when the next apply names none.
	owned := sourceItem(t, "uid-1", ProviderGitHub, "s3cret")
	owned.Integration = "github-example-org"
	mustApply(t, deps.sources, owned, declarative.OutcomeProjected)
	if got, _ = deps.repo.GetSource(ctx, testTenant, src.ID); got.Integration != "github-example-org" {
		t.Errorf("integration = %q", got.Integration)
	}
	mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderGitHub, "s3cret"), declarative.OutcomeProjected)
	if got, _ = deps.repo.GetSource(ctx, testTenant, src.ID); got.Integration != "" {
		t.Errorf("integration = %q after an apply with no owner", got.Integration)
	}

	// A new secret is stored and dated under the same id.
	mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderGitHub, "rotated"), declarative.OutcomeProjected)
	got, _ = deps.repo.GetSource(ctx, testTenant, src.ID)
	if plain, _ := deps.sources.cipher.decrypt(got.SecretCiphertext); plain != "rotated" || got.SecretRotatedAt.Equal(*src.SecretRotatedAt) {
		t.Errorf("after rotation secret = %q, rotated at %v", plain, got.SecretRotatedAt)
	}

	// A provider change recreates the source.
	recreated := mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderAlertmanager, "rotated"), declarative.OutcomeProjected)
	if recreated.ID == src.ID {
		t.Error("a provider change kept the id")
	}
	if _, err := deps.repo.GetSource(ctx, testTenant, src.ID); !errors.Is(err, ErrSourceNotFound) {
		t.Errorf("old source still stored: %v", err)
	}
}

func TestSourceApply_Outcomes(t *testing.T) {
	_, deps := newTestService(t)
	for name, item := range map[string]declarative.Item{
		"unknown provider": sourceItem(t, "uid-1", "nope", "s3cret"),
		"empty secret":     sourceItem(t, "uid-1", ProviderGitHub, "  "),
		"bad spec":         {TenantID: testTenant, Name: "x", Spec: json.RawMessage(`[`)},
	} {
		t.Run(name, func(t *testing.T) { mustApply(t, deps.sources, item, declarative.OutcomeInvalid) })
	}
	if _, err := deps.sources.CreateSource(context.Background(), testTenant, CreateSourceRequest{Name: "github-org", Provider: ProviderAlertmanager}); err != nil {
		t.Fatalf("API create: %v", err)
	}
	mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderGitHub, "s3cret"), declarative.OutcomeNameConflict)
}

func TestSourceDeleteAndList(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	src := projectedSource(t, deps, "uid-1")

	list, err := deps.sources.List(ctx, testTenant)
	if err != nil || !slices.Equal(list, []declarative.Declared{{Name: "github-org", UID: "uid-1"}}) {
		t.Errorf("List = %+v, %v", list, err)
	}
	if err := deps.sources.Delete(ctx, testTenant, "github-org"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := deps.repo.GetSource(ctx, testTenant, src.ID); !errors.Is(err, ErrSourceNotFound) {
		t.Errorf("source still stored: %v", err)
	}
	if !slices.Contains(deps.policy.deleted, *src.GrantID) {
		t.Error("source grant not revoked")
	}
	if err := deps.sources.Delete(ctx, testTenant, "github-org"); err != nil {
		t.Errorf("Delete of an absent source: %v", err)
	}
}

func TestTriggerApply_Webhook(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	src := projectedSource(t, deps, "uid-s")
	refs := agentRefs(src.ID)

	created := mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("code-reviewer"), refs), declarative.OutcomeProjected)
	row, _ := deps.repo.GetTrigger(ctx, testTenant, created.ID)
	if !created.Ready || row.Source != declarative.SourceDeclared || row.ResourceUID != "uid-t" || row.Repository != "github.com/acme/triggers" ||
		row.AgentTypeID != "at-1" || row.AgentSlug != "code-reviewer" || row.SourceID != src.ID {
		t.Fatalf("create = %+v, row = %+v", created, row)
	}
	if deps.policy.created[*row.GrantID] != src.PrincipalID || !slices.Equal(deps.policy.scopes[*row.GrantID], triggerRunScopes("code-reviewer")) {
		t.Errorf("grant = %s %v", deps.policy.created[*row.GrantID], deps.policy.scopes[*row.GrantID])
	}
	// No caller exists, so keelgate-agents is never asked about one.
	if reads := deps.agents.callerReadIDs(); len(reads) != 0 {
		t.Errorf("caller reads = %v, want none", reads)
	}

	// An unchanged apply writes nothing.
	mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("code-reviewer"), refs), declarative.OutcomeProjected)
	if after, _ := deps.repo.GetTrigger(ctx, testTenant, created.ID); !after.UpdatedAt.Equal(row.UpdatedAt) {
		t.Error("an unchanged apply rewrote the trigger")
	}

	// A new agent moves the binding in place and replaces the grant.
	mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("fixer"), refs), declarative.OutcomeProjected)
	moved, _ := deps.repo.GetTrigger(ctx, testTenant, created.ID)
	if moved.AgentTypeID != "at-2" || moved.AgentSlug != "fixer" || *moved.GrantID == *row.GrantID {
		t.Errorf("retarget = %+v", moved)
	}
	if !slices.Contains(deps.policy.deleted, *row.GrantID) {
		t.Error("the replaced grant was not revoked")
	}

	// A recreated source leaves the trigger sourceless until the next apply re-links it.
	if err := deps.sources.Delete(ctx, testTenant, "github-org"); err != nil {
		t.Fatalf("delete source: %v", err)
	}
	back := projectedSource(t, deps, "uid-s2")
	refs[declarative.RefSource("github-org")] = back.ID
	relinked := mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("fixer"), refs), declarative.OutcomeProjected)
	row, _ = deps.repo.GetTrigger(ctx, testTenant, created.ID)
	if relinked.ID != created.ID || row.SourceID != back.ID || !relinked.Ready || deps.policy.created[*row.GrantID] != back.PrincipalID {
		t.Errorf("relink = %+v, row = %+v", relinked, row)
	}

	// A new resource UID recreates the trigger.
	recreated := mustApply(t, deps.triggers, triggerItem(t, "uid-t2", webhookSpec("fixer"), refs), declarative.OutcomeProjected)
	if recreated.ID == created.ID {
		t.Error("a new UID kept the trigger id")
	}
}

func TestTriggerApply_ScheduledOwnsPrincipal(t *testing.T) {
	_, deps := newTestService(t)
	spec := v1alpha1.TriggerSpec{
		Kind: KindScheduled, Agent: "code-reviewer", PromptTemplate: "p", Enabled: true,
		Schedule: &v1alpha1.Schedule{CronExpression: "0 2 * * *", Timezone: "UTC"},
	}
	res := mustApply(t, deps.triggers, triggerItem(t, "uid-t", spec, agentRefs("")), declarative.OutcomeProjected)
	got, _ := deps.repo.GetTrigger(context.Background(), testTenant, res.ID)
	if got.PrincipalID != "trigger:"+got.ID || got.GrantIDSvc == nil || got.GrantID == nil {
		t.Errorf("owned trigger = %+v", got)
	}
}

func TestTriggerApply_Routed(t *testing.T) {
	_, deps := newTestService(t)
	src := projectedSource(t, deps, "uid-s")
	spec := webhookSpec("")
	spec.Routing = &v1alpha1.Routing{Candidates: []string{"code-reviewer", "fixer"}, Fallback: "fixer", Model: v1alpha1.ModelRef{Family: "liquid", Name: "d1"}}
	item := triggerItem(t, "uid-t", spec, agentRefs(src.ID))

	// A candidate whose run scopes are not registered yet is pending, not invalid.
	deps.policy.unknownScopes = map[string]bool{"agents:runs:fixer:read": true}
	mustApply(t, deps.triggers, item, declarative.OutcomePending)

	deps.policy.unknownScopes = nil
	res := mustApply(t, deps.triggers, item, declarative.OutcomeProjected)
	row, _ := deps.repo.GetTrigger(context.Background(), testTenant, res.ID)
	if row.Routing == nil || row.Routing.Model != "liquid/d1" || *row.Routing.FallbackAgentTypeID != "at-2" ||
		row.Routing.candidateSlugs["at-1"] != "code-reviewer" || row.Routing.candidateSlugs["at-2"] != "fixer" {
		t.Errorf("routing = %+v", row.Routing)
	}
}

// A declared trigger states its router kind, and several agents, on any kind.
func TestTriggerApply_ChatRouterWithSeveralAgents(t *testing.T) {
	_, deps := newTestService(t)
	src := projectedSource(t, deps, "uid-s")
	spec := webhookSpec("")
	spec.MaxParallel = new(int16(3))
	spec.Routing = &v1alpha1.Routing{
		Candidates: []string{"code-reviewer", "fixer"}, Model: v1alpha1.ModelRef{Family: "openai", Name: "mini"},
		Router: RouterChat, Multiple: true,
	}
	item := triggerItem(t, "uid-t", spec, agentRefs(src.ID))

	res := mustApply(t, deps.triggers, item, declarative.OutcomeProjected)
	row, _ := deps.repo.GetTrigger(context.Background(), testTenant, res.ID)
	if row.Routing == nil || row.Routing.Router != RouterChat || !row.Routing.Multiple || row.Routing.joins() {
		t.Fatalf("routing = %+v", row.Routing)
	}
}

func TestTriggerApply_Outcomes(t *testing.T) {
	_, deps := newTestService(t)
	src := projectedSource(t, deps, "uid-s")
	noEvent := webhookSpec("code-reviewer")
	noEvent.EventType = ""
	cases := map[string]struct {
		item declarative.Item
		want string
	}{
		"agent ref missing":  {triggerItem(t, "uid-t", webhookSpec("code-reviewer"), map[string]string{declarative.RefSource("github-org"): src.ID}), declarative.OutcomePending},
		"source ref missing": {triggerItem(t, "uid-t", webhookSpec("code-reviewer"), map[string]string{declarative.RefAgent("code-reviewer"): "at-1"}), declarative.OutcomePending},
		"invalid spec":       {triggerItem(t, "uid-t", noEvent, agentRefs(src.ID)), declarative.OutcomeInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { mustApply(t, deps.triggers, tc.item, tc.want) })
	}
	deps.repo.triggers["api"] = &Trigger{ID: "api", TenantID: testTenant, Name: "review-on-pr", Source: declarative.SourceAPI}
	mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("code-reviewer"), agentRefs(src.ID)), declarative.OutcomeNameConflict)
}

func TestTriggerDeleteAndList(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	src := projectedSource(t, deps, "uid-s")
	mustApply(t, deps.triggers, triggerItem(t, "uid-t", webhookSpec("code-reviewer"), agentRefs(src.ID)), declarative.OutcomeProjected)

	list, err := deps.triggers.List(ctx, testTenant)
	if err != nil || !slices.Equal(list, []declarative.Declared{{Name: "review-on-pr", UID: "uid-t"}}) {
		t.Errorf("List = %+v, %v", list, err)
	}
	if err := deps.triggers.Delete(ctx, testTenant, "review-on-pr"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if list, _ := deps.triggers.List(ctx, testTenant); len(list) != 0 {
		t.Errorf("List after delete = %+v", list)
	}
	if err := deps.triggers.Delete(ctx, testTenant, "review-on-pr"); err != nil {
		t.Errorf("Delete of an absent trigger: %v", err)
	}
}

func TestTriggerApply_EmptyMatchListRefused(t *testing.T) {
	_, deps := newTestService(t)
	src := projectedSource(t, deps, "uid-s")
	spec := webhookSpec("code-reviewer")
	spec.Match = map[string][]string{"repository.full_name": {}}
	res := mustApply(t, deps.triggers, triggerItem(t, "uid-t", spec, agentRefs(src.ID)), declarative.OutcomeInvalid)
	if !strings.Contains(res.Message, "repository.full_name") {
		t.Errorf("message = %q, want it to name the key", res.Message)
	}
	if len(deps.repo.triggers) != 0 {
		t.Errorf("a refused trigger was created: %v", deps.repo.triggers)
	}
}

const consoleSourceID = "0b6f2c1e-6a6f-4c38-9d0b-2f7a3c9e51d4"

func consoleSourceItem(t *testing.T, id, secret string) declarative.Item {
	t.Helper()
	item := sourceItem(t, declarative.ConsoleUID(id), ProviderGitHub, secret)
	item.ID = id
	return item
}

func TestSourceApply_TakesTheGivenID(t *testing.T) {
	_, deps := newTestService(t)

	res := mustApply(t, deps.sources, consoleSourceItem(t, consoleSourceID, "s3cret"), declarative.OutcomeProjected)

	if res.ID != consoleSourceID {
		t.Fatalf("id = %q, want %q", res.ID, consoleSourceID)
	}
	again := mustApply(t, deps.sources, consoleSourceItem(t, consoleSourceID, "s3cret"), declarative.OutcomeProjected)
	if again.ID != consoleSourceID {
		t.Errorf("the second apply gave id %q", again.ID)
	}
}

func TestSourceApply_AFileAndTheConsoleNeverReplaceEachOther(t *testing.T) {
	_, deps := newTestService(t)
	declared := projectedSource(t, deps, "uid-1")
	mustApply(t, deps.sources, consoleSourceItem(t, consoleSourceID, "s3cret"), declarative.OutcomeNameConflict)
	if _, err := deps.repo.GetSource(context.Background(), testTenant, declared.ID); err != nil {
		t.Fatalf("the declared source is gone: %v", err)
	}

	_, deps = newTestService(t)
	mustApply(t, deps.sources, consoleSourceItem(t, consoleSourceID, "s3cret"), declarative.OutcomeProjected)
	mustApply(t, deps.sources, sourceItem(t, "uid-1", ProviderGitHub, "s3cret"), declarative.OutcomeNameConflict)
	if _, err := deps.repo.GetSource(context.Background(), testTenant, consoleSourceID); err != nil {
		t.Fatalf("the console source is gone: %v", err)
	}
}

func TestSourceApply_AnIDAnotherSourceHolds(t *testing.T) {
	_, deps := newTestService(t)
	mustApply(t, deps.sources, consoleSourceItem(t, consoleSourceID, "s3cret"), declarative.OutcomeProjected)

	other := consoleSourceItem(t, consoleSourceID, "s3cret")
	other.Name = "another"
	mustApply(t, deps.sources, other, declarative.OutcomeNameConflict)

	bad := consoleSourceItem(t, "not-a-uuid", "s3cret")
	mustApply(t, deps.sources, bad, declarative.OutcomeInvalid)
}

// ── Triggers of an import from a repository ─────────────────────────────────

func importedTrigger(t *testing.T, spec v1alpha1.TriggerSpec, terms declarative.ImportTerms) declarative.Item {
	t.Helper()
	i := triggerItem(t, declarative.RepositoryUID("imp-1", declarative.KindTriggers, "review-on-pr"), spec,
		map[string]string{declarative.RefAgent("code-reviewer"): "at-1"})
	i.Import = &terms
	return i
}

func TestImportedTrigger(t *testing.T) {
	_, deps := newTestService(t)
	ctx := context.Background()
	owned := sourceItem(t, "uid-1", ProviderGitHub, "s3cret")
	owned.Integration = "github-example-org"
	mustApply(t, deps.sources, owned, declarative.OutcomeProjected)
	spec := webhookSpec("code-reviewer")
	spec.Source, spec.Integration = "", "github-example-org"
	terms := declarative.ImportTerms{Ceiling: []string{"triggers:write", "agents:runs:write"}, StartDisabled: true}

	res := mustApply(t, deps.triggers, importedTrigger(t, spec, terms), declarative.OutcomeProjected)
	stored := func() *Trigger {
		t.Helper()
		tr, err := deps.repo.GetTrigger(ctx, testTenant, res.ID)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	if tr := stored(); tr.Enabled || tr.SourceID == "" {
		t.Errorf("a new trigger = %+v, want it turned off and bound to the integration's source", tr)
	}

	// The console turns it on, changes nothing else, and a sync keeps that.
	if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, res.ID, nil, UpdateTriggerRequest{Enabled: new(true)}); err != nil {
		t.Fatalf("turn on: %v", err)
	}
	if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, res.ID, nil, UpdateTriggerRequest{Name: new("other")}); !errors.Is(err, declarative.ErrManagedByResource) {
		t.Errorf("a rename = %v, want ErrManagedByResource", err)
	}
	spec.PromptTemplate = "Look at {{ payload.number }}"
	mustApply(t, deps.triggers, importedTrigger(t, spec, terms), declarative.OutcomeProjected)
	if tr := stored(); !tr.Enabled || tr.PromptTemplate != spec.PromptTemplate {
		t.Errorf("after a sync = enabled %v, prompt %q", tr.Enabled, tr.PromptTemplate)
	}

	// The repository can turn it off as well. Turning it on stays with the console.
	spec.Enabled = false
	mustApply(t, deps.triggers, importedTrigger(t, spec, terms), declarative.OutcomeProjected)
	if stored().Enabled {
		t.Error("`enabled: false` in the repository left the trigger on")
	}
	spec.Enabled = true
	mustApply(t, deps.triggers, importedTrigger(t, spec, terms), declarative.OutcomeProjected)
	if stored().Enabled {
		t.Error("a sync turned the trigger on")
	}

	// A change of the kind makes a new trigger, which stays off when the person turned the old one off.
	if _, err := deps.triggers.UpdateTrigger(ctx, testTenant, res.ID, nil, UpdateTriggerRequest{Enabled: new(false)}); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	manual := v1alpha1.TriggerSpec{Kind: KindManual, Agent: "code-reviewer", PromptTemplate: "Review", Enabled: true}
	res = mustApply(t, deps.triggers, importedTrigger(t, manual, terms), declarative.OutcomeProjected)
	if tr := stored(); tr.Enabled || tr.Kind != KindManual {
		t.Errorf("after a change of the kind = enabled %v, kind %s", tr.Enabled, tr.Kind)
	}
	res = mustApply(t, deps.triggers, importedTrigger(t, spec, terms), declarative.OutcomeProjected)

	// keelgate apply does not take the name.
	mustApply(t, deps.triggers, triggerItem(t, "file-uid", webhookSpec("code-reviewer"), agentRefs(stored().SourceID)), declarative.OutcomeNameConflict)

	if err := deps.triggers.Release(ctx, testTenant, declarative.RepositoryUIDs("imp-1")); err != nil || stored().Source != declarative.SourceAPI {
		t.Errorf("release: %v, source %q", err, stored().Source)
	}
}

func TestImportedTriggerRefusals(t *testing.T) {
	_, deps := newTestService(t)
	projectedSource(t, deps, "uid-1")
	noRuns := declarative.ImportTerms{Ceiling: []string{"triggers:write"}}
	if res := mustApply(t, deps.triggers, importedTrigger(t, webhookSpec("code-reviewer"), noRuns), declarative.OutcomeInvalid); !strings.Contains(res.Message, "agents:runs:code-reviewer:write") {
		t.Errorf("message = %q, want the missing scope", res.Message)
	}
	spec := webhookSpec("code-reviewer")
	spec.Source, spec.Integration = "", "slack"
	if res := mustApply(t, deps.triggers, importedTrigger(t, spec, declarative.ImportTerms{Ceiling: []string{"triggers:write", "agents:runs:write"}}), declarative.OutcomeInvalid); !strings.Contains(res.Message, `"slack"`) {
		t.Errorf("message = %q, want the missing integration", res.Message)
	}
}

// A trigger that starts in another way would lose its history, so it is not taken over.
func TestImportedTriggerDoesNotReplaceAnotherKind(t *testing.T) {
	_, deps := newTestService(t)
	projectedSource(t, deps, "uid-1")
	old := &Trigger{ID: "t-old", TenantID: testTenant, Name: "review-on-pr", Kind: KindManual, TargetKind: TargetKindAgent, AgentTypeID: "at-1", Source: declarative.SourceAPI, Enabled: true}
	deps.repo.triggers[old.ID] = old
	terms := declarative.ImportTerms{Ceiling: []string{"triggers:write", "agents:runs:write"}, TakeOver: &declarative.TakeOver{ID: "t-old"}}
	mustApply(t, deps.triggers, importedTrigger(t, webhookSpec("code-reviewer"), terms), declarative.OutcomeInvalid)
	got, err := deps.repo.GetTrigger(context.Background(), testTenant, old.ID)
	if err != nil || got.Source != declarative.SourceAPI || got.Kind != KindManual {
		t.Errorf("the console's trigger = %+v, %v", got, err)
	}
	// Without a change nothing is written.
	delete(deps.repo.triggers, old.ID)
	res := mustApply(t, deps.triggers, importedTrigger(t, webhookSpec("code-reviewer"), terms), declarative.OutcomeProjected)
	stored := deps.repo.triggers[res.ID]
	stored.Imported = true // as a read from Postgres sets it
	before := stored.UpdatedAt
	mustApply(t, deps.triggers, importedTrigger(t, webhookSpec("code-reviewer"), terms), declarative.OutcomeProjected)
	if !deps.repo.triggers[res.ID].UpdatedAt.Equal(before) {
		t.Error("an unchanged trigger was written again")
	}
}

// A trigger of the console is taken over by its id: as it was when it went into the repository, and only by who may write it
// where it is. The others with its name stay.
func TestImportedTriggerTakesOver(t *testing.T) {
	uid := declarative.RepositoryUID("imp-1", declarative.KindTriggers, "review-on-pr")
	own := []string{"factories:imp-1:triggers:write", "agents:runs:write"}
	for name, tc := range map[string]struct {
		ceiling []string
		// change is what happens after the export.
		change func(*Trigger, *mockRepository)
		over   declarative.TakeOver
		want   declarative.TakeOverRefused
	}{
		"who writes every trigger":      {[]string{"triggers:write", "agents:runs:write"}, nil, declarative.TakeOver{ID: "t-1"}, ""},
		"one of the factory":            {own, nil, declarative.TakeOver{ID: "t-1"}, ""},
		"as it was exported":            {own, nil, declarative.TakeOver{ID: "t-1", State: "now"}, ""},
		"beside one with its name":      {own, func(tr *Trigger, r *mockRepository) { twin := *tr; twin.ID, r.triggers["t-2"] = "t-2", &twin }, declarative.TakeOver{ID: "t-1", State: "now"}, ""},
		"turned on after the export":    {own, func(tr *Trigger, _ *mockRepository) { tr.Enabled = true }, declarative.TakeOver{ID: "t-1", State: "now"}, ""},
		"changed after the export":      {own, func(tr *Trigger, _ *mockRepository) { tr.PromptTemplate = "Other" }, declarative.TakeOver{ID: "t-1", State: "now"}, declarative.TakeOverChanged},
		"deleted after the export":      {own, func(_ *Trigger, r *mockRepository) { delete(r.triggers, "t-1") }, declarative.TakeOver{ID: "t-1", State: "now"}, declarative.TakeOverGone},
		"made again after the export":   {own, func(tr *Trigger, r *mockRepository) { delete(r.triggers, "t-1"); tr.ID, r.triggers["t-3"] = "t-3", tr }, declarative.TakeOver{ID: "t-1", State: "now"}, declarative.TakeOverOther},
		"one of another factory":        {own, func(tr *Trigger, _ *mockRepository) { tr.AgentTypeID, tr.AgentSlug = "at-9", "theirs" }, declarative.TakeOver{ID: "t-1"}, declarative.TakeOverForeign},
		"one of two factories he holds": {append([]string{"triggers:agents:theirs:write"}, own...), func(tr *Trigger, _ *mockRepository) { tr.AgentTypeID, tr.AgentSlug = "at-9", "theirs" }, declarative.TakeOver{ID: "t-1"}, ""},
		"nobody knows which one":        {own, func(tr *Trigger, r *mockRepository) { twin := *tr; twin.ID, r.triggers["t-2"] = "t-2", &twin }, declarative.TakeOver{}, declarative.TakeOverTwins},
	} {
		t.Run(name, func(t *testing.T) {
			_, deps := newTestService(t)
			src := projectedSource(t, deps, "uid-1")
			tr := &Trigger{ID: "t-1", TenantID: testTenant, Name: "review-on-pr", Kind: KindWebhook, TargetKind: TargetKindAgent, SourceID: src.ID, AgentTypeID: "at-1", AgentSlug: "code-reviewer", EventType: "issues", PromptTemplate: "Old", Source: declarative.SourceAPI}
			admissionDefaults(tr)
			deps.repo.triggers[tr.ID] = tr
			if tc.over.State != "" {
				was, err := deps.triggers.Export(t.Context(), testTenant, tr.ID)
				if err != nil {
					t.Fatal(err)
				}
				tc.over.State = was.State
			}
			if tc.change != nil {
				tc.change(tr, deps.repo)
			}
			res, err := deps.triggers.Apply(t.Context(), importedTrigger(t, webhookSpec("code-reviewer"), declarative.ImportTerms{Ceiling: tc.ceiling, TakeOver: &tc.over, StartDisabled: true}))
			if err != nil {
				t.Fatal(err)
			}
			if tc.want != "" {
				if res != tc.want.Refused() {
					t.Errorf("result = %+v, want %q", res, tc.want)
				}
				for _, stored := range deps.repo.triggers {
					if stored.Source == declarative.SourceDeclared {
						t.Errorf("%s was taken over", stored.ID)
					}
				}
				return
			}
			stored := deps.repo.triggers["t-1"]
			if res.Outcome != declarative.OutcomeProjected || res.ID != "t-1" || stored.ResourceUID != uid || stored.PromptTemplate == "Old" {
				t.Errorf("result = %+v, trigger %+v", res, stored)
			}
			// The next sync finds it, whoever else has the name.
			if again := mustApply(t, deps.triggers, importedTrigger(t, webhookSpec("code-reviewer"), declarative.ImportTerms{Ceiling: tc.ceiling}), declarative.OutcomeProjected); again.ID != "t-1" {
				t.Errorf("the next sync = %+v", again)
			}
		})
	}
}

// A trigger that is off when it is exported stays off after the merge, and on once a person turned it on.
func TestImportedTriggerKeepsWhetherItIsOn(t *testing.T) {
	_, deps := newTestService(t)
	src := projectedSource(t, deps, "uid-1")
	tr := &Trigger{ID: "t-1", TenantID: testTenant, Name: "review-on-pr", Kind: KindWebhook, TargetKind: TargetKindAgent, SourceID: src.ID, AgentTypeID: "at-1", AgentSlug: "code-reviewer", EventType: "issues", PromptTemplate: "Old", Source: declarative.SourceAPI}
	admissionDefaults(tr)
	deps.repo.triggers[tr.ID] = tr
	out, err := deps.triggers.Export(t.Context(), testTenant, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	// What an import reads from the file of the export.
	file := map[string]any{}
	if err = json.Unmarshal(out.Spec, &file); err != nil {
		t.Fatal(err)
	}
	v1alpha1.ApplyDefaults(v1alpha1.KindTrigger, file)
	raw, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	sync := func(terms declarative.ImportTerms) bool {
		t.Helper()
		terms.Ceiling = []string{"triggers:write", "agents:runs:write"}
		item := importedTrigger(t, v1alpha1.TriggerSpec{}, terms)
		item.Spec = raw
		mustApply(t, deps.triggers, item, declarative.OutcomeProjected)
		return deps.repo.triggers["t-1"].Enabled
	}
	if sync(declarative.ImportTerms{TakeOver: &declarative.TakeOver{ID: "t-1", State: out.State}, StartDisabled: true}) || sync(declarative.ImportTerms{StartDisabled: true}) {
		t.Error("a trigger that was off is on after the merge")
	}
	if _, err = deps.triggers.UpdateTrigger(t.Context(), testTenant, "t-1", nil, UpdateTriggerRequest{Enabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	if !sync(declarative.ImportTerms{StartDisabled: true}) {
		t.Error("a sync turned off what a person turned on")
	}
}

func TestTriggerRequest_RunAgainOnLoss(t *testing.T) {
	spec := webhookSpec("reviewer")
	if got := triggerRequest("t", spec).RunAgainOnLoss; got != nil {
		t.Errorf("unset = %v, want it left to the default", *got)
	}
	spec.RunAgainOnLoss = new(true)
	if got := triggerRequest("t", spec).RunAgainOnLoss; got == nil || !*got {
		t.Error("a declared trigger's runAgainOnLoss is lost")
	}
}
