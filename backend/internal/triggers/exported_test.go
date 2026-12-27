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
		var got v1alpha1.TriggerSpec
		if err = json.Unmarshal(out.Spec, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s came back as %s, %v", name, out.Spec, err)
		}
		said(reflect.ValueOf(want), "", set)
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
