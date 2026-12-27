package triggers

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
)

// said notes every field that a value sets, as "Routing.Model.Family".
func said(v reflect.Value, at string, out map[string]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			out[at] = true
			said(v.Elem(), at, out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			said(v.Field(i), strings.TrimPrefix(at+"."+v.Type().Field(i).Name, "."), out)
		}
	case reflect.Slice:
		for i := range v.Len() {
			out[at] = true
			said(v.Index(i), at, out)
		}
	default:
		if !v.IsZero() {
			out[at] = true
		}
	}
}

// names lists every field of a spec in the same way.
func names(t reflect.Type, at string, out map[string]bool) {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		out[at] = true
		names(t.Elem(), at, out)
	case reflect.Struct:
		for f := range t.Fields() {
			names(f.Type, strings.TrimPrefix(at+"."+f.Name, "."), out)
		}
	default:
		out[at] = true
	}
}

// Each trigger comes back as it was declared, and together they set every field of a Trigger, so that one which is added and
// forgotten in the export fails here.
func TestExport_SaysEveryFieldOfATrigger(t *testing.T) {
	_, deps, _ := messageDeps(t)
	deps.agents.atSlugs = map[string]string{"at-1": "code-reviewer", "at-2": "fixer"}
	owned := sourceItem(t, "uid-1", ProviderGitHub, "s3cret")
	owned.Name, owned.Integration = "github-owned", "github-acme"
	own := mustApply(t, deps.sources, owned, declarative.OutcomeProjected)
	plain := projectedSource(t, deps, "uid-2")
	alerts := sourceItem(t, "uid-3", ProviderAlertmanager, "s3cret-s3cret-s3cret-s3cret-s3cret")
	alerts.Name = "alerts"
	alert := mustApply(t, deps.sources, alerts, declarative.OutcomeProjected)

	model := v1alpha1.ModelRef{Family: "liquid", Name: "d1"}
	specs := map[string]v1alpha1.TriggerSpec{
		"webhook": {
			Kind: KindWebhook, Source: "github-org", EventType: "issues", Match: map[string][]string{"action": {"opened"}}, MatchContains: map[string][]string{"issue.title": {"bug"}},
			SenderRestriction: &v1alpha1.SenderRestriction{IDs: []string{"42"}, Roles: []string{"OWNER"}},
			Agent:             "code-reviewer", PromptTemplate: "Look", MaxParallel: new(int16(3)), Overflow: new("refuse"), MaxQueueDepth: new(int16(7)), TimeoutSeconds: new(int16(45)),
			IdleTimeoutSecs: new(600), DedupeEnabled: new(false), AutopauseEnabled: new(false), RunAgainOnLoss: new(true), Enabled: true,
		},
		"integration": {Kind: KindWebhook, Integration: "github-acme", EventType: "issues", Agent: "fixer", PromptTemplate: "Look", Coalesce: &v1alpha1.Coalesce{Key: "{{ payload.issue.number }}", WindowSeconds: 30}},
		"alert":       {Kind: KindWebhook, Source: "alerts", EventType: "alert.firing", AlertOver: "tell", Agent: "fixer", PromptTemplate: "Look", Enabled: true},
		"schedule":    {Kind: KindScheduled, Schedule: &v1alpha1.Schedule{CronExpression: "0 9 * * 1", Timezone: "Asia/Bangkok", CatchUp: true}, Agent: "fixer", PromptTemplate: "Go", Enabled: true},
		"manual": {Kind: KindManual, Agent: "fixer", PromptTemplate: "{{ inputs.size }}", Enabled: true, Manual: &v1alpha1.Manual{Inputs: []v1alpha1.ManualInput{
			{Name: "size", Type: "choice", Label: "Size", Description: "How big", Required: true, Default: "s", Choices: []string{"s", "m"}}}}},
		"event":   {Kind: KindEvent, EventType: "agents.run.failed.v1", IgnoreOwnRuns: new(false), Agent: "fixer", PromptTemplate: "Go", Enabled: true},
		"message": {Kind: KindEvent, EventType: "agents.run.failed.v1", Message: &v1alpha1.Message{Slack: v1alpha1.SlackMessage{Integration: "team-slack", Channel: "C0123456789"}}, Enabled: true},
		"routed": {Kind: KindWebhook, Source: "github-org", EventType: "issues", PromptTemplate: "Go", Enabled: true, Routing: &v1alpha1.Routing{
			Candidates: []string{"code-reviewer", "fixer"}, Model: model, Router: "decision", Confidence: "strict", Fallback: "fixer", JoinRuns: new(true), JoinKey: "{{ payload.issue.number }}"}},
		"several": {Kind: KindWebhook, Source: "github-org", EventType: "issues", PromptTemplate: "Go", Enabled: true, Routing: &v1alpha1.Routing{
			Candidates: []string{"code-reviewer", "fixer"}, Model: model, Router: "decision", Confidence: "balanced", Multiple: true, JoinRuns: new(false)}},
	}
	set := map[string]bool{}
	for name, want := range specs {
		refs := agentRefs(plain.ID)
		refs[declarative.RefSource("alerts")], refs[declarative.RefSource("github-owned")] = alert.ID, own.ID
		declared := want
		if want.Integration != "" {
			// What the config command does before it sends the trigger.
			declared.Integration, declared.Source = "", "github-owned"
		}
		item := triggerItem(t, "uid-"+name, declared, refs)
		item.Name = name
		res := mustApply(t, deps.triggers, item, declarative.OutcomeProjected)
		out, err := deps.triggers.Export(t.Context(), testTenant, res.ID)
		if err != nil || out.Name != name || out.Unsaid != "" {
			t.Errorf("%s = %+v, %v", name, out, err)
			continue
		}
		if strings.Contains(string(out.Spec), `"enabled"`) {
			t.Errorf("%s says whether it is on: %s", name, out.Spec)
		}
		said(reflect.ValueOf(want), "", set)
		var got v1alpha1.TriggerSpec
		want.Enabled = false
		if err = json.Unmarshal(out.Spec, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s came back as %s, %v", name, out.Spec, err)
		}
	}
	all := map[string]bool{}
	names(reflect.TypeFor[v1alpha1.TriggerSpec](), "", all)
	// An import may not bring these two: see unsaidOf.
	delete(all, "Schedule.Command")
	delete(all, "Schedule.CommandTimeoutSeconds")
	for field := range all {
		if !set[field] {
			t.Errorf("no trigger here sets %s", field)
		}
	}
	if _, err := deps.triggers.Export(t.Context(), testTenant, "gone"); !errors.Is(err, declarative.ErrNoItem) {
		t.Errorf("a trigger that is gone = %v", err)
	}
}

func TestExport_WhatAFileCannotSay(t *testing.T) {
	for says, tr := range map[string]*Trigger{
		"source was deleted": {SourceMissing: true},
		"runs a command":     {ScheduleConfig: &ScheduleConfig{Command: new("make check")}},
		"web address":        {Message: &MessageTarget{Channel: MessageWebhook}},
		"":                   {Message: &MessageTarget{Channel: MessageSlack}},
	} {
		if got := unsaidOf(tr); !strings.Contains(got, says) || (says == "") != (got == "") {
			t.Errorf("%q = %q", says, got)
		}
	}
}

func TestChange_OfATrigger(t *testing.T) {
	_, deps, _ := messageDeps(t)
	src := projectedSource(t, deps, "uid-1")
	spec := webhookSpec("code-reviewer")
	spec.Match = map[string][]string{"action": {"opened"}}
	res := mustApply(t, deps.triggers, triggerItem(t, "uid-2", spec, agentRefs(src.ID)), declarative.OutcomeProjected)
	agents := map[string]string{"at-1": "code-reviewer", "at-2": "fixer"}
	for name, tc := range map[string]struct {
		request, says string
		change        func(*v1alpha1.TriggerSpec)
	}{
		"its text": {`{"prompt_template":"Look again"}`, "", func(s *v1alpha1.TriggerSpec) { s.PromptTemplate = "Look again" }},
		"its filters": {`{"match_condition":{"action":["closed"]},"match_contains":{"title":["bug"]}}`, "", func(s *v1alpha1.TriggerSpec) {
			s.Match, s.MatchContains = map[string][]string{"action": {"closed"}}, map[string][]string{"title": {"bug"}}
		}},
		"its agent": {`{"agent_type_id":"at-2"}`, "", func(s *v1alpha1.TriggerSpec) { s.Agent = "fixer" }},
		"its limits": {`{"max_parallel":3,"idle_timeout_secs":60}`, "", func(s *v1alpha1.TriggerSpec) {
			s.MaxParallel, s.IdleTimeoutSecs = new(int16(3)), new(60)
		}},
		"to a choice": {`{"target_kind":"routed","routing":{"candidates":["at-1","at-2"],"model":"liquid/d1","confidence":"balanced","fallback_agent_type_id":"at-2","join_runs":false}}`, "", func(s *v1alpha1.TriggerSpec) {
			s.Agent, s.Routing = "", &v1alpha1.Routing{Candidates: []string{"code-reviewer", "fixer"}, Model: v1alpha1.ModelRef{Family: "liquid", Name: "d1"}, Router: "decision", Confidence: "balanced", Fallback: "fixer", JoinRuns: new(false)}
		}},
		"an agent of another factory": {`{"agent_type_id":"at-9"}`, "same repository", nil},
		"its name":                    {`{"name":"other"}`, "Rename it there", nil},
		"turned off":                  {`{"enabled":false}`, "turned on and off here", nil},
		"a wrong limit":               {`{"max_parallel":99}`, "max_parallel", nil},
		"to a web address":            {`{"target_kind":"message","message":{"channel":"webhook","url":"https://example.com/x"}}`, "", nil},
		"no update":                   {`[]`, "not an update of a trigger", nil},
	} {
		out, err := deps.triggers.Change(t.Context(), testTenant, res.ID, declarative.Change{Request: json.RawMessage(tc.request), Agents: agents})
		if err != nil || (tc.change == nil) != (out.Problem != "") || !strings.Contains(out.Problem, tc.says) {
			t.Errorf("%s: %+v, %v", name, out, err)
			continue
		}
		if tc.change == nil {
			continue
		}
		spec.Enabled = false
		want := spec
		tc.change(&want)
		var before, after v1alpha1.TriggerSpec
		if err = errors.Join(json.Unmarshal(out.Before.Spec, &before), json.Unmarshal(out.After.Spec, &after)); err != nil || !reflect.DeepEqual(before, spec) || !reflect.DeepEqual(after, want) {
			t.Errorf("%s: %s, %v", name, out.After.Spec, err)
		}
	}
	if tr, err := deps.repo.GetTrigger(t.Context(), testTenant, res.ID); err != nil || tr.PromptTemplate != spec.PromptTemplate || tr.AgentTypeID != "at-1" {
		t.Errorf("the trigger changed: %+v, %v", tr, err)
	}
	if _, err := deps.triggers.Change(t.Context(), testTenant, "gone", declarative.Change{Request: json.RawMessage(`{}`)}); !errors.Is(err, declarative.ErrNoItem) {
		t.Errorf("a trigger that is gone = %v", err)
	}
}
