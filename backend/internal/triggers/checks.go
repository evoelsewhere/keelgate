package triggers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// A schedule with a command that runs before its agent. keelgate-agents runs it, in the sandbox of the run that would
// follow. The outcome of the delivery is settled when it says how the command ended.

const (
	// maxCheckCommandBytes and maxCheckTimeoutSeconds are the limits keelgate-agents holds a command to.
	maxCheckCommandBytes   = 8 << 10
	maxCheckTimeoutSeconds = 600
)

// Reasons recorded on a delivery whose command did not start the agent.
const (
	reasonNoWork      = "checked, no work: the schedule's command printed nothing"
	reasonCheckFailed = "the schedule's command failed; its run says how it ended"
)

var (
	errCheckRouted = fmt.Errorf("%w: schedule_config.command needs one agent: a model would have to choose between several before there is work", ErrValidation)
	// ErrCheckPerson refuses anyone but a person who sets the command a schedule runs first.
	ErrCheckPerson = errors.New("only a person can set the command that a schedule runs first")
	// ErrCheckNeedsEdit refuses a person who may run the agent and not change it: a command does not ask the agent.
	ErrCheckNeedsEdit = errors.New("the command that a schedule runs first needs the right to change the agent")
)

// command is the command that runs first, empty for none.
func (sc *ScheduleConfig) command() string {
	if sc == nil {
		return ""
	}
	return deref(sc.Command)
}

// withCommandOf is the schedule of an edit: one that does not name a command keeps the stored one, so that a client
// that does not know commands cannot drop it by editing the times. An empty command removes it.
func (sc ScheduleConfig) withCommandOf(stored *ScheduleConfig) *ScheduleConfig {
	if sc.Command == nil && stored.command() != "" {
		sc.Command = stored.Command
		if sc.CommandTimeoutSeconds == 0 {
			sc.CommandTimeoutSeconds = stored.CommandTimeoutSeconds
		}
	}
	if sc.command() == "" {
		sc.Command = nil
	}
	return &sc
}

// validateCheck checks the command of a schedule.
func validateCheck(sc *ScheduleConfig) error {
	command := sc.command()
	switch {
	case command == "":
		if sc.CommandTimeoutSeconds != 0 {
			return fmt.Errorf("%w: schedule_config.command_timeout_seconds needs a command", ErrValidation)
		}
		return nil
	case strings.TrimSpace(command) == "" || strings.ContainsRune(command, 0):
		return fmt.Errorf("%w: schedule_config.command is empty or holds a NUL", ErrValidation)
	case len(command) > maxCheckCommandBytes:
		return fmt.Errorf("%w: schedule_config.command must be %d bytes or fewer", ErrValidation, maxCheckCommandBytes)
	case sc.CommandTimeoutSeconds < 0 || sc.CommandTimeoutSeconds > maxCheckTimeoutSeconds:
		return fmt.Errorf("%w: schedule_config.command_timeout_seconds must be between 1 and %d", ErrValidation, maxCheckTimeoutSeconds)
	}
	return nil
}

// checksFirst reports whether a command runs before the trigger's agent.
func (t *Trigger) checksFirst() bool {
	return t.Kind == KindScheduled && t.ScheduleConfig.command() != ""
}

// checkFirst is the command for keelgate-agents, nil for a trigger without one.
func (t *Trigger) checkFirst() *agentsclient.RunCheck {
	if !t.checksFirst() {
		return nil
	}
	return &agentsclient.RunCheck{Command: t.ScheduleConfig.command(), TimeoutSeconds: t.ScheduleConfig.CommandTimeoutSeconds}
}

// authorizeCheck holds whoever sets a trigger's command, or gives the command another agent, to the right to change
// that agent. before is the stored trigger, nil for a new one.
func (s *TriggerService) authorizeCheck(ctx context.Context, claims *token.PlatformClaims, before, after *Trigger) error {
	if !after.checksFirst() {
		return nil
	}
	if after.TargetKind == TargetKindRouted {
		return errCheckRouted
	}
	if before != nil && before.checksFirst() && before.AgentTypeID == after.AgentTypeID &&
		before.ScheduleConfig.command() == after.ScheduleConfig.command() {
		return nil
	}
	if requireMessagePerson(ctx, claims) != nil {
		return ErrCheckPerson
	}
	at, err := s.agents.GetAgentType(ctx, callerOf(ctx), after.AgentTypeID)
	if err != nil {
		return fmt.Errorf("read the agent of a schedule's command: %w", err)
	}
	if !at.CanEdit {
		return ErrCheckNeedsEdit
	}
	return nil
}

// checkedRun is a run whose command came to an end.
type checkedRun struct {
	RunID, TenantID, TriggerID, TriggerName, DeliveryID string
}

// checkStore settles the outcome of a delivery whose command came to an end.
type checkStore interface {
	// SettleCheck replaces the outcome that a delivery's run started with status, and reports whether it did. An
	// outcome settled before stays. One that was not recorded yet, since its dispatcher died, is written.
	SettleCheck(ctx context.Context, run checkedRun, status, reason string) (changed bool, err error)
}

// settleCheck settles the delivery of a schedule's command when the event says how the command ended. An error means
// the event must be read again. An event read twice changes and counts nothing the second time.
func (s *Service) settleCheck(ctx context.Context, head eventHead, envelope []byte) error {
	typ := events.Type(head.Type)
	if typ != events.RunNoWork && typ != events.RunFailed && typ != events.RunStarted {
		return nil
	}
	var ev struct {
		Data struct {
			Entity events.RunPayload `json:"entity"`
		} `json:"data"`
	}
	if json.Unmarshal(envelope, &ev) != nil {
		return nil
	}
	run := ev.Data.Entity
	switch {
	case run.TriggerID == "" || run.DeliveryID == "":
	case typ == events.RunNoWork:
		return s.settleEnd(ctx, head.Tenant, run, RunStatusNoWork, reasonNoWork)
	case typ == events.RunFailed && run.Error == events.RunErrorCheckFailed:
		return s.settleEnd(ctx, head.Tenant, run, RunStatusFailed, reasonCheckFailed)
	case typ == events.RunStarted:
		// The command found work, which is the success that a start is for any other trigger.
		if t, err := s.triggerOf(ctx, head.Tenant, run); err != nil || t == nil {
			return err
		} else if t.checksFirst() {
			s.noteSuccess(ctx, *t)
		}
	}
	return nil
}

// triggerOf is the trigger that started the run, nil when it is gone.
func (s *Service) triggerOf(ctx context.Context, tenantID string, run events.RunPayload) (*Trigger, error) {
	t, err := s.repo.GetTrigger(ctx, tenantID, run.TriggerID)
	if errors.Is(err, ErrTriggerNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the trigger of a command: %w", err)
	}
	return t, nil
}

// settleEnd settles a delivery whose agent did not start, and counts that toward the trigger's automatic pause.
func (s *Service) settleEnd(ctx context.Context, tenantID string, run events.RunPayload, status, reason string) error {
	t, err := s.triggerOf(ctx, tenantID, run)
	if err != nil {
		return err
	}
	settled := checkedRun{RunID: run.ID, TenantID: tenantID, TriggerID: run.TriggerID, DeliveryID: run.DeliveryID}
	if t != nil {
		settled.TriggerName = t.Name
	}
	// The delivery of a trigger that is gone still must not name a run that is.
	changed, err := s.repo.SettleCheck(ctx, settled, status, reason)
	if err != nil || !changed || t == nil {
		return err
	}
	s.outcomes.count(ctx, &DeliveryRun{TenantID: t.TenantID, TriggerID: t.ID, Status: status})
	switch {
	case status == RunStatusNoWork:
		s.noteSuccess(ctx, *t)
	case !run.CutOff:
		// What the platform cut off says nothing about the command.
		s.countFailure(ctx, *t)
	}
	s.logger.Info(ctx, "settled a schedule's command", logging.Field{Key: "trigger_id", Value: t.ID},
		logging.Field{Key: "delivery_id", Value: run.DeliveryID}, logging.Field{Key: "status", Value: status})
	return nil
}

// authorizeCheckEdit is authorizeCheck for an edit whose new target is not on t yet.
func (s *TriggerService) authorizeCheckEdit(ctx context.Context, claims *token.PlatformClaims, before, t *Trigger, req UpdateTriggerRequest) error {
	after := *t
	if req.AgentTypeID != nil {
		after.AgentTypeID = *req.AgentTypeID
	}
	if req.TargetKind != nil {
		after.TargetKind = *req.TargetKind
	}
	return s.authorizeCheck(ctx, claims, before, &after)
}
