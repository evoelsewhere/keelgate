package v1alpha1

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/effort"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/marketplace"
)

// ErrInvalid wraps every validation failure.
var ErrInvalid = errors.New("invalid resource")

var (
	dnsLabelRE     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	dns1035RE      = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)
	modelPartRE    = regexp.MustCompile(`^[a-z0-9_-]{1,255}$`)
	providerNameRE = regexp.MustCompile(`^[a-z]+:[a-z0-9][-a-z0-9_]*$`)
	passRateRE     = regexp.MustCompile(`^[0-9]{1,3}%$`)
	headerNameRE   = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
)

// reservedAgentNames are identity mode names and the tenant pool's name.
var reservedAgentNames = []string{"delegated", "autonomous", "session-manager-pool"}

// checker collects the problems of one resource.
type checker struct{ problems []string }

func (c *checker) addf(path, format string, args ...any) {
	c.problems = append(c.problems, path+": "+fmt.Sprintf(format, args...))
}

// ok reports whether cond holds. It records the problem when it does not.
func (c *checker) ok(cond bool, path, format string, args ...any) bool {
	if !cond {
		c.addf(path, format, args...)
	}
	return cond
}

func (c *checker) err() error {
	if len(c.problems) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrInvalid, strings.Join(c.problems, "; "))
}

func (c *checker) required(v, path string) { c.ok(v != "", path, "must not be empty") }

func (c *checker) label(name string, limit int) {
	c.ok(dnsLabelRE.MatchString(name) && len(name) <= limit, "metadata.name",
		"must be a DNS label of at most %d characters", limit)
}

func (c *checker) oneOf(v, path string, allowed ...string) {
	c.ok(slices.Contains(allowed, v), path, "must be one of %s", strings.Join(allowed, ", "))
}

func (c *checker) rangeInt(v int64, path string, lo, hi int64) {
	c.ok(v >= lo && v <= hi, path, "must be between %d and %d", lo, hi)
}

func (c *checker) items(vs []string, path string) {
	for i, v := range vs {
		c.ok(v != "", fmt.Sprintf("%s[%d]", path, i), "must not be empty")
	}
}

// unique records each key listed more than once.
func (c *checker) unique(keys []string, path string) {
	seen := map[string]bool{}
	for _, k := range keys {
		c.ok(!seen[k], path, "%q is listed twice", k)
		seen[k] = true
	}
}

func (c *checker) secretRef(r SecretKeyRef, path string) {
	c.required(r.Name, path+".name")
	c.required(r.Key, path+".key")
}

func (c *checker) model(m ModelRef, path string) {
	c.ok(modelPartRE.MatchString(m.Family), path+".family", "must match %s", modelPartRE)
	c.ok(modelPartRE.MatchString(m.Name), path+".name", "must match %s", modelPartRE)
}

func (c *checker) connectors(cs []Connector, path string) {
	var keys []string
	for i, cn := range cs {
		p := fmt.Sprintf("%s[%d]", path, i)
		c.required(cn.Connection, p+".connection")
		c.ok(len(cn.Actions) >= 1, p+".actions", "needs at least one action")
		c.items(cn.Actions, p+".actions")
		c.items(cn.Resources, p+".resources")
		keys = append(keys, cn.Connection)
	}
	c.unique(keys, path)
}

func (c *checker) cadence(v, path string) {
	if v != "" {
		c.oneOf(v, path, "weekly", "monthly")
	}
}

// ─── Declarative kinds ───────────────────────────────────────────────────────

// Validate checks the VirtualModel's fields.
func (r *VirtualModel) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.ok(modelPartRE.MatchString(s.Family), "spec.family", "must match %s", modelPartRE)
	c.ok(modelPartRE.MatchString(s.Name), "spec.name", "must match %s", modelPartRE)
	c.required(s.DisplayName, "spec.displayName")
	c.oneOf(s.Strategy, "spec.strategy", "priority", "weighted", "lowest_cost")
	for i, rt := range s.Routes {
		p := fmt.Sprintf("spec.routes[%d]", i)
		c.ok(providerNameRE.MatchString(rt.Provider), p+".provider", "must match %s", providerNameRE)
		c.required(rt.ModelID, p+".modelID")
		c.ok(rt.Priority >= 1, p+".priority", "must be at least 1")
		c.rangeInt(int64(rt.Weight), p+".weight", 0, 100)
	}
	return c.err()
}

// Validate checks the Environment's fields.
func (r *Environment) Validate() error {
	var c checker
	c.label(r.Name, 63)
	c.required(r.Spec.DisplayName, "spec.displayName")
	c.items(r.Spec.EgressHosts, "spec.egressHosts")
	c.connectors(r.Spec.Connectors, "spec.connectors")
	return c.err()
}

// Validate checks the Agent's fields.
func (r *Agent) Validate() error {
	var c checker
	c.ok(dns1035RE.MatchString(r.Name) && len(r.Name) <= 52, "metadata.name",
		"must be a DNS-1035 label of at most 52 characters")
	c.ok(!slices.Contains(reservedAgentNames, r.Name), "metadata.name",
		"must not be delegated, autonomous or session-manager-pool. They are identity mode names and the tenant pool's name")
	s := r.Spec
	c.required(s.DisplayName, "spec.displayName")
	c.oneOf(s.Framework, "spec.framework", harnesses.IDs()...)
	c.oneOf(s.IdentityMode, "spec.identityMode", "autonomous", "delegated")
	c.model(s.Model.ModelRef, "spec.model")
	if v := s.Model.ReasoningEffort; v != "" {
		c.ok(effort.Valid(effort.Level(v)), "spec.model.reasoningEffort", "must be one of %v", effort.Levels())
	}
	if v := s.Model.RunChoice; v != "" {
		c.oneOf(v, "spec.model.runChoice", "allowed", "fixed")
	}
	var envs []string
	for i, e := range s.Environments {
		c.required(e.Name, fmt.Sprintf("spec.environments[%d].name", i))
		envs = append(envs, e.Name)
	}
	c.unique(envs, "spec.environments")
	c.ok(len(s.Bundles) <= MaxAgentBundles, "spec.bundles", "holds at most %d bundles", MaxAgentBundles)
	for i, b := range s.Bundles {
		c.ok(len(b) <= 63, fmt.Sprintf("spec.bundles[%d]", i), "must be at most 63 characters")
	}
	c.unique(s.Bundles, "spec.bundles")
	if s.Connectivity.Mode != "" {
		c.oneOf(s.Connectivity.Mode, "spec.connectivity.mode", "none", "whitelist", "open")
	}
	c.items(s.Connectivity.Hosts, "spec.connectivity.hosts")
	c.connectors(s.Connectors, "spec.connectors")
	var servers []string
	for i, m := range s.MCPTools {
		p := fmt.Sprintf("spec.mcpTools[%d]", i)
		c.required(m.Server, p+".server")
		c.ok(len(m.Tools) >= 1, p+".tools", "needs at least one tool")
		c.items(m.Tools, p+".tools")
		servers = append(servers, m.Server)
	}
	c.unique(servers, "spec.mcpTools")
	c.items(s.Scopes, "spec.scopes")
	if g := s.Guardrails; g != nil {
		for name, v := range map[string]*int32{"repeatedCallWarn": g.RepeatedCallWarn, "repeatedCallPause": g.RepeatedCallPause,
			"waitRearmWarn": g.WaitRearmWarn, "waitRearmPause": g.WaitRearmPause} {
			c.ok(v == nil || *v >= 1, "spec.guardrails."+name, "must be at least 1")
		}
	}
	if b := s.Budget; b != nil {
		c.ok(b.LimitUSD >= 0, "spec.budget.limitUSD", "must not be negative")
		c.ok(b.PerRunLimitUSD >= 0, "spec.budget.perRunLimitUSD", "must not be negative")
		c.cadence(b.ResetCadence, "spec.budget.resetCadence")
	}
	c.ok(s.MaxConcurrentRuns >= 0, "spec.maxConcurrentRuns", "must be at least 1 when set")
	c.ok(s.IdleTimeoutSecs >= 0 && s.IdleTimeoutSecs <= 86400, "spec.idleTimeoutSecs", "must be between 1 and 86400 when set")
	return c.err()
}

// Validate checks the TriggerSource's fields.
func (r *TriggerSource) Validate() error {
	var c checker
	c.label(r.Name, 63)
	c.required(r.Spec.Provider, "spec.provider")
	if r.Spec.VerifiesSignedToken() {
		c.ok(r.Spec.SigningSecretRef == SecretKeyRef{}, "spec.signingSecretRef",
			"must not be set with %s, which has no secret", integrations.VerificationGoogleIDToken)
	} else {
		c.secretRef(r.Spec.SigningSecretRef, "spec.signingSecretRef")
	}
	return c.err()
}

// Validate checks the Trigger's fields and the rules between them.
func (r *Trigger) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.oneOf(s.Kind, "spec.kind", "webhook", "scheduled", "manual", "event")
	if s.Message == nil {
		c.required(s.PromptTemplate, "spec.promptTemplate")
	} else {
		c.required(s.Message.Slack.Integration, "spec.message.slack.integration")
		c.required(s.Message.Slack.Channel, "spec.message.slack.channel")
	}
	c.triggerLimits(s)
	if rt := s.Routing; rt != nil {
		c.rangeInt(int64(len(rt.Candidates)), "spec.routing.candidates", 1, 20)
		c.items(rt.Candidates, "spec.routing.candidates")
		c.model(rt.Model, "spec.routing.model")
		if rt.Router != "" {
			c.oneOf(rt.Router, "spec.routing.router", "decision", "chat")
		}
		if rt.Confidence != "" {
			c.oneOf(rt.Confidence, "spec.routing.confidence", "strict", "balanced", "loose")
		}
		c.ok(len(rt.JoinKey) <= 256, "spec.routing.joinKey", "must be at most 256 characters")
	}
	if sc := s.Schedule; sc != nil {
		c.required(sc.CronExpression, "spec.schedule.cronExpression")
	}
	if m := s.Manual; m != nil {
		var names []string
		for i, in := range m.Inputs {
			p := fmt.Sprintf("spec.manual.inputs[%d]", i)
			c.required(in.Name, p+".name")
			c.oneOf(in.Type, p+".type", "text", "number", "boolean", "choice")
			names = append(names, in.Name)
		}
		c.unique(names, "spec.manual.inputs")
	}
	c.triggerKind(s)
	return c.err()
}

// triggerLimits checks how many runs a trigger starts, how long they may take and how deliveries wait.
func (c *checker) triggerLimits(s TriggerSpec) {
	if s.MaxParallel != nil {
		c.rangeInt(int64(*s.MaxParallel), "spec.maxParallel", 1, 16)
	}
	if s.Overflow != nil {
		c.oneOf(*s.Overflow, "spec.overflow", "wait", "replace", "refuse")
	}
	if s.MaxQueueDepth != nil {
		c.rangeInt(int64(*s.MaxQueueDepth), "spec.maxQueueDepth", 1, 500)
	}
	if s.TimeoutSeconds != nil {
		c.rangeInt(int64(*s.TimeoutSeconds), "spec.timeoutSeconds", 5, 600)
	}
	if s.IdleTimeoutSecs != nil {
		c.rangeInt(int64(*s.IdleTimeoutSecs), "spec.idleTimeoutSecs", 1, 86400)
	}
	if co := s.Coalesce; co != nil {
		c.required(co.Key, "spec.coalesce.key")
		c.rangeInt(int64(co.WindowSeconds), "spec.coalesce.windowSeconds", 1, 300)
	}
}

// triggerKind checks which fields a trigger of its kind needs and may set.
func (c *checker) triggerKind(s TriggerSpec) {
	targets := 0
	for _, set := range []bool{s.Agent != "", s.Routing != nil, s.Message != nil} {
		if set {
			targets++
		}
	}
	c.ok(targets == 1, "spec", "set exactly one of agent, routing and message")
	c.ok(s.Message == nil || s.Kind == "webhook" || s.Kind == "event", "spec", "message applies to webhook and event triggers only")
	c.ok(s.Kind != "scheduled" || s.Schedule != nil, "spec", "a scheduled trigger needs schedule")
	c.ok(s.Kind == "scheduled" || s.Schedule == nil, "spec", "schedule applies to scheduled triggers only")
	c.ok(s.Kind == "manual" || s.Manual == nil, "spec", "manual applies to manual triggers only")
	c.ok(s.Kind == "event" || s.IgnoreOwnRuns == nil, "spec", "ignoreOwnRuns applies to event triggers only")
	if s.AlertOver != "" {
		c.oneOf(s.AlertOver, "spec.alertOver", "tell", "cancel", "ignore")
		c.ok(s.Kind == "webhook" && s.EventType == "alert.firing", "spec.alertOver", "applies to webhook triggers on alert.firing only")
	}
	c.triggerDelivery(s)
}

// triggerDelivery checks the fields that describe the events a webhook or event trigger takes.
func (c *checker) triggerDelivery(s TriggerSpec) {
	webhook, event := s.Kind == "webhook", s.Kind == "event"
	hasSource, hasIntegration, hasEventType := s.Source != "", s.Integration != "", s.EventType != ""
	webhookOnly := hasSource || hasIntegration || s.SenderRestriction != nil
	deliveryOnly := hasEventType || s.Match != nil || s.MatchContains != nil || s.Coalesce != nil
	c.ok(!webhook || ((hasSource || hasIntegration) && hasEventType), "spec",
		"a webhook trigger needs eventType and one of source and integration")
	c.ok(!hasSource || !hasIntegration, "spec", "set one of source and integration, not both")
	c.ok(!event || hasEventType, "spec", "an event trigger needs eventType")
	c.ok(webhook || !webhookOnly, "spec",
		"source, integration and senderRestriction apply to webhook triggers only")
	c.ok(webhook || event || !deliveryOnly, "spec",
		"eventType, match, matchContains and coalesce apply to webhook and event triggers only")
	c.triggerJoins(s.Routing, webhook || event)
}

// triggerJoins checks that only a trigger with a subject, and one that starts a
// single agent, asks to join runs.
func (c *checker) triggerJoins(rt *Routing, hasSubject bool) {
	if rt == nil {
		return
	}
	joinSet := rt.JoinKey != "" || (rt.JoinRuns != nil && *rt.JoinRuns)
	c.ok(hasSubject || !joinSet, "spec.routing", "joinRuns and joinKey apply to webhook and event triggers only")
	c.ok(!rt.Multiple || !joinSet, "spec.routing", "multiple excludes joinRuns and joinKey")
}

// Validate checks the PolicyRole's fields.
func (r *PolicyRole) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	if s.Tenant != "" {
		c.required(s.Tenant, "spec.tenant")
	}
	c.ok(len(s.Role) <= 255, "spec.role", "must be at most 255 characters")
	c.ok(len(s.Scopes) >= 1, "spec.scopes", "needs at least one scope")
	c.items(s.Scopes, "spec.scopes")
	if b := s.Budget; b != nil {
		c.ok(b.LimitUSD > 0, "spec.budget.limitUSD", "must be above 0")
		c.cadence(b.ResetCadence, "spec.budget.resetCadence")
	}
	return c.err()
}

func (c *checker) threshold(t Threshold, path string) {
	c.ok(t.Pass >= 0 && t.Pass <= 1, path+".pass", "must be between 0 and 1")
	c.ok(t.Fail >= 0 && t.Fail <= 1, path+".fail", "must be between 0 and 1")
	c.ok(t.Fail < t.Pass, path, "threshold fail must be below pass")
}

// Validate checks the Grader's fields and the rules between them.
func (r *Grader) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.required(s.Agent, "spec.agent")
	c.required(s.Description, "spec.description")
	c.model(s.Model, "spec.model")
	c.threshold(s.Threshold, "spec.threshold")
	if s.MinPassRate != "" {
		if c.ok(passRateRE.MatchString(s.MinPassRate), "spec.minPassRate", "must match %s", passRateRE) {
			n, _ := strconv.Atoi(strings.TrimSuffix(s.MinPassRate, "%"))
			c.ok(n <= 100, "spec.minPassRate", "must be between 0%% and 100%%")
		}
	}
	c.ok(s.AppliesWhen == "" || len(s.AppliesWhen) >= 1, "spec.appliesWhen", "must not be empty")
	c.rangeInt(int64(len(s.Questions)), "spec.questions", 1, 32)
	var names []string
	for i, q := range s.Questions {
		p := fmt.Sprintf("spec.questions[%d]", i)
		names = append(names, q.Name)
		c.ok(dnsLabelRE.MatchString(q.Name) && len(q.Name) <= 63, p+".name", "must be a DNS label of at most 63 characters")
		c.oneOf(q.Type, p+".type", "boolean", "choice", "scale")
		c.required(q.Question, p+".question")
		if q.Threshold != nil {
			c.threshold(*q.Threshold, p+".threshold")
		}
		for kind, answers := range map[string][]GraderAnswer{"options": q.Options, "levels": q.Levels} {
			for j, a := range answers {
				ap := fmt.Sprintf("%s.%s[%d]", p, kind, j)
				c.ok(dnsLabelRE.MatchString(a.Name) && len(a.Name) <= 63, ap+".name", "must be a DNS label of at most 63 characters")
				c.required(a.Description, ap+".description")
			}
		}
		c.items(q.Accept, p+".accept")
		c.items(q.SkipOn, p+".skipOn")
		c.ok(q.Options == nil || len(q.Options) >= 1, p+".options", "needs at least one option")
		c.ok(q.Accept == nil || len(q.Accept) >= 1, p+".accept", "needs at least one name")
		c.ok((q.Expect != nil) == (q.Type == "boolean"), p, "expect is required on boolean questions and allowed only there")
		c.ok((q.Options != nil) == (q.Type == "choice"), p, "options are required on choice questions and allowed only there")
		c.ok((q.Levels != nil) == (q.Type == "scale"), p, "levels are required on scale questions and allowed only there")
		c.ok((q.Accept != nil) == (q.Type != "boolean"), p, "accept is required on choice and scale questions and allowed only there")
		c.ok(q.Type != "boolean" || q.SkipOn == nil, p, "skipOn applies to choice and scale questions only")
		c.ok(q.Levels == nil || (len(q.Levels) >= 2 && len(q.Levels) <= 10), p, "a scale has 2 to 10 levels")
	}
	c.unique(names, "spec.questions")
	return c.err()
}

// Validate checks the SkillBundle's fields.
func (r *SkillBundle) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.ok(len(s.Name) >= 1 && len(s.Name) <= 100, "spec.name", "must be 1 to 100 characters")
	c.ok(len(s.Description) <= 500, "spec.description", "must be at most 500 characters")
	c.rangeInt(int64(len(s.Skills)), "spec.skills", 0, 50)
	c.rangeInt(int64(len(s.Plugins)), "spec.plugins", 0, 20)
	c.ok(len(s.Skills)+len(s.Plugins) > 0, "spec", "needs at least one skill or plugin")
	var keys []string
	for i, sk := range s.Skills {
		p := fmt.Sprintf("spec.skills[%d]", i)
		c.ok(len(sk.Marketplace) >= 1 && len(sk.Marketplace) <= 63, p+".marketplace", "must be 1 to 63 characters")
		c.ok(len(sk.Path) >= 1 && len(sk.Path) <= 1024, p+".path", "must be 1 to 1024 characters")
		keys = append(keys, sk.Marketplace+"\x00"+sk.Path)
	}
	c.unique(keys, "spec.skills")
	var plugins []string
	for i, pl := range s.Plugins {
		p := fmt.Sprintf("spec.plugins[%d]", i)
		c.ok(len(pl.Source) >= 1 && len(pl.Source) <= 63, p+".source", "must be 1 to 63 characters")
		c.ok(len(pl.Name) >= 1 && len(pl.Name) <= 100, p+".name", "must be 1 to 100 characters")
		plugins = append(plugins, pl.Source+"\x00"+pl.Name)
	}
	c.unique(plugins, "spec.plugins")
	return c.err()
}

// ─── Other kinds ─────────────────────────────────────────────────────────────

// Validate checks the KeelgateTenant's fields. Cross-tenant rules (namespace
// and email domain conflicts) are checked on the whole set.
func (r *KeelgateTenant) Validate() error {
	var c checker
	limit := 63
	if r.Spec.Namespace == "" {
		limit = 63 - len(TenantNamespacePrefix)
	}
	c.label(r.Name, limit)
	s := r.Spec
	c.required(s.DisplayName, "spec.displayName")
	c.ok(len(s.Namespace) <= 63, "spec.namespace", "must be at most 63 characters")
	if s.Namespace != "" {
		c.ok(dnsLabelRE.MatchString(s.Namespace), "spec.namespace", "must be a DNS label")
		c.ok(s.Namespace != SystemNamespace, "spec.namespace", "is the system namespace")
	}
	c.required(s.OIDC.IssuerURL, "spec.oidc.issuerURL")
	c.required(s.OIDC.ClientID, "spec.oidc.clientID")
	if s.APIAuthoring != "" {
		c.oneOf(s.APIAuthoring, "spec.apiAuthoring", "Enabled", "Disabled")
	}
	c.ok(s.TicketLimitUSD >= 0 && s.TicketLimitUSD <= 1_000_000, "spec.ticketLimitUSD", "must be above 0 and at most 1000000")
	c.ok(ValidStageLabelPrefix(s.StageLabelPrefix), "spec.stageLabelPrefix", StageLabelPrefixRule)
	if b := s.Budget; b != nil {
		c.ok(b.LimitUSD > 0, "spec.budget.limitUSD", "must be above 0")
		c.cadence(b.ResetCadence, "spec.budget.resetCadence")
	}
	if e := s.Events; e != nil {
		c.ok(e.RetentionDays >= 0, "spec.events.retentionDays", "must be at least 1 when set")
	}
	if cb := s.OIDC.ClaimBinding; cb != nil {
		c.required(cb.Claim, "spec.oidc.claimBinding.claim")
		c.ok(len(cb.Values) >= 1, "spec.oidc.claimBinding.values", "needs at least one value")
	}
	if a := s.Admins; a != nil {
		c.admins(a.Groups, "spec.admins.groups")
		c.admins(a.Emails, "spec.admins.emails")
		c.admins(a.Subjects, "spec.admins.subjects")
	}
	return c.err()
}

// Limits of each list of spec.admins.
const (
	maxAdminEntries     = 50
	maxAdminEntryLength = 255
)

// admins checks one list of spec.admins. A comma is refused because roles travel as one comma-separated text. No
// message repeats an entry, which may be an email.
func (c *checker) admins(vs []string, path string) {
	c.ok(len(vs) <= maxAdminEntries, path, "must have at most %d entries", maxAdminEntries)
	seen := map[string]bool{}
	for i, v := range vs {
		p := fmt.Sprintf("%s[%d]", path, i)
		c.ok(v != "", p, "must not be empty")
		c.ok(strings.TrimSpace(v) == v, p, "must not start or end with a space")
		c.ok(!strings.Contains(v, ","), p, "must not contain a comma")
		c.ok(utf8.RuneCountInString(v) <= maxAdminEntryLength, p, "must be at most %d characters", maxAdminEntryLength)
		c.ok(!seen[v], p, "is listed twice")
		seen[v] = true
	}
}

// Validate checks the Connection rules that need no other resource.
func (r *Connection) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.required(s.Adapter, "spec.adapter")
	c.required(s.SecretRef, "spec.secretRef")
	if s.Adapter == "apikey" {
		if c.ok(s.BaseHost != "", "spec.baseHost", "%s connections require a non-empty baseHost", s.Adapter) {
			c.ok(!bareIP(s.BaseHost), "spec.baseHost",
				"%s connections must use a DNS hostname as baseHost, not a bare IP address", s.Adapter)
		}
	}
	return c.err()
}

var (
	ipv4HostRE     = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+(:[0-9]+)?$`)
	bracketedV6RE  = regexp.MustCompile(`^\[[0-9a-fA-F:]+\](:[0-9]+)?$`)
	bareV6RE       = regexp.MustCompile(`^[0-9a-fA-F:]+$`)
	bareIPDotCount = 2
)

// bareIP reports whether host is an IP literal, with or without a port.
func bareIP(host string) bool {
	return ipv4HostRE.MatchString(host) || bracketedV6RE.MatchString(host) ||
		(bareV6RE.MatchString(host) && strings.Count(host, ":") >= bareIPDotCount)
}

// Validate checks the MCPServer rules that need no other resource. A tenant
// MCPServer cannot forward the caller's identity: the namespace is checked on
// the whole set.
func (r *MCPServer) Validate() error {
	var c checker
	c.label(r.Name, 63)
	s := r.Spec
	c.required(s.Endpoint, "spec.endpoint")
	if s.Transport != "" {
		c.oneOf(s.Transport, "spec.transport", TransportStreamableHTTP)
	}
	c.ok(s.ReintrospectIntervalSeconds >= 0, "spec.reintrospectIntervalSeconds", "must not be negative")
	if s.CallerIdentity != "" {
		c.oneOf(s.CallerIdentity, "spec.callerIdentity", CallerIdentityNone, CallerIdentityForward)
	}
	hasAuthHeaders := s.Auth != nil && len(s.Auth.Headers) > 0
	hasAuthConn := s.Auth != nil && s.Auth.Connection != ""
	c.ok(!hasAuthHeaders || !hasAuthConn, "spec.auth", "set headers or connection, not both")
	if s.Auth != nil {
		for i, h := range s.Auth.Headers {
			p := fmt.Sprintf("spec.auth.headers[%d]", i)
			c.ok(headerNameRE.MatchString(h.Name), p+".name", "letters, digits and hyphens only")
			c.secretRef(SecretKeyRef{Name: h.SecretRef.Name, Key: h.SecretRef.Key}, p+".secretRef")
			c.ok(!strings.EqualFold(h.Name, "cookie"), p+".name", "Cookie is refused")
		}
	}
	for i, h := range s.Headers {
		p := fmt.Sprintf("spec.headers[%d]", i)
		c.ok(headerNameRE.MatchString(h.Name), p+".name", "letters, digits and hyphens only")
		c.ok(!strings.EqualFold(h.Name, "authorization") && !strings.EqualFold(h.Name, "cookie"), p+".name",
			"Authorization and Cookie are refused; a credential belongs in auth.headers")
		if s.Auth != nil {
			c.ok(!slices.ContainsFunc(s.Auth.Headers, func(a MCPServerAuthHeader) bool { return strings.EqualFold(a.Name, h.Name) }),
				p+".name", "is set by auth.headers too")
		}
	}
	return c.err()
}

// Validate checks the OAuthClient's fields.
func (r *OAuthClient) Validate() error {
	var c checker
	c.label(r.Name, 63)
	c.required(r.Spec.ClientID, "spec.clientId")
	c.ok(len(r.Spec.RedirectURIs) >= 1, "spec.redirectUris", "needs at least one redirect URI")
	c.items(r.Spec.RedirectURIs, "spec.redirectUris")
	return c.err()
}

var ownerRepoRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Validate checks the SkillMarketplace's fields.
func (r *SkillMarketplace) Validate() error {
	var c checker
	c.label(r.Name, 63)
	c.ok(!marketplace.ReservedSlug(r.Name), "metadata.name", "is reserved: the console uses /skills/bundles, /skills/drafts and /skills/sources for its own pages")
	s := r.Spec
	c.oneOf(s.Origin, "spec.origin", "internal", "external")
	c.ok(ownerRepoRE.MatchString(s.GitHub.Owner), "spec.github.owner", "must name a GitHub account")
	c.ok(ownerRepoRE.MatchString(s.GitHub.Repo), "spec.github.repo", "must name a GitHub repository")
	c.required(s.GitHub.App.AppID, "spec.github.app.appID")
	c.ok(s.GitHub.App.InstallationID >= 1, "spec.github.app.installationID", "must be at least 1")
	c.secretRef(SecretKeyRef(s.GitHub.App.PrivateKeySecretRef), "spec.github.app.privateKeySecretRef")
	return c.err()
}

// RepoKey is the lowercase owner/repo of the Marketplace. GitHub treats both
// names case-insensitively, so comparisons use this form.
func (r *SkillMarketplace) RepoKey() string { return r.Spec.GitHub.repoKey() }

// Validate checks the Integration's fields. The provider's own rules
// (Definition.Validator) run when the Integration is projected.
func (r *Integration) Validate() error {
	var c checker
	c.label(r.Name, 52)
	s := r.Spec
	c.oneOf(s.Provider, "spec.provider", "github", "slack", "plane", "gitlab", "atlassian", "servicenow")
	c.ok(len(s.DisplayName) <= 128, "spec.displayName", "must be at most 128 characters")
	for provider, set := range map[string]bool{"github": s.GitHub != nil, "slack": s.Slack != nil, "plane": s.Plane != nil,
		"gitlab": s.GitLab != nil, "atlassian": s.Atlassian != nil, "servicenow": s.ServiceNow != nil} {
		c.ok(set == (s.Provider == provider), "spec."+provider, "set spec.%s for the %s provider and for no other", provider, provider)
	}
	if t := s.Tools; t != nil && t.Auth != nil {
		c.ok(t.Auth.Connection == "" && len(t.Auth.Headers) > 0, "spec.tools.auth", "takes headers and no connection")
	}
	return c.err()
}
