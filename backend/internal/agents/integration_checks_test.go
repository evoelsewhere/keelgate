package agents

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type parts = map[connections.CheckPart]*connections.CheckFault

func faultOf(code connections.CheckCode) *connections.CheckFault {
	return &connections.CheckFault{Code: code}
}

// storedChecks is one checkSchedule and reader in memory, with every check due.
type storedChecks struct {
	rows    map[string]*claimedCheck
	seen    map[string]*integrationCheck
	waits   []time.Duration
	claimed map[string]bool
	mu      sync.Mutex
	calls   []string
}

func (s *storedChecks) called(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, name)
}

// order is the calls of the schedule so far, without the claims.
func (s *storedChecks) order() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

func (s *storedChecks) spreadChecks(context.Context, time.Duration) error {
	s.called("spread")
	return nil
}

func (s *storedChecks) trackChecks(_ context.Context, targets []checkTarget, _ time.Duration) error {
	for _, t := range targets {
		if s.rows[t.UID] == nil {
			s.rows[t.UID] = &claimedCheck{TenantID: t.TenantID, UID: t.UID}
		}
	}
	s.claimed = map[string]bool{}
	s.called("track")
	return nil
}

func (s *storedChecks) claimCheck(_ context.Context, targets []checkTarget, _ time.Duration) (*claimedCheck, error) {
	for _, t := range targets {
		if !s.claimed[t.UID] {
			s.claimed[t.UID] = true
			c := *s.rows[t.UID]
			return &c, nil
		}
	}
	return nil, nil
}

func (s *storedChecks) recordCheck(_ context.Context, c claimedCheck, o checkOutcome) error {
	s.rows[c.UID].Findings, s.rows[c.UID].RateLimits = o.Findings, o.RateLimits
	s.waits = append(s.waits, o.Wait)
	s.called("record " + c.UID)
	s.seen[c.UID] = &integrationCheck{Answered: &o.Answered, Findings: o.Findings}
	if o.Answered {
		s.seen[c.UID].AnsweredAt = new(integrationNow)
	}
	return nil
}

func (s *storedChecks) ListIntegrationChecks(context.Context, string) (map[string]*integrationCheck, error) {
	return s.seen, nil
}

// gatewayAnswers answers the checks of github-example-org in turn. Any other connection works.
type gatewayAnswers struct {
	results []connections.CheckResult
	errs    []error
	asked   []string
	n       int
}

func (g *gatewayAnswers) CheckConnection(_ context.Context, tenantID, connection string) (connections.CheckResult, error) {
	g.asked = append(g.asked, tenantID+"/"+connection)
	if connection != "github-example-org" {
		return connections.CheckResult{Parts: parts{"app": nil}}, nil
	}
	g.n++
	return g.results[g.n-1], g.errs[g.n-1]
}

// A fault shows after three checks in a row found one and goes with the first that did not. No answer counts neither way.
func TestIntegrationChecker_ThreeInARow(t *testing.T) {
	refused := connections.CheckResult{Parts: parts{"app": faultOf(connections.FaultKeyRefused), "clock": nil}}
	works := connections.CheckResult{Parts: parts{"app": nil, "clock": nil}}
	silent := connections.CheckResult{Parts: parts{}}
	down := errors.New("egress gateway: connection refused")
	steps := []struct {
		result   connections.CheckResult
		err      error
		fault    string
		answered bool
	}{
		{refused, nil, "", true},
		{works, nil, "", true},
		{refused, nil, "", true},
		{refused, nil, "", true},
		{silent, nil, "", false},
		{connections.CheckResult{}, down, "", false},
		{connections.CheckResult{Parts: parts{"app": faultOf(connections.FaultAppGone)}}, nil, "GitHub does not know the App any more", true},
		{silent, nil, "GitHub does not know the App any more", false},
		{works, nil, "", true},
	}
	gateway := &gatewayAnswers{}
	for _, s := range steps {
		gateway.results, gateway.errs = append(gateway.results, s.result), append(gateway.errs, s.err)
	}
	stored := &storedChecks{rows: map[string]*claimedCheck{}, seen: map[string]*integrationCheck{}}
	svc := newIntegrationService(t, integrationRegistry, &fakeIntegrationUsage{byServer: map[string]integrationUsage{"github-example-org": {ToolsFresh: true}}}).WithChecks(stored)
	checker := NewIntegrationChecker(svc, stored, gateway, logging.NewLoggerWithOutput(&bytes.Buffer{}))

	before, err := svc.Get(context.Background(), "example", "github-example-org")
	if err != nil || before.Check != nil || before.Fault != nil {
		t.Fatalf("before the first check: %+v, %v", before, err)
	}
	for i, s := range steps {
		if err := checker.pass(context.Background()); err != nil {
			t.Fatal(err)
		}
		got, err := svc.Get(context.Background(), "example", "github-example-org")
		if err != nil {
			t.Fatal(err)
		}
		reason := ""
		if got.Fault != nil {
			reason = got.Fault.Reason
		}
		if reason != s.fault || got.Check == nil || got.Check.Answered != s.answered {
			t.Errorf("after check %d: fault %q, check %+v; want fault %q, answered %v", i+1, reason, got.Check, s.fault, s.answered)
		}
	}
	// Only the GitHub integrations are checked, of every tenant.
	slices.Sort(gateway.asked)
	if asked := slices.Compact(gateway.asked); !slices.Equal(asked, []string{"example/github-example-org", "other/github-other"}) {
		t.Errorf("checked %v", asked)
	}
}

// Run spreads the overdue checks before it makes any, looks for due ones at once and then regularly, and ends with its
// context.
func TestIntegrationChecker_Run(t *testing.T) {
	works := connections.CheckResult{Parts: parts{"app": nil}}
	gateway := &gatewayAnswers{results: []connections.CheckResult{works, works}, errs: make([]error, 2)}
	stored := &storedChecks{rows: map[string]*claimedCheck{}, seen: map[string]*integrationCheck{}}
	svc := newIntegrationService(t, integrationRegistry, &fakeIntegrationUsage{})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ended := false
		go func() {
			NewIntegrationChecker(svc, stored, gateway, logging.NewLoggerWithOutput(&bytes.Buffer{})).Run(ctx)
			ended = true
		}()
		synctest.Wait()
		pass := []string{"track", "record u1", "record u3"}
		if want := append([]string{"spread"}, pass...); !slices.Equal(stored.order(), want) {
			t.Errorf("at the start: %v, want %v", stored.order(), want)
		}
		time.Sleep(checkPoll + time.Second)
		synctest.Wait()
		if want := slices.Concat([]string{"spread"}, pass, pass); !slices.Equal(stored.order(), want) {
			t.Errorf("after one more look: %v, want %v", stored.order(), want)
		}
		if ended {
			t.Error("Run ended before its context")
		}
		cancel()
		synctest.Wait()
		if !ended {
			t.Error("Run goes on without its context")
		}
	})
}

// The parts of a connection count apart, and a fault of the setup comes first.
func TestIntegrationCheck_Fault(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	ends := func(d time.Duration) *connections.CheckFault {
		at := now.Add(d)
		return &connections.CheckFault{Code: connections.FaultTokenExpiring, ExpiresAt: &at}
	}
	for _, tc := range []struct {
		name         string
		part         connections.CheckPart
		fault        *connections.CheckFault
		kind, reason string
		message      string
	}{
		{"key", "app", faultOf("key_refused"), "failing", "GitHub refuses the App's key", "Create a new key"},
		{"suspended", "app", faultOf("app_suspended"), "failing", "The App is suspended on GitHub", "an owner"},
		{"right", "app", &connections.CheckFault{Code: "right_missing", Permissions: []string{"contents (write)", "issues (read)"}}, "failing", "The App lacks a permission", "contents (write), issues (read)."},
		{"refused", "app", &connections.CheckFault{Code: "refused", Status: 403}, "failing", "GitHub refuses the App's requests", "status 403"},
		{"token refused", "comment_token", faultOf("token_refused"), "failing", "GitHub refuses the comment token", "expired or was revoked"},
		{"token refused otherwise", "comment_token", &connections.CheckFault{Code: "refused", Status: 403}, "failing", "GitHub refuses the comment token's requests", "status 403"},
		{"token in 5 days", "comment_token", ends(5*24*time.Hour + time.Hour), "expiring", "The comment token expires in 5 days", "30 December 2026 at 13:00 UTC"},
		{"token in a day", "comment_token", ends(25 * time.Hour), "expiring", "The comment token expires in 1 day", "26 December 2026"},
		{"token today", "comment_token", ends(time.Hour), "expiring", "The comment token expires in less than a day", "25 December 2026"},
		{"token ended since", "comment_token", ends(-time.Minute), "failing", "The comment token has expired", "until it is replaced"},
		{"clock behind", "clock", &connections.CheckFault{Code: "clock_off", ClockSeconds: -725}, "failing", "The server's clock is 12 minutes behind", "NTP"},
		{"clock ahead", "clock", &connections.CheckFault{Code: "clock_off", ClockSeconds: 61}, "failing", "The server's clock is 1 minute ahead", "NTP"},
		{"clock far ahead", "clock", &connections.CheckFault{Code: "clock_off", ClockSeconds: 7300}, "failing", "The server's clock is 2 hours ahead", "NTP"},
	} {
		check := &integrationCheck{Findings: checkFindings{tc.part: {Failures: 3, Fault: *tc.fault}}}
		got := check.fault(now)
		if got == nil || got.Kind != tc.kind || got.Reason != tc.reason || !strings.Contains(got.Message, tc.message) {
			t.Errorf("%s: %+v, want %s %q with %q", tc.name, got, tc.kind, tc.reason, tc.message)
		}
	}

	both := &integrationCheck{Findings: checkFindings{
		connections.CheckCommentToken: {Failures: 9, Fault: *faultOf("token_refused")},
		connections.CheckApp:          {Failures: 3, Fault: *faultOf("key_refused")},
		connections.CheckClock:        {Failures: 2, Fault: connections.CheckFault{Code: "clock_off", ClockSeconds: 90}},
	}}
	if got := both.fault(now); got == nil || got.Reason != "GitHub refuses the App's key" || !strings.Contains(got.Message, "GitHub refuses the comment token.") || strings.Contains(got.Message, "clock") {
		t.Errorf("two faults = %+v", got)
	}

	// What config-sync says about the setup comes before a check.
	stored := &storedChecks{seen: map[string]*integrationCheck{"u2": both}}
	list, err := newIntegrationService(t, integrationRegistry, &fakeIntegrationUsage{}).WithChecks(stored).List(context.Background(), "example")
	if err != nil {
		t.Fatal(err)
	}
	if list[1].Fault == nil || list[1].Fault.Kind != "needs_setup" {
		t.Errorf("fault = %+v, want the one of the setup", list[1].Fault)
	}
}

// Each rate limit in a row doubles the wait, no check goes out before the time GitHub names, and an answer resets both.
func TestOutcomeOf_RateLimit(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { return new(now.Add(d)) }
	for _, tc := range []struct {
		name   string
		before int
		result connections.CheckResult
		wait   time.Duration
		limits int
	}{
		{"an answer", 4, connections.CheckResult{Parts: parts{"app": nil}}, checkInterval, 0},
		{"the first limit", 0, connections.CheckResult{RateLimited: true}, 10 * time.Minute, 1},
		{"the third limit", 2, connections.CheckResult{RateLimited: true}, 40 * time.Minute, 3},
		{"many limits", 500, connections.CheckResult{RateLimited: true}, maxCheckWait, 501},
		{"GitHub names a time", 0, connections.CheckResult{RateLimited: true, RetryAt: at(55 * time.Minute)}, 55 * time.Minute, 1},
		{"GitHub names a time long past", 0, connections.CheckResult{RateLimited: true, RetryAt: at(-time.Hour)}, 10 * time.Minute, 1},
		{"GitHub names a time next year", 0, connections.CheckResult{RateLimited: true, RetryAt: at(9000 * time.Hour)}, maxCheckWait, 1},
	} {
		got := outcomeOf(claimedCheck{RateLimits: tc.before}, tc.result, now)
		if got.Wait != tc.wait || got.RateLimits != tc.limits {
			t.Errorf("%s: wait %v, %d limits; want %v, %d", tc.name, got.Wait, got.RateLimits, tc.wait, tc.limits)
		}
	}
	// A limit keeps what earlier checks found.
	before := checkFindings{connections.CheckApp: {Failures: 2, Fault: *faultOf("key_refused")}}
	if got := outcomeOf(claimedCheck{Findings: before}, connections.CheckResult{RateLimited: true}, now); !maps.EqualFunc(got.Findings, before,
		func(a, b partFinding) bool { return a.Failures == b.Failures }) || got.Answered {
		t.Errorf("after a rate limit: %+v", got)
	}
}

// A check is answered when it learned something about the App or found the clock off. The clock is compared first, so a
// wrong one leaves the App unknown although GitHub answered.
func TestOutcomeOf_Answered(t *testing.T) {
	off := &connections.CheckFault{Code: connections.FaultClockOff, ClockSeconds: -720}
	for _, tc := range []struct {
		name   string
		result connections.CheckResult
		want   bool
	}{
		{"the App works", connections.CheckResult{Parts: parts{"app": nil, "clock": nil, "comment_token": nil}}, true},
		{"the key is refused", connections.CheckResult{Parts: parts{"app": faultOf(connections.FaultKeyRefused), "clock": nil}}, true},
		{"the clock is off, with a comment token", connections.CheckResult{Parts: parts{"clock": off, "comment_token": nil}}, true},
		{"the clock is off", connections.CheckResult{Parts: parts{"clock": off}}, true},
		{"a 5xx, whose date is right", connections.CheckResult{Parts: parts{"clock": nil}}, false},
		{"a rate limit, whose date is right", connections.CheckResult{RateLimited: true, Parts: parts{"clock": nil}}, false},
		{"an outage, with no comment token to check", connections.CheckResult{Parts: parts{"comment_token": nil}}, false},
		{"an outage", connections.CheckResult{Parts: parts{}}, false},
		{"a fault of the platform", connections.CheckResult{}, false},
	} {
		if got := outcomeOf(claimedCheck{}, tc.result, time.Now()).Answered; got != tc.want {
			t.Errorf("%s: answered = %v, want %v", tc.name, got, tc.want)
		}
	}
}
