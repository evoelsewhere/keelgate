package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The rights in a factory write its agents of the mode, and no others. To move an agent takes the right in both.
func TestAgentWrites_InAFactory(t *testing.T) {
	const helps, docs = "factories:f-1:agents:delegated:write", "factories:f-2:agents:delegated:write"
	makes := func(mode IdentityMode, factory string) func(context.Context, *AgentTypeService) error {
		return func(ctx context.Context, s *AgentTypeService) error {
			_, err := s.CreateAgentType(ctx, CreateAgentTypeRequest{TenantID: "t1", Name: "New", Slug: "new", IdentityMode: mode, FactoryID: factory})
			return err
		}
	}
	edits := func(id string, req UpdateAgentTypeRequest) func(context.Context, *AgentTypeService) error {
		return func(ctx context.Context, s *AgentTypeService) error {
			req.ID = id
			_, err := s.UpdateAgentType(ctx, req)
			return err
		}
	}
	rename := UpdateAgentTypeRequest{Description: new("Answers.")}
	move := func(to string) UpdateAgentTypeRequest { return UpdateAgentTypeRequest{FactoryID: new(to)} }
	deletes := func(id string) func(context.Context, *AgentTypeService) error {
		return func(ctx context.Context, s *AgentTypeService) error { return s.DeleteAgentType(ctx, id) }
	}
	for name, tc := range map[string]struct {
		held  []string
		write func(context.Context, *AgentTypeService) error
		want  bool
	}{
		"makes one there":                      {[]string{helps}, makes(IdentityModeDelegated, "f-1"), true},
		"makes none elsewhere":                 {[]string{helps}, makes(IdentityModeDelegated, "f-2"), false},
		"makes none in General":                {[]string{helps, "factories:general:agents:delegated:write"}, makes(IdentityModeDelegated, "general"), false},
		"makes none of the other mode":         {[]string{helps}, makes(IdentityModeAutonomous, "f-1"), false},
		"makes one with the scope over all":    {[]string{"agents:types:delegated:write"}, makes(IdentityModeDelegated, "f-1"), true},
		"edits one there":                      {[]string{helps}, edits("in-1", rename), true},
		"edits none elsewhere":                 {[]string{helps}, edits("in-2", rename), false},
		"edits none in General":                {[]string{helps}, edits("free", rename), false},
		"edits none with the right to manage":  {[]string{"factories:f-1:manage"}, edits("in-1", rename), false},
		"moves with the right in both":         {[]string{helps, docs}, edits("in-1", move("f-2")), true},
		"moves none away to another's factory": {[]string{helps}, edits("in-1", move("f-2")), false},
		"moves none in from another's":         {[]string{docs}, edits("in-1", move("f-2")), false},
		"moves none to General":                {[]string{helps, docs}, edits("in-1", move("general")), false},
		"deletes one there":                    {[]string{helps}, deletes("in-1"), true},
		"deletes none elsewhere":               {[]string{helps}, deletes("in-2"), false},
	} {
		svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: tc.held})
		for id, factory := range map[string]string{"in-1": "f-1", "in-2": "f-2", "free": ""} {
			seedAgentType(t, repo, AgentType{ID: id, TenantID: "t1", Slug: id, IdentityMode: IdentityModeDelegated, State: AgentTypeStateActive, FactoryID: factory})
		}
		err := tc.write(withRunCallerCtx(t.Context(), "t1", "ann"), svc.at)
		if (err == nil) != tc.want || (err != nil && !errors.Is(err, ErrIdentityModeWriteForbidden)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Drafts belong to no factory yet, so a right in any lets a person use the builder.
func TestDrafts_NeedARightSomewhere(t *testing.T) {
	for scope, want := range map[string]bool{
		"agents:types:delegated:write":          true,
		"factories:f-1:agents:delegated:write":  true,
		"factories:f-1:agents:autonomous:write": true,
		"factories:f-1:manage":                  false,
		"factories:f-1:triggers:write":          false,
		"agents:types:coder:read":               false,
	} {
		err := NewAuthz(coversEvaluator{granted: []string{scope}}).checkDraftWrite(withRunCallerCtx(t.Context(), "t1", "ann"))
		if (err == nil) != want {
			t.Errorf("%s: %v", scope, err)
		}
	}
}

// Who manages the factory of an import syncs and disconnects it. What belongs to no factory takes its own right.
func TestImport_ApprovedByTheManagerOfItsFactory(t *testing.T) {
	h := newImports(t)
	imp := h.create(t, true)
	rights := []string{"factories:" + imp.ID + ":agents:autonomous:write", "factories:" + imp.ID + ":agents:delegated:write", "factories:" + imp.ID + ":triggers:write", "factories:" + imp.ID + ":manage"}
	for name, tc := range map[string]struct {
		held []string
		want bool
	}{
		"with environments":        {append([]string{"agents:environments:write"}, rights...), true},
		"without environments":     {rights, false},
		"of another factory":       {[]string{"agents:environments:write", "factories:other:agents:autonomous:write", "factories:other:triggers:write", "factories:other:manage"}, false},
		"without its agents":       {[]string{"agents:environments:write", rights[2], rights[3]}, false},
		"who may write everything": {[]string{"agents:types:write", "agents:environments:write", "triggers:write"}, true},
	} {
		h.callers = heldScopes(tc.held)
		held, err := h.approve(personContext(), "t-1", imp.ID, nil, imp.Items)
		if (err == nil) != tc.want || (err != nil && !errors.Is(err, errImportScopes)) {
			t.Errorf("%s: %q, %v", name, held, err)
		}
	}
	// A new import is in no factory yet.
	h.callers = heldScopes(append([]string{"agents:environments:write"}, rights...))
	if _, err := h.approve(personContext(), "t-1", "", nil, imp.Items); !errors.Is(err, errImportScopes) {
		t.Errorf("a new import = %v", err)
	}
	// The agents of the import are written under the same terms, and those of another import are not.
	for uid, want := range map[string]bool{declarative.RepositoryUID(imp.ID, declarative.KindAgents, "a"): true, declarative.RepositoryUID("other", declarative.KindAgents, "a"): false} {
		ctx := withDeclaredWrite(t.Context(), declarative.Item{TenantID: "t-1", UID: uid, Import: &declarative.ImportTerms{Ceiling: rights}})
		err := NewAuthz(coversEvaluator{}).checkAgentWriteIn(ctx, IdentityModeAutonomous, "")
		if (err == nil) != want {
			t.Errorf("%s: %v", uid, err)
		}
	}
}
