// Package apply reconciles a directory of declarative resource files into the
// services that own them. It replaces the operator's controllers: it resolves
// the references between resources, calls each owning service's Applier
// endpoints as the SYSTEM principal config, deletes the items the directory no
// longer declares, and renders the files the services read for the kinds they
// do not own an Applier for.
package apply

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/manifest"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	siv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// Client is the part of clients/declared.Client the reconciler calls.
type Client interface {
	Apply(ctx context.Context, kind string, item declarative.Item) (declarative.Result, error)
	Delete(ctx context.Context, kind, tenantID, name string) error
	List(ctx context.Context, kind, tenantID string) ([]declarative.Declared, error)
}

// Clients holds one client per owning service.
type Clients struct {
	Agents, Triggers, Policy, Inference, Skills Client
}

// IntegrationRef names one declared integration, for the link sweep.
type IntegrationRef struct{ Name, UID string }

// Options configure a Reconciler.
type Options struct {
	Clients Clients
	// OutDir receives the files the services read. Empty renders none.
	OutDir string
	// Prune deletes the items the directory no longer declares.
	Prune bool
	// AllowEmpty applies a directory that declares nothing over one that did,
	// which removes every tenant.
	AllowEmpty bool
	// PlatformMCP maps an integration provider to the endpoint of the MCP
	// server keelgate runs for it. A provider without an entry uses the
	// endpoint its definition names.
	PlatformMCP map[string]string
	// KeelgateMCP is the endpoint of keelgate's own MCP server. The run registers
	// it as the global server "keelgate" unless the directory declares one of that
	// name. Empty registers none.
	KeelgateMCP string
	// Origin is "" for the resources of files and declarative.OriginConsole for
	// those created in the console, which Sync projects.
	Origin string
	// Box seals the credential files of a console run.
	Box *secretbox.Box
	// SweepLinks removes the account links of integrations the tenant no longer
	// declares, among those of Origin. Nil skips the sweep.
	SweepLinks func(ctx context.Context, tenantID string, keep []IntegrationRef) error
	// Retries is how many more passes a resource waiting for a reference or for
	// readiness gets after the first. RetryDelay separates the passes.
	Retries    int
	RetryDelay time.Duration
	Logger     logging.Logger
	// Out receives the report. Nil prints nothing.
	Out io.Writer
}

// ErrEmpty refuses a directory that declares nothing while tenants of an earlier
// apply are in service: a directory that was not mounted looks the same.
var ErrEmpty = errors.New("the directory declares nothing, and applying it would remove every tenant")

// Reconciler applies a manifest.Set.
type Reconciler struct {
	opts Options
}

// New returns a Reconciler.
func New(opts Options) *Reconciler {
	if opts.Logger == nil {
		opts.Logger = logging.NewLoggerWithOutput(io.Discard)
	}
	return &Reconciler{opts: opts}
}

// Status of one resource after a run.
const (
	StatusApplied = "Applied"
	// StatusPending is a resource whose references are not ready yet, or whose Secret is missing while the version of the
	// last apply stays in service.
	StatusPending = "Pending"
	// StatusRefused is a resource the config command or its service refused.
	StatusRefused = "Refused"
	StatusError   = "Error"
)

// Outcome is what happened to one resource.
type Outcome struct {
	Kind, Tenant, Name string
	Status             string
	Message            string
	ID                 string
}

// Report is the result of one run.
type Report struct {
	Outcomes []Outcome
	// Pruned lists the "kind tenant/name" of every item deleted.
	Pruned []string
	// PruneDeferred counts deletes a service refused for now, such as an
	// environment an agent still uses.
	PruneDeferred int
	// Written lists the projection files that changed.
	Written []string
	// Errors are failures that are not a resource's outcome.
	Errors []error
}

// OK reports whether every resource applied and nothing failed.
func (r *Report) OK() bool {
	if len(r.Errors) > 0 || r.PruneDeferred > 0 {
		return false
	}
	for _, o := range r.Outcomes {
		if o.Status != StatusApplied {
			return false
		}
	}
	return true
}

// Summary is one line per resource that did not apply, then the totals.
func (r *Report) Summary() string {
	var b strings.Builder
	counts := map[string]int{}
	for _, o := range r.Outcomes {
		counts[o.Status]++
		if o.Status != StatusApplied {
			fmt.Fprintf(&b, "%s %s %s/%s: %s\n", o.Status, o.Kind, o.Tenant, o.Name, o.Message)
		}
	}
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "Error: %v\n", e)
	}
	fmt.Fprintf(&b, "%d applied, %d pending, %d refused, %d errors; %d pruned", counts[StatusApplied], counts[StatusPending], counts[StatusRefused], counts[StatusError]+len(r.Errors), len(r.Pruned))
	if r.PruneDeferred > 0 {
		fmt.Fprintf(&b, ", %d deletes deferred", r.PruneDeferred)
	}
	return b.String()
}

// declared maps a manifest kind to the Applier kind and the service that owns it.
type declaredKind struct {
	name   string
	client func(Clients) Client
}

// tiers lists the kinds the Applier contract serves, in the order they apply:
// a kind comes after every kind it references. Prune walks it backwards.
var tiers = []struct {
	kind string
	declaredKind
}{
	{v1.KindInferenceProvider, declaredKind{declarative.KindInferenceProviders, func(c Clients) Client { return c.Inference }}},
	{v1.KindVirtualModel, declaredKind{declarative.KindVirtualModels, func(c Clients) Client { return c.Inference }}},
	{v1.KindSandboxImage, declaredKind{declarative.KindSandboxImages, func(c Clients) Client { return c.Agents }}},
	{v1.KindEnvironment, declaredKind{declarative.KindEnvironments, func(c Clients) Client { return c.Agents }}},
	{v1.KindAgent, declaredKind{declarative.KindAgents, func(c Clients) Client { return c.Agents }}},
	{v1.KindTriggerSource, declaredKind{declarative.KindTriggerSources, func(c Clients) Client { return c.Triggers }}},
	{v1.KindTrigger, declaredKind{declarative.KindTriggers, func(c Clients) Client { return c.Triggers }}},
	{v1.KindGrader, declaredKind{declarative.KindGraders, func(c Clients) Client { return c.Agents }}},
	{v1.KindSkillBundle, declaredKind{declarative.KindSkillBundles, func(c Clients) Client { return c.Skills }}},
	{v1.KindPolicyRole, declaredKind{declarative.KindPolicyRoles, func(c Clients) Client { return c.Policy }}},
}

// tenantKind is the Applier kind that creates a tenant's Docker network.
var tenantKind = declaredKind{declarative.KindTenants, func(c Clients) Client { return c.Agents }}

// job is one resource waiting to apply.
type job struct {
	res  *manifest.Resource
	kind declaredKind
	// tenantID is the tenant sent with the item.
	tenantID string
}

// state is what the run learned about each applied resource.
type state struct {
	id    string
	ready bool
}

// run holds the state of one reconcile.
type run struct {
	r      *Reconciler
	set    *manifest.Set
	igs    []*integration
	ids    map[manifest.Key]state
	report *Report
	// files is what the shared registry files held when the run started.
	files *snapshot
	// in is set for a console run.
	in consoleInput
}

// Run reconciles set. It never returns an error for a resource that did not
// apply: Report says so. An error means the run could not start or finish.
func (r *Reconciler) Run(ctx context.Context, set *manifest.Set) (*Report, error) {
	if r.opts.Origin == declarative.OriginConsole {
		return nil, errors.New("a console run goes through Sync")
	}
	unlock, err := r.lock(ctx)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return r.run(ctx, set, consoleInput{})
}

// run is one reconcile, with the lock held.
func (r *Reconciler) run(ctx context.Context, set *manifest.Set, in consoleInput) (*Report, error) {
	rn := &run{r: r, set: set, ids: map[manifest.Key]state{}, report: &Report{}, in: in}
	files, err := readSnapshot(r.opts.OutDir, r.opts.Origin)
	if err != nil {
		return rn.report, err
	}
	rn.files = files
	if rn.emptied() {
		return rn.report, ErrEmpty
	}
	rn.igs = r.expandIntegrations(set, rn)

	for _, p := range in.problems {
		rn.report.Outcomes = append(rn.report.Outcomes, Outcome{
			Kind: p.Resource.Kind, Tenant: p.Resource.TenantID, Name: p.Resource.Name, Status: StatusRefused, Message: p.Message,
		})
	}
	var removed []string
	// Tenants are declared in files, so a console run leaves them to `keelgate apply`.
	if !rn.console() {
		if removed, err = rn.projectTenants(ctx); err != nil {
			return rn.report, err
		}
		rn.applyTenants(ctx)
	}
	rn.applyAll(ctx, rn.jobs())
	// After the apply: an integration's registry entry names the webhook path
	// of the source the service has just created.
	rn.project()
	if r.opts.Prune {
		left := rn.prune(ctx, removed)
		if len(removed) > 0 {
			if err := rn.writeRemovedTenants(left); err != nil {
				rn.report.Errors = append(rn.report.Errors, err)
			}
		}
	}
	rn.sweepLinks(ctx)
	if r.opts.Out != nil {
		fmt.Fprintln(r.opts.Out, rn.report.Summary())
	}
	return rn.report, nil
}

// tenantActive reports whether the resource's tenant is active. Platform
// resources and Secrets are always applied.
func (r *Reconciler) tenantActive(set *manifest.Set, res *manifest.Resource) bool {
	if res.Tenant == declarative.PlatformTenant || res.Tenant == "" {
		return true
	}
	t := set.Get(manifest.Key{Kind: v1.KindKeelgateTenant, Name: res.Tenant})
	return t != nil && t.TenantSpec().IsActive()
}

// jobs lists the resources the Applier contract serves, in tier order.
func (rn *run) jobs() []job {
	var out []job
	for _, t := range tiers {
		resources := rn.set.OfKind(t.kind)
		if t.kind == v1.KindTriggerSource {
			for _, ig := range rn.igs {
				if ig.triggerSource != nil {
					resources = append(resources, ig.triggerSource)
				}
			}
		}
		for _, res := range resources {
			if !rn.r.tenantActive(rn.set, res) {
				continue
			}
			out = append(out, job{res: res, kind: t.declaredKind, tenantID: res.Tenant})
		}
	}
	return out
}

// applyAll applies jobs until each is applied or refused, or the retries run out.
func (rn *run) applyAll(ctx context.Context, jobs []job) {
	outcomes := map[manifest.Key]*Outcome{}
	pending := jobs
	for pass := 0; len(pending) > 0 && pass <= rn.r.opts.Retries; pass++ {
		if pass > 0 && rn.r.opts.RetryDelay > 0 {
			select {
			case <-ctx.Done():
				rn.report.Errors = append(rn.report.Errors, ctx.Err())
				pending = nil
				continue
			case <-time.After(rn.r.opts.RetryDelay):
			}
		}
		var next []job
		for _, j := range pending {
			o := rn.applyOne(ctx, j)
			outcomes[j.res.Key()] = o
			if o.Status == StatusPending {
				next = append(next, j)
			}
		}
		pending = next
	}
	for _, j := range jobs {
		rn.report.Outcomes = append(rn.report.Outcomes, *outcomes[j.res.Key()])
	}
}

// applyOne resolves a job's references and applies it.
func (rn *run) applyOne(ctx context.Context, j job) *Outcome {
	res := j.res
	o := &Outcome{Kind: res.Kind, Tenant: j.tenantID, Name: res.Name}
	p := rn.prepare(j)
	switch {
	case p.refusal != "":
		o.Status, o.Message = StatusRefused, p.refusal
		return o
	case len(p.missing) > 0:
		o.Status, o.Message = StatusPending, strings.Join(p.missing, ", ")+" not found or not ready."
		return o
	}
	spec, err := res.SpecJSON()
	if err != nil {
		o.Status, o.Message = StatusError, fmt.Sprintf("encode %s spec: %v", res.Kind, err)
		return o
	}
	if p.spec != nil {
		spec = p.spec
	}
	client := j.kind.client(rn.r.opts.Clients)
	if client == nil {
		o.Status, o.Message = StatusError, "no client for "+j.kind.name
		return o
	}
	result, err := client.Apply(ctx, j.kind.name, declarative.Item{
		ID: res.ID, TenantID: j.tenantID, Namespace: res.Namespace, Name: res.Name, UID: res.UID(),
		Generation: res.Generation(), Spec: spec, Repository: res.Repository(),
		Refs: p.refs, Secret: p.secret, Integration: res.Owner,
	})
	if err != nil {
		o.Status, o.Message = StatusError, fmt.Sprintf("apply %s %s/%s: %v", j.kind.name, res.Namespace, res.Name, err)
		return o
	}
	rn.ids[res.Key()] = state{id: result.ID, ready: result.Ready && result.Outcome == declarative.OutcomeProjected}
	o.ID, o.Message = result.ID, result.Message
	switch {
	case result.Outcome == declarative.OutcomeProjected && result.Ready:
		o.Status = StatusApplied
	case result.Outcome == declarative.OutcomeProjected || result.Outcome == declarative.OutcomePending:
		// Accepted, not live yet: a dependent waits for it.
		o.Status, o.Message = StatusPending, cmp.Or(result.Message, "The item is not live yet.")
	default:
		o.Status = StatusRefused
		o.Message = cmp.Or(result.Message, result.Outcome)
	}
	return o
}

// prepared is what the config command's own checks decide about a resource
// before its service sees it.
type prepared struct {
	// refusal is a reason the resource is not sent, and never will be as written.
	refusal string
	// missing lists unresolved references. The resource is sent once they resolve.
	missing []string
	refs    map[string]string
	secret  []byte
	// spec replaces the resource's own spec when set.
	spec []byte
}

func (p *prepared) miss(kind, name string) {
	p.missing = append(p.missing, fmt.Sprintf("%s %q", kind, name))
}

// ready returns the id of a ready applied resource.
func (rn *run) ready(kind, namespace, name string) (string, bool) {
	s := rn.ids[manifest.Key{Kind: kind, Namespace: namespace, Name: name}]
	return s.id, s.ready && s.id != ""
}

// declaredID resolves a reference to a ready declarative resource and records
// its id under key.
func (rn *run) declaredID(p *prepared, kind, key, namespace, name string) {
	id, ok := rn.ready(kind, namespace, name)
	if !ok {
		p.miss(kind, name)
		return
	}
	if p.refs == nil {
		p.refs = map[string]string{}
	}
	p.refs[key] = id
}

// model resolves a VirtualModel reference. A model must be declared and ready.
func (rn *run) model(p *prepared, ref v1.ModelRef) {
	for _, vm := range rn.set.OfKind(v1.KindVirtualModel) {
		spec := vm.Typed.(*v1.VirtualModel).Spec
		if spec.Family == ref.Family && spec.Name == ref.Name {
			if _, ok := rn.ready(v1.KindVirtualModel, vm.Namespace, vm.Name); ok {
				return
			}
			break
		}
	}
	p.miss("VirtualModel", ref.Family+"/"+ref.Name)
}

// present resolves a reference that only has to exist in one of namespaces.
func (rn *run) present(p *prepared, kind, name string, namespaces ...string) {
	for _, ns := range namespaces {
		if rn.has(kind, ns, name) {
			return
		}
	}
	p.miss(kind, name)
}

// has reports whether the set, or an Integration's children, declares the resource.
func (rn *run) has(kind, namespace, name string) bool {
	if rn.set.Get(manifest.Key{Kind: kind, Namespace: namespace, Name: name}) != nil {
		return true
	}
	if kind == v1.KindMCPServer && namespace == v1.SystemNamespace && name == keelgateMCPName && rn.r.opts.KeelgateMCP != "" {
		return true
	}
	for _, ig := range rn.igs {
		if ig.res.Namespace != namespace || ig.res.Name != name {
			continue
		}
		switch kind {
		case v1.KindConnection:
			return ig.connection != nil
		case v1.KindMCPServer:
			return ig.mcpServer != nil
		case v1.KindTriggerSource:
			return ig.triggerSource != nil
		}
	}
	return false
}

func (rn *run) connections(p *prepared, namespace string, connectors []v1.Connector) {
	for _, c := range connectors {
		rn.present(p, "Connection", c.Connection, namespace)
		// A Connection reference also accepts the Connection an Integration projects.
	}
}

// builtinSandboxImage reports whether keelgate ships an image of the name in
// every tenant: the base image and the bundled ones.
func builtinSandboxImage(name string) bool {
	if name == siv1.BaseName {
		return true
	}
	return slices.ContainsFunc(siv1.Bundled, func(b siv1.BundledImage) bool { return b.Name == name })
}

// prepare runs the checks of one kind.
func (rn *run) prepare(j job) prepared {
	res := j.res
	var p prepared
	switch t := res.Typed.(type) {
	case *v1.Environment:
		if img := t.Spec.SandboxImage; img != "" && !builtinSandboxImage(img) {
			rn.present(&p, "SandboxImage", img, res.Namespace)
		}
		rn.connections(&p, res.Namespace, t.Spec.Connectors)
	case *v1.Agent:
		rn.prepareAgent(&p, res, t)
	case *v1.TriggerSource:
		rn.prepareSource(&p, res, t)
	case *v1.Trigger:
		rn.prepareTrigger(&p, res, t)
	case *v1.Grader:
		rn.declaredID(&p, v1.KindAgent, declarative.RefAgent(t.Spec.Agent), res.Namespace, t.Spec.Agent)
		rn.model(&p, t.Spec.Model)
	case *v1.SkillBundle:
		rn.prepareSkillBundle(&p, res, t)
	case *v1.PolicyRole:
		p.refusal = rolePlatformScope(res, t)
		spec := t.Spec
		spec.Role = manifest.RoleName(t)
		p.spec = mustJSON(spec)
	case *siv1.SandboxImage:
		rn.prepareSandboxImage(&p, res, t)
	}
	return p
}

func (rn *run) prepareAgent(p *prepared, res *manifest.Resource, t *v1.Agent) {
	for _, e := range t.Spec.Environments {
		rn.declaredID(p, v1.KindEnvironment, declarative.RefEnvironment(e.Name), res.Namespace, e.Name)
	}
	rn.model(p, t.Spec.Model.ModelRef)
	rn.connections(p, res.Namespace, t.Spec.Connectors)
	for _, m := range t.Spec.MCPTools {
		// A global MCP server lives in the system namespace.
		rn.present(p, "MCPServer", m.Server, res.Namespace, v1.SystemNamespace)
	}
}

func (rn *run) prepareSkillBundle(p *prepared, res *manifest.Resource, t *v1.SkillBundle) {
	var checked []string
	for _, s := range t.Spec.Skills {
		if slices.Contains(checked, s.Marketplace) {
			continue
		}
		checked = append(checked, s.Marketplace)
		rn.present(p, "SkillMarketplace", s.Marketplace, res.Namespace)
	}
}

// prepareSandboxImage reads the image's pull credentials, which travel as the item's secret: the content of a docker
// config.json, which keelgate-agents reads the registry with.
func (rn *run) prepareSandboxImage(p *prepared, res *manifest.Resource, t *siv1.SandboxImage) {
	ref := t.Spec.PullSecretRef
	if ref == nil {
		return
	}
	data, _, ok := rn.set.SecretData(res.Namespace, ref.Name)
	if !ok || len(data[DockerConfigKey]) == 0 {
		p.missing = []string{fmt.Sprintf("Secret %q with key %q", ref.Name, DockerConfigKey)}
		return
	}
	p.secret = data[DockerConfigKey]
}

// rolePlatformScope refuses a platform scope on a tenant-namespace role.
func rolePlatformScope(res *manifest.Resource, t *v1.PolicyRole) string {
	if res.Namespace == v1.SystemNamespace {
		return ""
	}
	for _, s := range t.Spec.Scopes {
		if strings.HasPrefix(s, "platform:") {
			return fmt.Sprintf("Scope %q is a platform scope. Declare it in the %s namespace.", s, v1.SystemNamespace)
		}
	}
	return ""
}

func (rn *run) prepareSource(p *prepared, res *manifest.Resource, t *v1.TriggerSource) {
	if res.Owner == "" && providesSource(t.Spec.Provider) {
		p.refusal = fmt.Sprintf("A %s TriggerSource is part of an Integration. Declare an Integration with spec.provider %s.", t.Spec.Provider, t.Spec.Provider)
		return
	}
	if t.Spec.VerifiesSignedToken() {
		return
	}
	ref := t.Spec.SigningSecretRef
	data, labeled, ok := rn.set.SecretDataOf(res, ref.Name)
	// One message for every failure. A resource cannot probe which Secrets exist.
	if !ok || !labeled || len(data[ref.Key]) == 0 {
		p.missing = []string{fmt.Sprintf("Secret %q with key %q and label %s=true", ref.Name, ref.Key, manifest.SecretLabel)}
		return
	}
	p.secret = data[ref.Key]
}

func (rn *run) prepareTrigger(p *prepared, res *manifest.Resource, t *v1.Trigger) {
	for _, name := range triggerAgents(t) {
		if a := rn.set.Get(manifest.Key{Kind: v1.KindAgent, Namespace: res.Namespace, Name: name}); a != nil &&
			a.Typed.(*v1.Agent).Spec.IdentityMode == "delegated" {
			p.refusal = fmt.Sprintf("Agent %q is delegated. Delegated agents cannot be bound to triggers.", name)
			return
		}
	}
	spec := t.Spec
	switch {
	case spec.Integration != "":
		ig := rn.integrationNamed(res.Namespace, spec.Integration)
		if ig == nil || ig.triggerSource == nil {
			p.miss("Integration", spec.Integration)
		} else {
			rn.declaredID(p, v1.KindTriggerSource, declarative.RefSource(ig.triggerSource.Name), res.Namespace, ig.triggerSource.Name)
			// keelgate-triggers reads the source by name and knows no integration.
			spec.Source, spec.Integration = ig.triggerSource.Name, ""
		}
	case spec.Source != "":
		rn.declaredID(p, v1.KindTriggerSource, declarative.RefSource(spec.Source), res.Namespace, spec.Source)
	}
	for _, name := range triggerAgents(t) {
		rn.declaredID(p, v1.KindAgent, declarative.RefAgent(name), res.Namespace, name)
	}
	if rt := t.Spec.Routing; rt != nil {
		rn.model(p, rt.Model)
	}
	if len(p.missing) == 0 {
		p.spec = mustJSON(spec)
	}
}

func (rn *run) integrationNamed(namespace, name string) *integration {
	for _, ig := range rn.igs {
		if ig.res.Namespace == namespace && ig.res.Name == name && (ig.problem == "" || ig.last != nil) {
			return ig
		}
	}
	return nil
}

// triggerAgents lists every Agent a Trigger names, once each.
func triggerAgents(t *v1.Trigger) []string {
	var names []string
	if t.Spec.Agent != "" {
		names = append(names, t.Spec.Agent)
	}
	if rt := t.Spec.Routing; rt != nil {
		names = append(names, rt.Candidates...)
		if rt.Fallback != "" {
			names = append(names, rt.Fallback)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// DockerConfigKey is the Secret key that holds the registry credentials of a
// SandboxImage's pullSecretRef, in the format of a Docker config file.
const DockerConfigKey = manifest.DockerConfigKey
