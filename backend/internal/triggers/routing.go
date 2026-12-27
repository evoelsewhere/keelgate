package triggers

import (
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"

	"fmt"
	"slices"
	"strings"
	"time"
)

// Confidence presets a routed trigger stores. The thresholds behind them live in
// code (trigger routing ADR, Decision 8).
const (
	ConfidenceStrict   = "strict"
	ConfidenceBalanced = "balanced"
	ConfidenceLoose    = "loose"
)

// confidenceThresholds is the probability the chosen option must reach under each preset.
var confidenceThresholds = map[string]float64{
	ConfidenceStrict:   0.85,
	ConfidenceBalanced: 0.70,
	ConfidenceLoose:    0.50,
}

// Router kinds: how the router model is asked (routers ADR, section 2).
const (
	RouterDecision = "decision"
	RouterChat     = "chat"
)

// A router that may start several agents chooses at most maxChosenAgents, and
// its trigger's max_parallel holds at least that many.
const maxChosenAgents = 3

// The confidence words a language model router answers with.
const (
	LevelHigh   = "high"
	LevelMedium = "medium"
	LevelLow    = "low"
)

// acceptedLevels are the words each preset acts on.
var acceptedLevels = map[string][]string{
	ConfidenceStrict:   {LevelHigh},
	ConfidenceBalanced: {LevelHigh, LevelMedium},
	ConfidenceLoose:    {LevelHigh, LevelMedium, LevelLow},
}

// The state of one chosen candidate. Empty means not started yet.
const (
	PickStarted = "started"
	PickJoined  = "joined"
	PickFailed  = "failed"
	// PickOverLimit is a candidate whose run the limit of the ticket or the factory held back.
	PickOverLimit = "over_limit"
)

// RoutePick is the router's answer for one candidate and what came of it.
type RoutePick struct {
	AgentTypeID string `json:"agent_type_id"`
	Chosen      bool   `json:"chosen"`
	// Probability is a decision router's probability, nil for a language model.
	Probability *float64 `json:"probability,omitempty"`
	// Level is a language model router's confidence word, and Reason its own short words.
	Level  string  `json:"level,omitempty"`
	Reason string  `json:"reason,omitempty"`
	Status string  `json:"status,omitempty"`
	RunID  *string `json:"run_id,omitempty"`
	Error  *string `json:"error,omitempty"`
}

// Routing bounds (ADR Decisions 6 and 7). maxJoinKeyBytes matches the length
// checks on trigger_routes and trigger_routing_decisions.
const (
	minRouteCandidates = 1
	maxRouteCandidates = 20
	maxJoinableRuns    = 20
	maxJoinKeyBytes    = 256
)

// Routing outcomes, stored in trigger_routing_decisions.outcome.
const (
	RouteOutcomeNewRun      = "new_run"
	RouteOutcomeJoinedRun   = "joined_run"
	RouteOutcomeFallbackRun = "fallback_run"
	RouteOutcomeNoRun       = "no_run"
	// RouteOutcomeNoWork records a router that is sure the message asks for no
	// work, such as a thank you. No run starts, and the fallback does not apply.
	RouteOutcomeNoWork = "no_work"
)

// Why a decision did not take the model's answer as given.
const (
	FallbackBelowThreshold = "below_threshold"
	FallbackDecisionFailed = "decision_failed"
	// FallbackRunClosed records a lost race: the chosen run stopped taking
	// messages, so the delivery started a new run of that run's agent.
	FallbackRunClosed = "run_closed"
)

// RoutingConfig is a routed trigger's routing object, on the API and as stored.
type RoutingConfig struct {
	// Candidates are the agent type ids a delivery may start or join.
	Candidates []string `json:"candidates"`
	// Model is the router model's catalog name, e.g. "liquid/d1".
	Model string `json:"model"`
	// Router is RouterDecision or RouterChat. It is derived from the model's
	// capability; a request that names it is only checked.
	Router string `json:"router,omitempty"`
	// Multiple lets the router start up to maxChosenAgents agents. Such a trigger joins no run.
	Multiple   bool   `json:"multiple"`
	Confidence string `json:"confidence"`
	// FallbackAgentTypeID is the candidate that takes a delivery routing is
	// unsure about. Nil starts no run.
	FallbackAgentTypeID *string `json:"fallback_agent_type_id"`
	// JoinRuns lets a delivery join an open run. Omitted on a request, it is on.
	JoinRuns *bool `json:"join_runs"`
	// JoinKey is a template in the prompt_template syntax. A delivery whose key
	// matches an earlier decision of the same trigger joins that decision's run.
	JoinKey string `json:"join_key,omitempty"`

	// candidateSlugs maps each candidate to the slug its run scopes are keyed
	// on. Filled when the trigger is created or read, never from a request.
	candidateSlugs map[string]string
	// factories are those of the candidates, once they are resolved for a caller.
	factories map[string]bool
	// limits are what those factories allow.
	limits []*policy.FactoryLimit
}

// joins reports whether deliveries may join open runs.
func (r *RoutingConfig) joins() bool {
	return !r.Multiple && (r.JoinRuns == nil || *r.JoinRuns)
}

// routerKind is the router, a decision model when none is stored.
func (r *RoutingConfig) routerKind() string {
	if r.Router == RouterChat {
		return RouterChat
	}
	return RouterDecision
}

// accepts reports whether the preset acts on a language model's confidence word.
func (r *RoutingConfig) accepts(level string) bool {
	accepted, ok := acceptedLevels[r.Confidence]
	if !ok {
		accepted = acceptedLevels[ConfidenceBalanced]
	}
	return slices.Contains(accepted, level)
}

// threshold is the probability the chosen option must reach.
func (r *RoutingConfig) threshold() float64 {
	if t, ok := confidenceThresholds[r.Confidence]; ok {
		return t
	}
	return confidenceThresholds[ConfidenceBalanced]
}

// startsNone reports whether an outcome leaves the delivery without a run.
func startsNone(outcome string) bool {
	return outcome == RouteOutcomeNoRun || outcome == RouteOutcomeNoWork
}

// joinKeyTemplate is the key template for referencedKeys, or "" when there is none.
func (r *RoutingConfig) joinKeyTemplate() string {
	if r == nil {
		return ""
	}
	return r.JoinKey
}

// isCandidate reports whether an agent type is one of the candidates.
func (r *RoutingConfig) isCandidate(agentTypeID string) bool {
	return slices.Contains(r.Candidates, agentTypeID)
}

// RoutingDecision is what a routed trigger decided for one delivery: the row in
// trigger_routing_decisions and the routing object on a delivery run.
type RoutingDecision struct {
	DeliveryID string `json:"-"`
	TriggerID  string `json:"-"`
	TenantID   string `json:"-"`
	// QuestionVersion is stored for audit and never returned (PRD PD6).
	QuestionVersion string `json:"-"`

	Outcome string `json:"outcome"`
	// Router, Preset and Candidates are the router's kind, the confidence preset
	// it was held to and its answer for each candidate.
	Router     string      `json:"router"`
	Preset     string      `json:"preset,omitempty"`
	Candidates []RoutePick `json:"candidates,omitempty"`
	KeyMatched bool        `json:"key_matched"`
	JoinKey    *string     `json:"join_key"`
	Model      *string     `json:"model"`
	// AgentTypeID is the agent that received the delivery.
	AgentTypeID *string `json:"agent_type_id"`
	// RunID is the run started or joined. The delivery run row carries it on the API.
	RunID       *string  `json:"-"`
	Probability *float64 `json:"probability"`
	Threshold   *float64 `json:"threshold"`
	// Confidence is the decision model's confidence in the deciding answer.
	Confidence *float64      `json:"-"`
	Scores     RoutingScores `json:"scores"`
	// StartFields are the capped delivery fields kept when this delivery
	// started a run, so the run question can label the run with them.
	StartFields    map[string]string `json:"-"`
	FallbackReason *string           `json:"fallback_reason"`
	Error          *string           `json:"error"`
	CreatedAt      time.Time         `json:"-"`

	// decideErr is the failed decision behind Error, for failure accounting.
	decideErr error
}

// RoutingScores holds the probability of every option, keyed by agent type id
// and by run id ("new" for a new run).
type RoutingScores struct {
	Agents map[string]float64 `json:"agents,omitempty"`
	Runs   map[string]float64 `json:"runs,omitempty"`
}

// normalizeRouting validates a routing object and returns what to store.
func normalizeRouting(r *RoutingConfig) (*RoutingConfig, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: routing is required when target_kind is %q", ErrValidation, TargetKindRouted)
	}
	candidates, err := normalizeCandidates(r.Candidates)
	if err != nil {
		return nil, err
	}
	out := &RoutingConfig{
		Candidates: candidates, Model: strings.TrimSpace(r.Model), Router: r.Router,
		Multiple: r.Multiple, Confidence: r.Confidence, JoinKey: r.JoinKey,
	}
	if err := checkRouter(r); err != nil {
		return nil, err
	}

	if _, err := modelUseScope(out.Model); err != nil {
		return nil, err
	}

	if out.Confidence == "" {
		out.Confidence = ConfidenceBalanced
	}
	if _, ok := confidenceThresholds[out.Confidence]; !ok {
		return nil, fmt.Errorf("%w: routing.confidence must be one of %q, %q or %q", ErrValidation, ConfidenceStrict, ConfidenceBalanced, ConfidenceLoose)
	}

	if r.FallbackAgentTypeID != nil && strings.TrimSpace(*r.FallbackAgentTypeID) != "" {
		fallback := strings.TrimSpace(*r.FallbackAgentTypeID)
		if !out.isCandidate(fallback) {
			return nil, fmt.Errorf("%w: routing.fallback_agent_type_id must be one of the candidates", ErrValidation)
		}
		out.FallbackAgentTypeID = &fallback
	}

	joinRuns := !out.Multiple && (r.JoinRuns == nil || *r.JoinRuns)
	out.JoinRuns = &joinRuns

	if len(out.JoinKey) > maxJoinKeyBytes {
		return nil, fmt.Errorf("%w: routing.join_key must be %d bytes or fewer", ErrValidation, maxJoinKeyBytes)
	}
	if err := validateFieldKeys(out.JoinKey, nil); err != nil {
		return nil, err
	}
	return out, nil
}

// checkRouter checks the router kind a request names, and that a router of
// several agents is not asked to join runs.
func checkRouter(r *RoutingConfig) error {
	if r.Router != "" && r.Router != RouterDecision && r.Router != RouterChat {
		return fmt.Errorf("%w: routing.router must be %q or %q", ErrValidation, RouterDecision, RouterChat)
	}
	if r.Multiple && ((r.JoinRuns != nil && *r.JoinRuns) || r.JoinKey != "") {
		return fmt.Errorf("%w: a trigger that may start several agents joins no run, so routing.join_runs and routing.join_key must be unset", ErrValidation)
	}
	return nil
}

// restrictRouting applies what a trigger's kind and limits allow of a routing
// object: a schedule and a manual fire have no subject to join, and a trigger
// that may start several agents needs room for them.
func restrictRouting(t *Trigger) error {
	r := t.Routing
	if r == nil {
		return nil
	}
	if t.Kind == KindScheduled || t.Kind == KindManual {
		if r.JoinKey != "" {
			return fmt.Errorf("%w: routing.join_key applies to webhook and event triggers only", ErrValidation)
		}
		r.JoinRuns = new(false)
	}
	if r.Multiple && t.MaxParallel < maxChosenAgents {
		return fmt.Errorf("%w: max_parallel must be %d or more for a trigger that may start several agents", ErrValidation, maxChosenAgents)
	}
	return nil
}

// normalizeCandidates trims the candidate ids and checks there are 1 to 20 distinct ones.
func normalizeCandidates(ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("%w: routing.candidates must not contain an empty id", ErrValidation)
		}
		if slices.Contains(out, id) {
			return nil, fmt.Errorf("%w: routing.candidates lists %q more than once", ErrValidation, id)
		}
		out = append(out, id)
	}
	if n := len(out); n < minRouteCandidates || n > maxRouteCandidates {
		return nil, fmt.Errorf("%w: routing.candidates must list between %d and %d agents", ErrValidation, minRouteCandidates, maxRouteCandidates)
	}
	return out, nil
}

// modelUseScope is the scope that lets a principal use a decision model. A
// catalog name is "<family>/<name>", and the inference gateway checks
// inference:<family>:<name>:use against it.
func modelUseScope(model string) (string, error) {
	family, name, ok := strings.Cut(model, "/")
	if !ok || family == "" || name == "" || strings.Contains(model, ":") {
		return "", fmt.Errorf("%w: routing.model must be a catalog model name such as \"liquid/d1\"", ErrValidation)
	}
	return "inference:" + family + ":" + name + ":use", nil
}

// routedGrantScopes are the scopes a routed trigger's principal holds: run
// scopes and the agent type read scope for every candidate, inference:invoke,
// and the model's use scope (ADR Decision 16). The read scope lets decide list
// the candidates, because keelgate-agents filters agent type reads per agent.
func routedGrantScopes(r *RoutingConfig) ([]string, error) {
	modelScope, err := modelUseScope(r.Model)
	if err != nil {
		return nil, err
	}
	var scopes []string
	for _, id := range r.Candidates {
		slug := r.candidateSlugs[id]
		scopes = append(scopes, triggerRunScopes(slug)...)
		scopes = append(scopes, "agents:types:"+slug+":read")
	}
	return append(scopes, "inference:invoke", modelScope), nil
}

// routedCallerScopes are the grant scopes the caller is checked for with the
// evaluator: inference:invoke and the model's use scope. Each candidate's run
// scopes are covered by the caller's can_run on it (ADR Decision 17).
func routedCallerScopes(r *RoutingConfig) []string {
	modelScope, _ := modelUseScope(r.Model)
	return []string{"inference:invoke", modelScope}
}

// sameScopes reports whether two scope lists hold the same scopes, ignoring order.
func sameScopes(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// renderJoinKey renders a routed trigger's join key for one delivery. ok is
// false when there is no key, it renders empty, or it renders over the limit;
// the model then decides.
func renderJoinKey(r *RoutingConfig, fields map[string]string) (string, bool) {
	if r.JoinKey == "" {
		return "", false
	}
	key := strings.TrimSpace(renderTemplate(r.JoinKey, fields))
	if key == "" || len(key) > maxJoinKeyBytes {
		return "", false
	}
	return key, true
}
