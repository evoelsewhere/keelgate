package agents

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// failedByTrigger seeds a failed run a trigger started for an outside account, with a message that tagged a run.
func (m *mentionFixture) failedByTrigger(t *testing.T, message string, mentions ...Mention) string {
	t.Helper()
	id := m.seedRun(t, mentionAgentID, "trigger:trig-1", RunStateFailed, "review")
	r := m.repo.runs[id]
	r.InitialMessage, r.InitialTagged = message, ""
	if len(mentions) > 0 {
		r.InitialTagged = "[Tagged in this message]\n- secret: a run the starter could read"
	}
	r.StartedBy = &StartedByTrigger{TriggerID: "trig-1", TriggerName: "Review", DeliveryID: "deliv-1",
		Sender: &RunSender{ExternalID: "42", UserID: "user:9", Match: "link", Provider: "github"}}
	r.CausedBy, r.ChainDepth, r.TriggerIDs = "11111111-1111-1111-1111-111111111111", 4, []string{"trig-1"}
	payload, err := json.Marshal(humanMessagePayload{Content: message, Mentions: mentions})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.repo.AppendRunEvent(context.Background(), RunEvent{RunID: id, EventType: eventHumanMessage, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRunAgain_BelongsToThePersonWhoAsked(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "Review the change")

	run, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil {
		t.Fatalf("RunAgain: %v", err)
	}
	stored := m.repo.runs[run.ID]
	if stored.InitialMessage != "Review the change" || stored.AgentTypeID != mentionAgentID || stored.RerunOf != first || stored.State != RunStatePending {
		t.Errorf("run = %+v", stored)
	}
	if stored.CreatedBy != "user:1" || stored.StartedBy != nil {
		t.Errorf("created_by = %q, started_by = %+v; want the person and no trigger", stored.CreatedBy, stored.StartedBy)
	}
	if stored.CausedBy != "" || stored.ChainDepth != 0 || len(stored.TriggerIDs) != 0 {
		t.Errorf("the event chain was taken over: %q %d %v", stored.CausedBy, stored.ChainDepth, stored.TriggerIDs)
	}
	if stored.LinkRunID != first {
		t.Errorf("link run = %q, want the first run, so both share a link chain", stored.LinkRunID)
	}
	var p humanMessagePayload
	if err := json.Unmarshal(m.repo.events[run.ID][0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Sender == nil || p.Sender.ID != "user:1" {
		t.Errorf("sender = %+v, want the person who asked", p.Sender)
	}
}

func TestRunAgain_Refused(t *testing.T) {
	person := startCtx()
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		scopes []string
		change func(*Run)
		want   error
	}{
		{name: "an agent", ctx: withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeAgent, "agent:bot"), want: ErrRunAgainRefused},
		{name: "a trigger", ctx: withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeService, "trigger:trig-1"), want: ErrRunAgainRefused},
		{name: "an agent that acts for a person", ctx: policy.WithDelegation(person, &policy.DelegationClaims{}), want: ErrRunAgainRefused},
		{name: "another tenant", ctx: withPrincipalCtx(context.Background(), "t2", token.PrincipalTypeHuman, "user:1"), want: ErrNotFound},
		{name: "no right to read the run", ctx: person, scopes: []string{"agents:runs:write"}, want: ErrNotFound},
		{name: "no right to start the agent now", ctx: person, scopes: []string{"agents:runs:read"}, want: ErrForbidden},
		{name: "still active", ctx: person, change: func(r *Run) { r.State = RunStateActive }, want: ErrRunNotFailed},
		{name: "stopped by a person", ctx: person, change: func(r *Run) { r.State = RunStateTerminated }, want: ErrRunNotFailed},
		{name: "budget spent", ctx: person, change: func(r *Run) { r.State = RunStateBudgetExhausted }, want: ErrRunNotFailed},
		{name: "no first message", ctx: person, change: func(r *Run) { r.InitialMessage = "" }, want: ErrNoFirstMessage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scopes := tc.scopes
			if scopes == nil {
				scopes = mentionScopes
			}
			m := newMentionFixture(t, scopes...)
			first := m.failedByTrigger(t, "Review the change")
			if tc.change != nil {
				tc.change(m.repo.runs[first])
			}
			if _, err := m.f.run.RunAgain(tc.ctx, first); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if len(m.repo.runs) != 1 {
				t.Errorf("runs = %d, want no new one", len(m.repo.runs))
			}
		})
	}
}

// The block of a tag may hold parts of a run that the person who asks may not read, so it is made again for them.
func TestRunAgain_TagsAreLookedUpAgain(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "use @jira", mention(MentionTool, "mcp:jira", "jira"))
	run, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil {
		t.Fatalf("RunAgain: %v", err)
	}
	if got := m.repo.runs[run.ID].InitialTagged; strings.Contains(got, "secret") || !strings.Contains(got, "the MCP server jira") {
		t.Errorf("block = %q", got)
	}

	hidden := m.failedByTrigger(t, "like @other", mention(MentionRun, "33333333-3333-3333-3333-333333333333", "other"))
	var refused *MentionError
	if _, err := m.f.run.RunAgain(startCtx(), hidden); !errors.As(err, &refused) || refused.Mention.Label != "other" {
		t.Errorf("err = %v, want the tag that is not found", err)
	}

	// The tags were lost with the first message's event. The text alone would name things the agent is told nothing of.
	lost := m.failedByTrigger(t, "use @jira", mention(MentionTool, "mcp:jira", "jira"))
	m.repo.events[lost] = nil
	if _, err := m.f.run.RunAgain(startCtx(), lost); !errors.Is(err, ErrNoFirstMessage) {
		t.Errorf("err = %v, want ErrNoFirstMessage", err)
	}
}

// The run keeps its first message without its record. What the message tags is gone, so such a run is refused and says why.
func TestRunAgain_RecordDeleted(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	forget := func(id string) {
		m.repo.runs[id].RecordDeletedAt, m.repo.runs[id].RecordKeptDays = new(time.Now()), 30
		m.repo.events[id] = nil
	}
	plain := m.failedByTrigger(t, "Review the change")
	forget(plain)
	run, err := m.f.run.RunAgain(startCtx(), plain)
	if err != nil {
		t.Fatalf("RunAgain: %v", err)
	}
	if got := m.repo.runs[run.ID].InitialMessage; got != "Review the change" {
		t.Errorf("first message = %q, want the one of the first run", got)
	}

	tagged := m.failedByTrigger(t, "use @jira", mention(MentionTool, "mcp:jira", "jira"))
	forget(tagged)
	_, err = m.f.run.RunAgain(startCtx(), tagged)
	if !errors.Is(err, ErrRunRecordDeleted) {
		t.Fatalf("err = %v, want ErrRunRecordDeleted", err)
	}
	if apiErr, logged := runAgainError(err); apiErr.StatusCode != http.StatusConflict || logged != nil || !strings.Contains(apiErr.Message, "were deleted") {
		t.Errorf("answer = %+v, %v; want a conflict that says why", apiErr, logged)
	}
}

func TestRunAgain_DelegatedRunOfSomebodyElse(t *testing.T) {
	f, repo, _, _ := newTestService(t)
	at := seedDelegatedAgentType(t, repo, "at-1", "t1", "helper")
	repo.runs["r1"] = &Run{ID: "r1", TenantID: "t1", AgentTypeID: at.ID, State: RunStateFailed, CreatedBy: "user:2",
		IdentityMode: IdentityModeDelegated, InitialMessage: "Send my report"}
	if _, err := f.run.RunAgain(startCtx(), "r1"); !errors.Is(err, ErrRunAgainStarterOnly) {
		t.Errorf("err = %v, want ErrRunAgainStarterOnly", err)
	}
	if len(repo.runs) != 1 {
		t.Errorf("runs = %d, want no new one", len(repo.runs))
	}
}

// The chosen model is the first starter's choice. Whoever asks must be allowed to use it too.
func TestRunAgain_ChosenModel(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "Review the change")
	r := m.repo.runs[first]
	r.ModelID, r.modelChoice, r.ModelChosen = "anthropic/other-model", choiceModel, true
	if _, err := m.f.run.RunAgain(startCtx(), first); !errors.Is(err, ErrRunModelNotHeld) {
		t.Errorf("err = %v, want ErrRunModelNotHeld", err)
	}
	r.ModelID, r.modelChoice, r.ReasoningEffort = "anthropic/recorded-at-start", choiceEffort, "high"
	run, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil {
		t.Fatalf("RunAgain: %v", err)
	}
	if got := m.repo.runs[run.ID]; got.modelChoice != choiceEffort || got.ReasoningEffort != "high" || got.ModelID != "" {
		t.Errorf("choice = %q %q %q, want the effort alone", got.modelChoice, got.ReasoningEffort, got.ModelID)
	}
}

func TestRunAgain_SecondPressOpensTheSameRun(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "Review the change")
	one, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil {
		t.Fatalf("RunAgain: %v", err)
	}
	two, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil || two.ID != one.ID || !two.AlreadyStarted {
		t.Fatalf("second press = %+v, %v; want run %s", two, err, one.ID)
	}
	m.repo.runs[one.ID].State = RunStateFailed
	three, err := m.f.run.RunAgain(startCtx(), first)
	if err != nil || three.ID == one.ID || three.AlreadyStarted {
		t.Fatalf("after it ended = %+v, %v; want a new run", three, err)
	}
}

func TestHandleRunAgain_Statuses(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "Review the change")
	active := m.seedRun(t, mentionAgentID, "user:1", RunStateActive, "now")
	c := &Controller{runs: m.f.run, logger: m.f.run.logger}
	post := func(ctx context.Context, id string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/runs/"+id+"/run-again", nil)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		c.handleRunAgain(w, r)
		return w
	}
	agent := withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeAgent, "agent:bot")
	for _, tc := range []struct {
		name string
		ctx  context.Context
		id   string
		want int
	}{
		{"new", startCtx(), first, http.StatusCreated},
		{"open already", startCtx(), first, http.StatusOK},
		{"not failed", startCtx(), active, http.StatusConflict},
		{"unknown", startCtx(), "44444444-4444-4444-4444-444444444444", http.StatusNotFound},
		{"an agent", agent, first, http.StatusForbidden},
	} {
		if w := post(tc.ctx, tc.id); w.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, w.Code, w.Body, tc.want)
		}
	}
}

func triggerCtx() context.Context {
	return withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeService, "trigger:trig-1")
}

func rerunReq(first string) StartRunRequest {
	return StartRunRequest{AgentTypeID: mentionAgentID, TriggerID: "trig-1", TriggerName: "Review", TriggerKind: "webhook",
		DeliveryID: "deliv-1", RerunOf: first, InitialMessage: "a text of the request"}
}

func TestStartRun_RerunOfALostRun(t *testing.T) {
	m := newMentionFixture(t, mentionScopes...)
	first := m.failedByTrigger(t, "Review the change")

	run, err := m.f.run.StartRun(triggerCtx(), rerunReq(first))
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	got, was := m.repo.runs[run.ID], m.repo.runs[first]
	if got.InitialMessage != "Review the change" || got.RerunOf != first || got.LinkRunID != first || got.CreatedBy != "trigger:trig-1" {
		t.Errorf("run = %+v", got)
	}
	if by := got.StartedBy; by == nil || by.DeliveryID != "deliv-1" || by.Sender == nil || by.Sender.ExternalID != "42" {
		t.Errorf("started_by = %+v, want the first run's delivery and sender", by)
	}
	if got.CausedBy != was.CausedBy || got.ChainDepth != was.ChainDepth {
		t.Errorf("chain = %q %d, want the first run's, so the loop guards still count", got.CausedBy, got.ChainDepth)
	}

	// The same start once more, as after a restart of the trigger service, finds the run.
	again, err := m.f.run.StartRun(triggerCtx(), rerunReq(first))
	if err != nil || again.ID != run.ID || !again.AlreadyStarted {
		t.Errorf("repeated start = %+v, %v; want run %s", again, err, run.ID)
	}

	// The second run is lost too. Nothing starts a third.
	m.repo.runs[run.ID].State = RunStateFailed
	if _, err := m.f.run.StartRun(triggerCtx(), rerunReq(run.ID)); !errors.Is(err, ErrRerunRefused) {
		t.Errorf("rerun of the second run: %v, want ErrRerunRefused", err)
	}
	if again, err = m.f.run.StartRun(triggerCtx(), rerunReq(first)); err != nil || again.ID != run.ID {
		t.Errorf("rerun of the first run after the second = %+v, %v; want run %s", again, err, run.ID)
	}
}

func TestStartRun_RerunRefused(t *testing.T) {
	other := withPrincipalCtx(context.Background(), "t1", token.PrincipalTypeService, "trigger:trig-2")
	for name, tc := range map[string]struct {
		ctx    context.Context
		change func(*mentionFixture, *Run, *StartRunRequest)
		want   error
	}{
		"a person":                            {startCtx(), nil, ErrRunAgainRefused},
		"another trigger":                     {other, func(_ *mentionFixture, _ *Run, r *StartRunRequest) { r.TriggerID = "trig-2" }, ErrRerunRefused},
		"another trigger that names this one": {other, nil, ErrTriggerAttributionRefused},
		"another delivery":                    {triggerCtx(), func(_ *mentionFixture, _ *Run, r *StartRunRequest) { r.DeliveryID = "deliv-2" }, ErrRerunRefused},
		"another agent":                       {triggerCtx(), func(_ *mentionFixture, _ *Run, r *StartRunRequest) { r.AgentTypeID = otherAgentID }, ErrRerunRefused},
		"another tenant's run":                {triggerCtx(), func(_ *mentionFixture, first *Run, _ *StartRunRequest) { first.TenantID = "t2" }, ErrRerunRefused},
		"stopped by a person":                 {triggerCtx(), func(_ *mentionFixture, first *Run, _ *StartRunRequest) { first.State = RunStateTerminated }, ErrRerunRefused},
		"a later message": {triggerCtx(), func(m *mentionFixture, first *Run, _ *StartRunRequest) {
			m.repo.messages = append(m.repo.messages, RunMessage{RunID: first.ID, Content: "and now this"})
		}, ErrRerunRefused},
		// Whether it got a later message is not known without its record.
		"its record was deleted": {triggerCtx(), func(_ *mentionFixture, first *Run, _ *StartRunRequest) { first.RecordDeletedAt = new(time.Now()) }, ErrRerunRefused},
		"a person runs it again": {triggerCtx(), func(m *mentionFixture, first *Run, _ *StartRunRequest) {
			if _, err := m.f.run.RunAgain(startCtx(), first.ID); err != nil {
				t.Fatal(err)
			}
		}, ErrRunAgainOpen},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMentionFixture(t, mentionScopes...)
			first := m.failedByTrigger(t, "Review the change")
			req := rerunReq(first)
			if tc.change != nil {
				tc.change(m, m.repo.runs[first], &req)
			}
			before := len(m.repo.runs)
			if _, err := m.f.run.StartRun(tc.ctx, req); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if len(m.repo.runs) != before {
				t.Error("a run was created")
			}
		})
	}
}
