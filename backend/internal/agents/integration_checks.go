package agents

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The regular check of each GitHub connection: one use every checkInterval, by the egress gateway, which holds the
// keys. What it finds stands on the integration. It changes no connection.

const (
	checkInterval = 5 * time.Minute
	// checkPoll is how often a process looks for a check that is due.
	checkPoll = 15 * time.Second
	// checkFailures is how many checks in a row must find a fault before it shows. One says nothing.
	checkFailures = 3
	// maxCheckWait bounds how long a rate limit puts a check off.
	maxCheckWait = 2 * time.Hour
	// integrationCheckTimeout bounds one check with everything around it.
	integrationCheckTimeout = 20 * time.Second
)

// checkTarget is a connection to check, by the UID of its integration. A new integration of the same name is another one.
type checkTarget struct {
	TenantID, UID, Connection string
}

// partFinding is what the last checks said about one part of a connection that is at fault.
type partFinding struct {
	// Failures is how many checks in a row found a fault. One with no answer counts neither way.
	Failures int                    `json:"failures"`
	Fault    connections.CheckFault `json:"fault"`
}

// checkFindings has the parts at fault.
type checkFindings map[connections.CheckPart]partFinding

// with adds what one more check showed. A part it says nothing about stays as it was.
func (f checkFindings) with(result connections.CheckResult) checkFindings {
	out := maps.Clone(f)
	if out == nil {
		out = checkFindings{}
	}
	for part, fault := range result.Parts {
		if fault == nil {
			delete(out, part)
			continue
		}
		out[part] = partFinding{Failures: out[part].Failures + 1, Fault: *fault}
	}
	return out
}

// claimedCheck is a check one process holds. DueAt names the claim: a later claim or a new credential changes it.
type claimedCheck struct {
	TenantID, UID string
	DueAt         time.Time
	RateLimits    int
	Findings      checkFindings
}

// checkOutcome is what is written after a check.
type checkOutcome struct {
	Answered   bool
	RateLimits int
	Findings   checkFindings
	// Wait is how long the next check waits.
	Wait time.Duration
}

// integrationCheck is the stored state of an integration's checks.
type integrationCheck struct {
	// AnsweredAt is when GitHub last answered, nil when it never did.
	AnsweredAt *time.Time
	// Answered says whether it did at the last check, nil before the first one.
	Answered *bool
	Findings checkFindings
}

// IntegrationCheck says when the integration was last checked by using it.
type IntegrationCheck struct {
	// CheckedAt is the last check that got an answer. It is omitted when none did.
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Answered is false when the last check got no answer, so that CheckedAt is from an earlier one.
	Answered bool `json:"answered"`
}

// connectionChecker uses a connection once. An error is a fault of the platform.
type connectionChecker interface {
	CheckConnection(ctx context.Context, tenantID, connection string) (connections.CheckResult, error)
}

// checkSchedule keeps when each connection is due.
type checkSchedule interface {
	// spreadChecks gives the checks that are long overdue a random time in the next interval.
	spreadChecks(ctx context.Context, interval time.Duration) error
	// trackChecks adds the targets that are new, each at a random time in the next interval.
	trackChecks(ctx context.Context, targets []checkTarget, interval time.Duration) error
	// claimCheck takes the check of targets that is due longest, and nil when none is due.
	claimCheck(ctx context.Context, targets []checkTarget, interval time.Duration) (*claimedCheck, error)
	// recordCheck writes the outcome unless the claim is not the last one any more.
	recordCheck(ctx context.Context, c claimedCheck, o checkOutcome) error
}

// IntegrationChecker checks the GitHub connections of every tenant. Any number of processes may run one.
type IntegrationChecker struct {
	integrations *IntegrationService
	schedule     checkSchedule
	gateway      connectionChecker
	logger       logging.Logger
}

// NewIntegrationChecker returns the checker of the integrations svc serves.
func NewIntegrationChecker(svc *IntegrationService, schedule checkSchedule, gateway connectionChecker, logger logging.Logger) *IntegrationChecker {
	return &IntegrationChecker{integrations: svc, schedule: schedule, gateway: gateway, logger: logger}
}

// Run checks what is due until ctx ends, one connection at a time.
func (c *IntegrationChecker) Run(ctx context.Context) {
	if err := c.schedule.spreadChecks(ctx, checkInterval); err != nil {
		c.warn(ctx, "spreading the overdue checks of integrations failed", err)
	}
	ticker := time.NewTicker(checkPoll)
	defer ticker.Stop()
	for {
		if err := c.pass(ctx); err != nil && ctx.Err() == nil {
			c.warn(ctx, "checking the integrations failed", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *IntegrationChecker) warn(ctx context.Context, msg string, err error) {
	c.logger.Warn(ctx, msg, logging.Field{Key: "error", Value: err.Error()})
}

// pass makes every check that is due now.
func (c *IntegrationChecker) pass(ctx context.Context) error {
	targets, err := c.targets()
	if err != nil || len(targets) == 0 {
		return err
	}
	if err := c.schedule.trackChecks(ctx, targets, checkInterval); err != nil {
		return err
	}
	for ctx.Err() == nil {
		claim, err := c.schedule.claimCheck(ctx, targets, checkInterval)
		if err != nil || claim == nil {
			return err
		}
		if err := c.check(ctx, *claim, targets); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// targets are the GitHub connections in service, of files and of the console.
func (c *IntegrationChecker) targets() ([]checkTarget, error) {
	entries, err := c.integrations.file.Entries()
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []checkTarget
	for _, e := range entries {
		if e.Provider == github.Provider && e.Connection != "" {
			out = append(out, checkTarget{TenantID: e.TenantID, UID: e.checkUID(), Connection: e.Connection})
		}
	}
	return out, nil
}

// checkUID names the integration in the checks.
func (e *integrationRegistryEntry) checkUID() string { return cmp.Or(e.UID, "name:"+e.Name) }

// check uses one connection and writes what came of it.
func (c *IntegrationChecker) check(ctx context.Context, claim claimedCheck, targets []checkTarget) error {
	connection := ""
	for _, t := range targets {
		if t.TenantID == claim.TenantID && t.UID == claim.UID {
			connection = t.Connection
		}
	}
	checkCtx, cancel := context.WithTimeout(ctx, integrationCheckTimeout)
	defer cancel()
	result, err := c.gateway.CheckConnection(checkCtx, claim.TenantID, connection)
	if err != nil {
		if ctx.Err() != nil {
			// The process stops. The next check is made by whoever runs then.
			return ctx.Err()
		}
		c.logger.Warn(ctx, "a connection could not be checked",
			logging.Field{Key: "tenant_id", Value: claim.TenantID},
			logging.Field{Key: "connection", Value: connection},
			logging.Field{Key: "error", Value: err.Error()},
		)
		result = connections.CheckResult{}
	}
	return c.schedule.recordCheck(ctx, claim, outcomeOf(claim, result, time.Now()))
}

// outcomeOf is what a check leaves behind. After a rate limit the next one waits until GitHub takes requests again,
// and twice as long for each limit in a row.
func outcomeOf(claim claimedCheck, result connections.CheckResult, now time.Time) checkOutcome {
	o := checkOutcome{Answered: answered(result), Findings: claim.Findings.with(result), Wait: checkInterval}
	if !result.RateLimited {
		return o
	}
	o.RateLimits = claim.RateLimits + 1
	for range min(o.RateLimits, 10) {
		o.Wait = min(o.Wait*2, maxCheckWait)
	}
	if result.RetryAt != nil {
		o.Wait = max(o.Wait, min(result.RetryAt.Sub(now), maxCheckWait))
	}
	return o
}

// answered reports whether the upstream told something: about the App, or that the clock is off, which leaves the App
// unknown. A right clock alone does not count, as the answer of an outage and of a rate limit has a date too. Neither
// does the comment token, which is also known when there is none.
func answered(result connections.CheckResult) bool {
	_, app := result.Parts[connections.CheckApp]
	return app || result.Parts[connections.CheckClock] != nil
}

// checkParts is the order in which the faults of a connection show.
var checkParts = []connections.CheckPart{connections.CheckApp, connections.CheckClock, connections.CheckCommentToken}

// shown is the check as the console reads it, nil before the first one.
func (c *integrationCheck) shown() *IntegrationCheck {
	if c == nil || c.Answered == nil {
		return nil
	}
	return &IntegrationCheck{CheckedAt: c.AnsweredAt, Answered: *c.Answered}
}

// fault is what the last checks agree on, nil when that is nothing. The first part at fault gives the reason.
func (c *integrationCheck) fault(now time.Time) *IntegrationFault {
	if c == nil {
		return nil
	}
	var out *IntegrationFault
	for _, part := range checkParts {
		finding, ok := c.Findings[part]
		if !ok || finding.Failures < checkFailures {
			continue
		}
		f := checkFault(part, finding.Fault, now)
		if out == nil {
			out = &f
			continue
		}
		out.Message += " " + f.Reason + ". " + f.Message
	}
	return out
}

// checkFault says a fault in words. None of them comes from GitHub's answer.
func checkFault(part connections.CheckPart, f connections.CheckFault, now time.Time) IntegrationFault {
	out := IntegrationFault{Kind: "failing"}
	switch f.Code {
	case connections.FaultAppGone:
		out.Reason = "GitHub does not know the App any more"
		out.Message = "The App or its installation was removed on GitHub. Install it again, or connect a new one."
	case connections.FaultAppSuspended:
		out.Reason = "The App is suspended on GitHub"
		out.Message = "Agents and tools get no access until an owner of the account lifts it in the settings of the installation."
	case connections.FaultKeyRefused:
		out.Reason = "GitHub refuses the App's key"
		out.Message = "The private key was deleted on GitHub, or it is not one of this App. Create a new key there and replace this one."
	case connections.FaultRightMissing:
		out.Reason = "The App lacks a permission"
		out.Message = "The installation on GitHub does not hold: " + strings.Join(f.Permissions, ", ") +
			". Add it in the settings of the App, and have an owner of the account accept it."
	case connections.FaultTokenRefused:
		out.Reason = "GitHub refuses the comment token"
		out.Message = "The token has expired or was revoked. Comments are not posted until it is replaced."
	case connections.FaultTokenExpiring:
		out = expiringToken(f, now)
	case connections.FaultClockOff:
		out.Reason = "The server's clock is " + clockWords(f.ClockSeconds)
		out.Message = "GitHub refuses requests of an App whose clock differs from its own. Set the clock of the host, for example with NTP."
	default:
		out.Reason = "GitHub refuses the App's requests"
		if part == connections.CheckCommentToken {
			out.Reason = "GitHub refuses the comment token's requests"
		}
		out.Message = fmt.Sprintf("GitHub answers them with status %d. The account may allow only some addresses, or a policy of it blocks them.", f.Status)
	}
	return out
}

// expiringToken counts the days on each read, since a check can be some minutes old.
func expiringToken(f connections.CheckFault, now time.Time) IntegrationFault {
	if f.ExpiresAt == nil || !f.ExpiresAt.After(now) {
		return IntegrationFault{Kind: "failing", Reason: "The comment token has expired", Message: "Comments are not posted until it is replaced."}
	}
	when := "in less than a day"
	if days := int(f.ExpiresAt.Sub(now).Hours() / 24); days >= 1 {
		when = "in " + countOf(days, "day")
	}
	return IntegrationFault{
		Kind: "expiring", Reason: "The comment token expires " + when,
		Message: "It ends on " + f.ExpiresAt.UTC().Format("2 January 2006 at 15:04 UTC") + ". Comments are not posted after that. Replace it before.",
	}
}

// clockWords is "12 minutes behind" or "2 hours ahead", rounded down.
func clockWords(seconds int) string {
	direction := "ahead"
	if seconds < 0 {
		direction, seconds = "behind", -seconds
	}
	if hours := seconds / 3600; hours >= 2 {
		return countOf(hours, "hour") + " " + direction
	}
	return countOf(max(seconds/60, 1), "minute") + " " + direction
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
