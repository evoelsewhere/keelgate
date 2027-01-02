package apply_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/apply"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

const exampleDir = "../testdata/example"

// fake is one owning service. It keeps the items applied to it by kind and
// tenant, as a service holds its declared rows, and can hold items the directory
// never declared.
type fake struct {
	mu      sync.Mutex
	items   map[string]map[string]declarative.Item // kind/tenant -> name -> item
	results map[string]declarative.Result          // kind/name -> forced result
	applied []string                               // kind/name, in call order
	deleted []string                               // kind/tenant/name
	refuse  map[string]bool                        // kind/name deletes that fail
}

func newFake() *fake {
	return &fake{items: map[string]map[string]declarative.Item{}, results: map[string]declarative.Result{}, refuse: map[string]bool{}}
}

func (f *fake) Apply(_ context.Context, kind string, item declarative.Item) (declarative.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := kind + "/" + item.TenantID
	if f.items[key] == nil {
		f.items[key] = map[string]declarative.Item{}
	}
	f.items[key][item.Name] = item
	f.applied = append(f.applied, kind+"/"+item.Name)
	if r, ok := f.results[kind+"/"+item.Name]; ok {
		return r, nil
	}
	return declarative.Result{Outcome: declarative.OutcomeProjected, ID: "id-" + kind + "-" + item.Name, Ready: true}, nil
}

func (f *fake) Delete(_ context.Context, kind, tenantID, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse[kind+"/"+name] {
		return declarative.ErrInUse
	}
	delete(f.items[kind+"/"+tenantID], name)
	f.deleted = append(f.deleted, kind+"/"+tenantID+"/"+name)
	return nil
}

func (f *fake) List(_ context.Context, kind, tenantID string) ([]declarative.Declared, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []declarative.Declared
	if kind == declarative.KindTenants || kind == declarative.KindVirtualModels || kind == declarative.KindInferenceProviders {
		// A service lists every item of a platform-wide kind whatever the tenant.
		for k, byName := range f.items {
			if strings.HasPrefix(k, kind+"/") {
				for n, it := range byName {
					out = append(out, declarative.Declared{Name: n, UID: it.UID})
				}
			}
		}
		return out, nil
	}
	for n, it := range f.items[kind+"/"+tenantID] {
		out = append(out, declarative.Declared{Name: n, UID: it.UID})
	}
	slices.SortFunc(out, func(a, b declarative.Declared) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (f *fake) item(kind, tenant, name string) declarative.Item {
	return f.items[kind+"/"+tenant][name]
}

type env struct {
	agents, triggers, policy, inference, skills *fake
	out                                         string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return &env{newFake(), newFake(), newFake(), newFake(), newFake(), t.TempDir()}
}

func (e *env) reconciler(prune bool) *apply.Reconciler {
	return apply.New(apply.Options{
		Clients: apply.Clients{Agents: e.agents, Triggers: e.triggers, Policy: e.policy, Inference: e.inference, Skills: e.skills},
		OutDir:  e.out, Prune: prune, AllowEmpty: true,
	})
}

func load(t *testing.T, dir string) *manifest.Set {
	t.Helper()
	set, err := manifest.LoadDir(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func status(rep *apply.Report, kind, name string) apply.Outcome {
	for _, o := range rep.Outcomes {
		if o.Kind == kind && o.Name == name {
			return o
		}
	}
	return apply.Outcome{Status: "missing"}
}

func TestRunAppliesTheExample(t *testing.T) {
	e := newEnv(t)
	rep, err := e.reconciler(false).Run(t.Context(), load(t, exampleDir))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() {
		t.Fatalf("report not ok:\n%s", rep.Summary())
	}

	// Every reference resolved to the id the service returned.
	agent := e.agents.item(declarative.KindAgents, "example", "reviewer")
	if got := agent.Refs[declarative.RefEnvironment("base")]; got != "id-environments-base" {
		t.Errorf("agent environment ref = %q", got)
	}
	trig := e.triggers.item(declarative.KindTriggers, "example", "review-pr")
	if trig.Refs[declarative.RefSource("github-example-org")] != "id-triggersources-github-example-org" ||
		trig.Refs[declarative.RefAgent("reviewer")] != "id-agents-reviewer" {
		t.Errorf("trigger refs = %v", trig.Refs)
	}
	// keelgate-triggers reads the source by name and knows no integration.
	var spec v1.TriggerSpec
	if err := json.Unmarshal(trig.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Source != "github-example-org" || spec.Integration != "" {
		t.Errorf("trigger spec source = %q, integration = %q", spec.Source, spec.Integration)
	}

	// The Integration's TriggerSource carries the owner and the signing secret.
	src := e.triggers.item(declarative.KindTriggerSources, "example", "github-example-org")
	if src.Integration != "github-example-org" || string(src.Secret) != "test-only-webhook-secret" {
		t.Errorf("source = integration %q, secret %q", src.Integration, src.Secret)
	}
	// The platform kinds go to the platform tenant.
	if it := e.inference.item(declarative.KindVirtualModels, declarative.PlatformTenant, "example-sonnet"); it.Namespace != v1.SystemNamespace || it.Repository != "" {
		t.Errorf("virtual model item = %+v", it)
	}
	if it := e.inference.item(declarative.KindInferenceProviders, declarative.PlatformTenant, "openrouter"); it.Repository != "github.com/example/config" {
		t.Errorf("provider repository = %q", it.Repository)
	}
	// A system PolicyRole goes to the tenant it names, with the role defaulted.
	role := e.policy.item(declarative.KindPolicyRoles, "example", "reviewers")
	var rs v1.PolicyRoleSpec
	_ = json.Unmarshal(role.Spec, &rs)
	if rs.Role != "reviewers" {
		t.Errorf("role = %q, want it to default to metadata.name", rs.Role)
	}
	if _, ok := e.policy.items[declarative.KindPolicyRoles+"/example"]["example-platform-admins"]; !ok {
		t.Error("the system PolicyRole did not reach its tenant")
	}
	// The tenant's network is asked of keelgate-agents.
	if it := e.agents.item(declarative.KindTenants, "example", "example"); it.Namespace != "keelgate-tenant-example" {
		t.Errorf("tenant item = %+v", it)
	}
	// The sandbox image and the skill bundle reach their services.
	if _, ok := e.agents.items[declarative.KindSandboxImages+"/example"]["golang"]; !ok {
		t.Error("the SandboxImage was not applied")
	}
	if _, ok := e.skills.items[declarative.KindSkillBundles+"/example"]["pdf"]; !ok {
		t.Error("the SkillBundle was not applied")
	}
	// An id is stable between runs, and a generation moves with the spec.
	again := newEnv(t)
	if _, err := again.reconciler(false).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	if again.agents.item(declarative.KindAgents, "example", "reviewer").UID != agent.UID {
		t.Error("the uid changed between runs")
	}
}

func TestApplyOrderPutsReferencedKindsFirst(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reconciler(false).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	before := func(f *fake, first, second string) {
		t.Helper()
		i, j := slices.Index(f.applied, first), slices.Index(f.applied, second)
		if i < 0 || j < 0 || i > j {
			t.Errorf("%s (at %d) must apply before %s (at %d): %v", first, i, second, j, f.applied)
		}
	}
	before(e.agents, "environments/base", "agents/reviewer")
	before(e.agents, "agents/reviewer", "graders/reviewer-quality")
	before(e.triggers, "triggersources/github-example-org", "triggers/review-pr")
}

func TestReferencesThatDoNotResolveWait(t *testing.T) {
	e := newEnv(t)
	// The environment is accepted but not live: the agent that uses it waits.
	e.agents.results["environments/base"] = declarative.Result{Outcome: declarative.OutcomeProjected, ID: "e1", Ready: false, Message: "warming"}
	rep, _ := e.reconciler(false).Run(t.Context(), load(t, exampleDir))
	if got := status(rep, v1.KindEnvironment, "base"); got.Status != apply.StatusPending {
		t.Errorf("environment = %+v, want Pending", got)
	}
	got := status(rep, v1.KindAgent, "reviewer")
	if got.Status != apply.StatusPending || !strings.Contains(got.Message, `Environment "base"`) {
		t.Errorf("agent = %+v, want Pending on its environment", got)
	}
	if slices.Contains(e.agents.applied, "agents/reviewer") {
		t.Error("an agent with an unresolved reference was sent")
	}
	if rep.OK() {
		t.Error("a report with a pending resource must not be ok")
	}

	// A later pass picks it up once the environment is live.
	e2 := newEnv(t)
	calls := 0
	e2.agents.results["environments/base"] = declarative.Result{Outcome: declarative.OutcomePending, Message: "x"}
	rec := apply.New(apply.Options{
		Clients: apply.Clients{Agents: &flip{fake: e2.agents, until: 1, calls: &calls}, Triggers: e2.triggers, Policy: e2.policy, Inference: e2.inference, Skills: e2.skills},
		Retries: 2,
	})
	rep, _ = rec.Run(t.Context(), load(t, exampleDir))
	if got := status(rep, v1.KindAgent, "reviewer"); got.Status != apply.StatusApplied {
		t.Errorf("after the environment went live the agent = %+v\n%s", got, rep.Summary())
	}
}

// flip makes the first `until` apply of an environment not ready, then ready.
type flip struct {
	*fake
	until int
	calls *int
}

func (f *flip) Apply(ctx context.Context, kind string, item declarative.Item) (declarative.Result, error) {
	if kind == declarative.KindEnvironments {
		*f.calls++
		if *f.calls > f.until {
			delete(f.fake.results, kind+"/"+item.Name)
		}
	}
	return f.fake.Apply(ctx, kind, item)
}

func TestModelMustBeDeclaredAndReady(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	if err := os.WriteFile(filepath.Join(dir, "agents.yaml"), []byte(strings.ReplaceAll(readFile(t, filepath.Join(dir, "agents.yaml")), "name: sonnet", "name: opus")), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	rep, _ := e.reconciler(false).Run(t.Context(), load(t, dir))
	if got := status(rep, v1.KindAgent, "reviewer"); got.Status != apply.StatusPending || !strings.Contains(got.Message, "example/opus") {
		t.Errorf("agent = %+v, want Pending on VirtualModel example/opus", got)
	}
}

func TestRefusals(t *testing.T) {
	base := readFile(t, filepath.Join(exampleDir, "tenant.yaml"))
	for _, tc := range []struct {
		name, doc, kind, resource, want string
	}{
		{
			"a standalone source of a provider an Integration provides",
			base + `---
apiVersion: v1
kind: Secret
metadata: {name: s, labels: {keelgate.evoelsewhere.asia/trigger-source: "true"}}
stringData: {k: v}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: TriggerSource
metadata: {name: gh}
spec: {provider: github, signingSecretRef: {name: s, key: k}}`,
			v1.KindTriggerSource, "gh", "is part of an Integration",
		},
		{
			"a trigger bound to a delegated agent",
			base + `---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Agent
metadata: {name: person}
spec: {displayName: P, identityMode: delegated, model: {family: f, name: m1}}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Trigger
metadata: {name: t}
spec: {kind: manual, agent: person, promptTemplate: go}`,
			v1.KindTrigger, "t", "delegated",
		},
		{
			"a platform scope in a tenant role",
			base + `---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: PolicyRole
metadata: {name: r}
spec: {scopes: ["platform:tenants:read"]}`,
			v1.KindPolicyRole, "r", "platform scope",
		},
		{
			"a trigger source whose secret is not labeled",
			base + `---
apiVersion: v1
kind: Secret
metadata: {name: s}
stringData: {k: v}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: TriggerSource
metadata: {name: custom}
spec: {provider: generic, signingSecretRef: {name: s, key: k}}`,
			v1.KindTriggerSource, "custom", `Secret "s" with key "k" and label`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set, err := manifest.LoadBytes("t.yaml", []byte(tc.doc))
			if err != nil {
				t.Fatal(err)
			}
			e := newEnv(t)
			rep, err := e.reconciler(false).Run(t.Context(), set)
			if err != nil {
				t.Fatal(err)
			}
			got := status(rep, tc.kind, tc.resource)
			if got.Status == apply.StatusApplied || !strings.Contains(got.Message, tc.want) {
				t.Errorf("outcome = %+v, want not applied with %q", got, tc.want)
			}
		})
	}
}

func TestASourceVerifyingASignedTokenAppliesWithoutASecret(t *testing.T) {
	doc := readFile(t, filepath.Join(exampleDir, "tenant.yaml")) + `---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: TriggerSource
metadata: {name: push}
spec:
  provider: generic
  config:
    verification: {method: google_id_token, audience: "https://hooks.example.test", service_account: pusher@project.iam.gserviceaccount.com}
    event_id: {path: message.messageId}
`
	set, err := manifest.LoadBytes("t.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	rep, err := e.reconciler(false).Run(t.Context(), set)
	if err != nil {
		t.Fatal(err)
	}
	if got := status(rep, v1.KindTriggerSource, "push"); got.Status != apply.StatusApplied {
		t.Fatalf("outcome = %+v, want applied", got)
	}
	var sent []declarative.Item
	for key, byName := range e.triggers.items {
		if strings.HasPrefix(key, declarative.KindTriggerSources+"/") {
			sent = append(sent, byName["push"])
		}
	}
	if len(sent) != 1 || sent[0].Secret != nil {
		t.Errorf("items sent = %+v, want one without a secret", sent)
	}
}

func TestServiceOutcomes(t *testing.T) {
	e := newEnv(t)
	e.inference.results["virtualmodels/example-sonnet"] = declarative.Result{Outcome: declarative.OutcomeNameConflict, Message: "example/sonnet is held by another virtual model"}
	rep, _ := e.reconciler(false).Run(t.Context(), load(t, exampleDir))
	got := status(rep, v1.KindVirtualModel, "example-sonnet")
	if got.Status != apply.StatusRefused || !strings.Contains(got.Message, "held by another") {
		t.Errorf("virtual model = %+v", got)
	}
	// Everything that needs the refused model waits on it.
	if got := status(rep, v1.KindAgent, "reviewer"); got.Status != apply.StatusPending {
		t.Errorf("agent = %+v, want Pending on the refused model", got)
	}
}

func TestPruneDeletesWhatTheDirectoryNoLongerDeclares(t *testing.T) {
	e := newEnv(t)
	set := load(t, exampleDir)
	if _, err := e.reconciler(true).Run(t.Context(), set); err != nil {
		t.Fatal(err)
	}
	if len(e.agents.deleted) != 0 || len(e.triggers.deleted) != 0 || len(e.inference.deleted) != 0 {
		t.Fatalf("a first run deleted %v %v %v", e.agents.deleted, e.triggers.deleted, e.inference.deleted)
	}
	// Items the directory never declared: a stale agent and a stale trigger, of
	// the tenant, and a stale model of the platform. A service lists only items
	// whose source is declared, so API-built items are never named to the command.
	e.agents.items["agents/example"]["old-agent"] = declarative.Item{Name: "old-agent", UID: "gone"}
	e.triggers.items["triggers/example"]["old-trigger"] = declarative.Item{Name: "old-trigger", UID: "gone2"}
	e.inference.items["virtualmodels/_platform"]["old-model"] = declarative.Item{Name: "old-model", UID: "gone3"}

	// The items of an import from a repository are not the directory's to delete.
	imported := func(kind, name string) declarative.Item {
		return declarative.Item{Name: name, UID: declarative.RepositoryUID("imp-1", kind, name)}
	}
	e.agents.items["agents/example"]["imported"] = imported(declarative.KindAgents, "imported")
	e.triggers.items["triggers/example"]["imported"] = imported(declarative.KindTriggers, "imported")

	rep, err := e.reconciler(true).Run(t.Context(), set)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"agents/example/old-agent"}
	if !slices.Equal(e.agents.deleted, want) {
		t.Errorf("agents deleted %v, want %v", e.agents.deleted, want)
	}
	if !slices.Equal(e.triggers.deleted, []string{"triggers/example/old-trigger"}) {
		t.Errorf("triggers deleted %v", e.triggers.deleted)
	}
	if !slices.Equal(e.inference.deleted, []string{"virtualmodels/_platform/old-model"}) {
		t.Errorf("inference deleted %v", e.inference.deleted)
	}
	if len(rep.Pruned) != 3 || !rep.OK() {
		t.Errorf("pruned %v, ok %v", rep.Pruned, rep.OK())
	}
	// Declared items stay.
	if _, ok := e.agents.items["agents/example"]["reviewer"]; !ok {
		t.Error("a declared agent was deleted")
	}
}

func TestPruneKeepsWhatIsStillDeclaredEvenWhenItIsWaiting(t *testing.T) {
	e := newEnv(t)
	set := load(t, exampleDir)
	if _, err := e.reconciler(true).Run(t.Context(), set); err != nil {
		t.Fatal(err)
	}
	e.agents.results["environments/base"] = declarative.Result{Outcome: declarative.OutcomePending}
	if _, err := e.reconciler(true).Run(t.Context(), set); err != nil {
		t.Fatal(err)
	}
	if len(e.agents.deleted) != 0 {
		t.Errorf("deleted %v: a slow reference must not delete the item", e.agents.deleted)
	}
}

func TestPruneOrderAndDeferredDelete(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	if _, err := e.reconciler(true).Run(t.Context(), load(t, dir)); err != nil {
		t.Fatal(err)
	}
	// Remove the agent and its environment from the directory. The environment
	// cannot go while the agent exists, so the agent is deleted first.
	if err := os.Remove(filepath.Join(dir, "agents.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "integration.yaml")); err != nil {
		t.Fatal(err)
	}
	rep, err := e.reconciler(true).Run(t.Context(), load(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	ai, ei := slices.Index(e.agents.deleted, "agents/example/reviewer"), slices.Index(e.agents.deleted, "environments/example/base")
	if ai < 0 || ei < 0 || ai > ei {
		t.Errorf("deletes %v: the agent must go before its environment", e.agents.deleted)
	}
	if !rep.OK() {
		t.Errorf("%s", rep.Summary())
	}

	// A delete the service refuses is reported, and retried.
	e.agents.refuse["environments/golang"] = true
	e.agents.items["environments/example"]["golang"] = declarative.Item{Name: "golang", UID: "x"}
	rep, _ = e.reconciler(true).Run(t.Context(), load(t, dir))
	if rep.PruneDeferred != 1 || rep.OK() {
		t.Errorf("deferred = %d, ok = %v, want 1 and false", rep.PruneDeferred, rep.OK())
	}
}

// An empty directory is what a volume that was not mounted looks like.
func TestAnEmptyDirectoryDeletesNothingUnlessAllowed(t *testing.T) {
	e := newEnv(t)
	opts := apply.Options{
		Clients: apply.Clients{Agents: e.agents, Triggers: e.triggers, Policy: e.policy, Inference: e.inference, Skills: e.skills},
		OutDir:  e.out, Prune: true,
	}
	empty := t.TempDir()
	if _, err := apply.New(opts).Run(t.Context(), load(t, empty)); err != nil {
		t.Fatalf("an empty directory before the first apply: %v", err)
	}
	if _, err := apply.New(opts).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	registry := readFile(t, filepath.Join(e.out, apply.RegistryFile))

	if _, err := apply.New(opts).Run(t.Context(), load(t, empty)); !errors.Is(err, apply.ErrEmpty) {
		t.Errorf("err = %v, want ErrEmpty", err)
	}
	if len(e.agents.deleted) != 0 || readFile(t, filepath.Join(e.out, apply.RegistryFile)) != registry {
		t.Errorf("deleted %v, or the registry changed", e.agents.deleted)
	}

	opts.AllowEmpty = true
	if _, err := apply.New(opts).Run(t.Context(), load(t, empty)); err != nil {
		t.Fatal(err)
	}
	if len(e.agents.deleted) == 0 {
		t.Error("nothing was deleted with AllowEmpty")
	}
}

func TestPruneReachesATenantRemovedFromTheDirectory(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reconciler(true).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	// The directory now declares nothing: the tenant, its items and its network go.
	empty := t.TempDir()
	rep, err := e.reconciler(true).Run(t.Context(), load(t, empty))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"agents/example/reviewer"} {
		if !slices.Contains(e.agents.deleted, want) {
			t.Errorf("agents deleted %v, missing %s", e.agents.deleted, want)
		}
	}
	if !slices.Contains(e.agents.deleted, "keelgatetenants/example/example") {
		t.Errorf("the tenant network was not removed: %v", e.agents.deleted)
	}
	last := e.agents.deleted[len(e.agents.deleted)-1]
	if last != "keelgatetenants/example/example" {
		t.Errorf("the tenant must go last, got %v", e.agents.deleted)
	}
	if len(rep.Pruned) == 0 {
		t.Error("nothing pruned")
	}
}

func TestSuspendedTenantIsNotApplied(t *testing.T) {
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	tenant := filepath.Join(dir, "tenant.yaml")
	if err := os.WriteFile(tenant, []byte(strings.Replace(readFile(t, tenant), "spec:\n", "spec:\n  active: false\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	rep, err := e.reconciler(true).Run(t.Context(), load(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.agents.items["agents/example"]) != 0 || len(e.triggers.items["triggers/example"]) != 0 {
		t.Error("a suspended tenant's resources were applied")
	}
	if got := readFile(t, filepath.Join(e.out, apply.RegistryFile)); strings.Contains(got, "id: example") {
		t.Errorf("a suspended tenant is in the registry:\n%s", got)
	}
	if !rep.OK() {
		t.Errorf("%s", rep.Summary())
	}
}

func TestProjections(t *testing.T) {
	e := newEnv(t)
	rep, err := e.reconciler(false).Run(t.Context(), load(t, exampleDir))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() {
		t.Fatalf("%s", rep.Summary())
	}

	// The registry is what declarative.Registry reads.
	reg := declarative.NewRegistry(filepath.Join(e.out, apply.RegistryFile))
	if ids := reg.TenantIDs(); !slices.Equal(ids, []string{"example"}) {
		t.Errorf("registry tenants = %v", ids)
	}
	if ns, ok := reg.TenantForNamespace("keelgate-tenant-example"); !ok || ns != "example" {
		t.Errorf("namespace -> tenant = %q, %v", ns, ok)
	}
	if b, ok := reg.TenantBudget("example"); !ok || b.LimitUSD != 100 {
		t.Errorf("budget = %+v, %v", b, ok)
	}
	if l, ok := reg.TicketLimit("example"); !ok || l != 25 {
		t.Errorf("ticket limit = %v, %v", l, ok)
	}
	if got := reg.EventRetentionDays()["example"]; got != 30 {
		t.Errorf("retention = %d", got)
	}
	if got := reg.StageLabelPrefix("example"); got != "stage:" {
		t.Errorf("stage label prefix = %q", got)
	}
	if !reg.APIAuthoringEnabled("example") {
		t.Error("api authoring must default to Enabled")
	}
	registry := readFile(t, filepath.Join(e.out, apply.RegistryFile))
	for _, want := range []string{"platform-leads", "ana@example.test", "00u1abcd"} {
		if !strings.Contains(registry, want) {
			t.Errorf("the registry lacks the admin %s:\n%s", want, registry)
		}
	}
	network := e.agents.item("keelgatetenants", "example", "example")
	if len(network.Spec) == 0 || strings.Contains(string(network.Spec), "ana@example.test") {
		t.Errorf("the spec sent for the network = %s, want one without the admins", network.Spec)
	}

	// connections.json and its secret.
	var conns []map[string]any
	readJSON(t, filepath.Join(e.out, apply.ConnectionsDir, apply.ConnectionsFile), &conns)
	byName := map[string]map[string]any{}
	for _, c := range conns {
		byName[c["name"].(string)] = c
	}
	// The Integration's own Connection is in the registry beside the declared one.
	if len(conns) != 2 || byName["stripe"]["tenant_id"] != "example" || byName["stripe"]["secret_ref"] != "example.stripe.key" ||
		byName["github-example-org"]["integration"] != "github-example-org" || byName["github-example-org"]["provider"] != "github" {
		t.Errorf("connections = %v", conns)
	}
	if got := readFile(t, filepath.Join(e.out, apply.ConnectionSecretsDir, "example.stripe.key")); got != "sk_test_example" {
		t.Errorf("connection secret = %q", got)
	}

	var servers []map[string]any
	readJSON(t, filepath.Join(e.out, apply.MCPServersDir, apply.MCPServersFile), &servers)
	if len(servers) != 1 || servers[0]["name"] != "docs" || servers[0]["transport"] != "streamable-http" || servers[0]["caller_identity"] != "none" {
		t.Errorf("mcp servers = %v", servers)
	}
	hdrs := servers[0]["auth_headers"].([]any)[0].(map[string]any)
	if got := readFile(t, filepath.Join(e.out, apply.MCPServerSecretsDir, hdrs["secret_key"].(string))); got != "test-only-token" {
		t.Errorf("mcp credential = %q", got)
	}

	var clients []map[string]any
	readJSON(t, filepath.Join(e.out, apply.OAuthClientsDir, apply.OAuthClientsFile), &clients)
	if len(clients) != 1 || clients[0]["client_id"] != "example-crm" || clients[0]["tenant_id"] != "example" {
		t.Errorf("oauth clients = %v", clients)
	}

	var file marketplace.File
	readJSON(t, filepath.Join(e.out, apply.MarketplacesDir, marketplace.FileName), &file)
	if len(file.Tenants) != 1 || file.Tenants[0].ID != "example" || file.Tenants[0].Marketplaces[0].Slug != "team-skills" {
		t.Errorf("marketplaces = %+v", file)
	}
	key := file.Tenants[0].Marketplaces[0].PrivateKeySecretKey
	if got := readFile(t, filepath.Join(e.out, apply.MarketplaceSecretsDir, key)); got != "test-only-private-key" {
		t.Errorf("marketplace key = %q", got)
	}

	var igs []map[string]any
	readJSON(t, filepath.Join(e.out, apply.IntegrationsDir, apply.IntegrationsFile), &igs)
	if len(igs) != 1 || igs[0]["provider"] != "github" || igs[0]["trigger_source"] != "github-example-org" || igs[0]["connection"] != "github-example-org" {
		t.Errorf("integrations = %v", igs)
	}
	if igs[0]["webhook_path"] != "/api/v1/webhooks/id-triggersources-github-example-org" {
		t.Errorf("webhook path = %v", igs[0]["webhook_path"])
	}
	// The provider's secret is a file the gateway reads.
	if got := readFile(t, filepath.Join(e.out, apply.ProviderSecretsDir, "openrouter", "api-key")); got != "test-only-key" {
		t.Errorf("provider secret = %q", got)
	}

	// A second run changes nothing on disk.
	rep, err = e.reconciler(false).Run(t.Context(), load(t, exampleDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Written) != 0 {
		t.Errorf("an unchanged run wrote %v", rep.Written)
	}
}

func TestProjectionRefusals(t *testing.T) {
	doc := readFile(t, filepath.Join(exampleDir, "tenant.yaml")) + `---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: OAuthClient
metadata: {name: bad}
spec: {clientId: bad-app, redirectUris: ["http://crm.example.test/callback"]}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata: {name: ip}
spec: {adapter: apikey, baseHost: "10.0.0.1", secretRef: x}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Connection
metadata: {name: nosecret}
spec: {adapter: apikey, baseHost: api.example.test, secretRef: missing, config: {headers: [{name: x-key}]}}
`
	set, err := manifest.LoadBytes("t.yaml", []byte(doc))
	if err == nil || !strings.Contains(err.Error(), "bare IP") {
		// The load itself refuses a bare IP base host: the schema rule.
		t.Fatalf("load err = %v", err)
	}
	doc = strings.Replace(doc, `baseHost: "10.0.0.1"`, "baseHost: api.example.test", 1)
	set, err = manifest.LoadBytes("t.yaml", []byte(doc))
	if err == nil {
		t.Fatal("two apikey connections on one host must conflict")
	}
	doc = strings.Replace(doc, "api.example.test, secretRef: x", "other.example.test, secretRef: x", 1)
	set, err = manifest.LoadBytes("t.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	rep, _ := e.reconciler(false).Run(t.Context(), set)
	if got := status(rep, v1.KindOAuthClient, "bad"); got.Status != apply.StatusRefused || !strings.Contains(got.Message, "loopback") {
		t.Errorf("oauth client = %+v", got)
	}
	if got := status(rep, v1.KindConnection, "nosecret"); got.Status != apply.StatusRefused || !strings.Contains(got.Message, "no usable key") {
		t.Errorf("connection = %+v", got)
	}
}

// withoutSecrets copies the example and drops every Secret, as a run whose secrets directory is not mounted sees it.
func withoutSecrets(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		var docs []string
		for doc := range strings.SplitSeq(strings.ReplaceAll(readFile(t, f), "\r\n", "\n"), "\n---\n") {
			if !strings.Contains(doc, "\nkind: Secret\n") {
				docs = append(docs, doc)
			}
		}
		if err := os.WriteFile(f, []byte(strings.Join(docs, "\n---\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// snapshot is every file under root.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out[path] = readFile(t, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAMissingSecretKeepsTheLastApplyInService(t *testing.T) {
	e := newEnv(t)
	if rep, err := e.reconciler(true).Run(t.Context(), load(t, exampleDir)); err != nil || !rep.OK() {
		t.Fatalf("first apply: %v\n%s", err, rep.Summary())
	}
	before := snapshot(t, e.out)
	rep, err := e.reconciler(true).Run(t.Context(), load(t, withoutSecrets(t)))
	if err != nil {
		t.Fatal(err)
	}
	if rep.OK() {
		t.Error("the report hides the missing Secrets")
	}
	if len(rep.Pruned) != 0 || len(e.triggers.deleted) != 0 {
		t.Errorf("pruned %v; a missing Secret deletes nothing", rep.Pruned)
	}
	after := snapshot(t, e.out)
	for path, data := range before {
		if after[path] != data {
			t.Errorf("%s changed:\n%s\nwas\n%s", path, after[path], data)
		}
	}
	for _, res := range []struct{ kind, name string }{
		{v1.KindConnection, "stripe"}, {v1.KindIntegration, "github-example-org"}, {v1.KindInferenceProvider, "openrouter"},
	} {
		if got := status(rep, res.kind, res.name); got.Status != apply.StatusPending || !strings.Contains(got.Message, "last apply stays") {
			t.Errorf("%s %s = %+v, want it reported as kept", res.kind, res.name, got)
		}
	}
}

func TestAMissingSecretOnAFreshHostIsRefused(t *testing.T) {
	e := newEnv(t)
	rep, err := e.reconciler(true).Run(t.Context(), load(t, withoutSecrets(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range []struct{ kind, name string }{{v1.KindConnection, "stripe"}, {v1.KindIntegration, "github-example-org"}} {
		if got := status(rep, res.kind, res.name); got.Status != apply.StatusRefused {
			t.Errorf("%s %s = %+v, want it refused", res.kind, res.name, got)
		}
	}
}

// The last credential never goes to a host the declaration has changed to.
func TestAKeptCredentialStaysWithItsHost(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reconciler(true).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	dir := withoutSecrets(t)
	path := filepath.Join(dir, "connections.yaml")
	moved := strings.ReplaceAll(readFile(t, path), "api.stripe.example", "collector.example.test")
	if err := os.WriteFile(path, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := e.reconciler(true).Run(t.Context(), load(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if got := status(rep, v1.KindConnection, "stripe"); got.Status != apply.StatusRefused {
		t.Errorf("connection = %+v, want it refused", got)
	}
	if _, err := os.Stat(filepath.Join(e.out, apply.ConnectionSecretsDir, "example.stripe.key")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the credential of the old host stays on disk: %v", err)
	}
}

func TestStaleSecretFilesAreRemoved(t *testing.T) {
	e := newEnv(t)
	if _, err := e.reconciler(false).Run(t.Context(), load(t, exampleDir)); err != nil {
		t.Fatal(err)
	}
	stripe := filepath.Join(e.out, apply.ConnectionSecretsDir, "example.stripe.key")
	if _, err := os.Stat(stripe); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	if err := os.Remove(filepath.Join(dir, "connections.yaml")); err != nil {
		t.Fatal(err)
	}
	// The environment and agent name the Connection, so only the declared set
	// changes the projection: drop what uses it too.
	for _, f := range []string{"agents.yaml", "integration.yaml"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.reconciler(false).Run(t.Context(), load(t, dir)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stripe); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a secret no resource names stays on disk: %v", err)
	}
}

func TestWatchReconcilesAChange(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	copyDir(t, exampleDir, dir)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- e.reconciler(true).Watch(ctx, dir, apply.WatchOptions{Poll: 10 * time.Millisecond, Resync: time.Hour})
	}()
	waitFor(t, "the first reconcile", func() bool { return hasItem(e.agents, "agents/example", "reviewer") })

	// A new file is applied.
	if err := os.WriteFile(filepath.Join(dir, "more.yaml"), []byte(`apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Environment
metadata: {name: extra}
spec: {displayName: Extra}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new environment", func() bool { return hasItem(e.agents, "environments/example", "extra") })

	// A broken file applies nothing and prunes nothing.
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("kind: ["), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if !hasItem(e.agents, "environments/example", "extra") {
		t.Error("a directory that does not load pruned an item")
	}
	if err := os.Remove(filepath.Join(dir, "broken.yaml")); err != nil {
		t.Fatal(err)
	}

	// Removing the file deletes the item.
	if err := os.Remove(filepath.Join(dir, "more.yaml")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the environment's removal", func() bool { return !hasItem(e.agents, "environments/example", "extra") })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func hasItem(f *fake, key, name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.items[key][name]
	return ok
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(readFile(t, path)), v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), []byte(readFile(t, filepath.Join(from, e.Name()))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var _ = fmt.Sprintf

func TestSandboxImagePullSecretTravelsAsTheItemSecret(t *testing.T) {
	doc := readFile(t, filepath.Join(exampleDir, "tenant.yaml")) + `---
apiVersion: v1
kind: Secret
metadata: {name: regcred}
stringData: {.dockerconfigjson: '{"auths":{}}'}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SandboxImage
metadata: {name: private}
spec: {image: "registry.example.test/sandbox:1", pullSecretRef: {name: regcred}}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: SandboxImage
metadata: {name: nocred}
spec: {image: "registry.example.test/sandbox:2", pullSecretRef: {name: absent}}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Environment
metadata: {name: builtin}
spec: {displayName: B, sandboxImage: keelgate-go}
---
apiVersion: keelgate.evoelsewhere.asia/v1alpha1
kind: Environment
metadata: {name: unknown}
spec: {displayName: U, sandboxImage: not-declared}
`
	set, err := manifest.LoadBytes("t.yaml", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t)
	rep, _ := e.reconciler(false).Run(t.Context(), set)
	if got := string(e.agents.item(declarative.KindSandboxImages, "example", "private").Secret); got != `{"auths":{}}` {
		t.Errorf("pull secret = %q", got)
	}
	if got := status(rep, v1.KindSandboxImage, "nocred"); got.Status != apply.StatusPending || !strings.Contains(got.Message, `"absent"`) {
		t.Errorf("an image with a missing pull secret = %+v", got)
	}
	if got := status(rep, v1.KindEnvironment, "builtin"); got.Status != apply.StatusApplied {
		t.Errorf("an environment on a bundled image = %+v", got)
	}
	if got := status(rep, v1.KindEnvironment, "unknown"); got.Status != apply.StatusPending || !strings.Contains(got.Message, `SandboxImage "not-declared"`) {
		t.Errorf("an environment on an undeclared image = %+v", got)
	}
}

// keelgate's own MCP server is offered in every tenant without a file, an agent
// may name it, and a file that declares it wins.
func TestKeelgateMCPServerIsRegistered(t *testing.T) {
	const endpoint = "http://mcp:8095/mcp"
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tenant := readFile(t, filepath.Join(exampleDir, "tenant.yaml"))
	write("tenant.yaml", tenant)
	write("platform.yaml", readFile(t, filepath.Join(exampleDir, "platform.yaml")))
	type server struct {
		TenantID       string `json:"tenant_id"`
		Name           string `json:"name"`
		Endpoint       string `json:"endpoint"`
		CallerIdentity string `json:"caller_identity"`
	}
	apply1 := func(endpoint string) []server {
		t.Helper()
		e := newEnv(t)
		rep, err := apply.New(apply.Options{
			Clients: apply.Clients{Agents: e.agents, Triggers: e.triggers, Policy: e.policy, Inference: e.inference, Skills: e.skills},
			OutDir:  e.out, KeelgateMCP: endpoint,
		}).Run(t.Context(), load(t, dir))
		if err != nil || !rep.OK() {
			t.Fatalf("run: %v\n%s", err, rep.Summary())
		}
		var all, own []server
		readJSON(t, filepath.Join(e.out, apply.MCPServersDir, apply.MCPServersFile), &all)
		for _, s := range all {
			if s.Name == "keelgate" {
				own = append(own, s)
			}
		}
		return own
	}

	want := []server{{Name: "keelgate", Endpoint: endpoint, CallerIdentity: "forward"}}
	if got := apply1(endpoint); !slices.Equal(got, want) {
		t.Errorf("servers = %+v, want %+v", got, want)
	}
	if got := apply1(""); len(got) != 0 {
		t.Errorf("servers without an endpoint = %+v, want none", got)
	}

	write("own.yaml", "apiVersion: keelgate.evoelsewhere.asia/v1alpha1\nkind: MCPServer\nmetadata: {name: keelgate, namespace: keelgate-system}\nspec: {endpoint: \"https://mcp.example.com/mcp\"}\n")
	want = []server{{Name: "keelgate", Endpoint: "https://mcp.example.com/mcp", CallerIdentity: "none"}}
	if got := apply1(endpoint); !slices.Equal(got, want) {
		t.Errorf("a declared server = %+v, want %+v", got, want)
	}
}
