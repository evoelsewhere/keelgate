package agents

import (
	"errors"
	"testing"
)

// A schedule with a command first is refused at the limit before the command: it leaves no command to run.
func TestCheckFirst_TicketAtItsLimit(t *testing.T) {
	f, repo, _, _ := schedulerService(t)
	store, exec := &memoryChecks{repo: repo, checks: map[string]*storedCheck{}}, &checkExec{}
	f.run.SetChecks(store, exec)
	repo.createRunErr = &TicketLimitError{LimitUSD: 20}
	_, err := f.run.StartRun(triggerCtx(), StartRunRequest{
		AgentTypeID: "at-1", InitialMessage: "Handle the new tickets.", TriggerID: "trig-1", TriggerName: "hourly", TriggerKind: "scheduled",
		DeliveryID: "deliv-1", CheckFirst: &RunCheck{Command: "find-tickets"},
	})
	if _, held := errors.AsType[*TicketLimitError](err); !held {
		t.Errorf("StartRun = %v, want a TicketLimitError", err)
	}
	if len(store.checks) != 0 || len(exec.commands) != 0 || len(repo.runs) != 0 {
		t.Errorf("%d commands stored, %d run, %d runs stored; want none", len(store.checks), len(exec.commands), len(repo.runs))
	}
}
