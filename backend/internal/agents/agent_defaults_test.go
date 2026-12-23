package agents

import (
	"context"
	"errors"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

type fakeAgentDefaults struct{ saved map[string]AgentDefaults }

func (f fakeAgentDefaults) GetAgentDefaults(_ context.Context, tenantID string) (AgentDefaults, error) {
	if d, ok := f.saved[tenantID]; ok {
		return d, nil
	}
	return AgentDefaults{RepositoryContent: true}, nil
}

func (f fakeAgentDefaults) PutAgentDefaults(_ context.Context, tenantID string, d AgentDefaults) error {
	f.saved[tenantID] = d
	return nil
}

func TestAgentDefaultsService(t *testing.T) {
	for name, tc := range map[string]struct {
		scopes []string
		locked lockedTenants
		want   error
	}{
		"writes":    {scopes: []string{"agents:types:read", "agents:types:write"}},
		"read only": {scopes: []string{"agents:types:read"}, want: ErrForbidden},
		"locked":    {scopes: []string{"agents:types:read", "agents:types:write"}, locked: lockedTenants{"t1": true}, want: declarative.ErrAPIAuthoringDisabled},
	} {
		s := NewAgentDefaultsService(fakeAgentDefaults{map[string]AgentDefaults{}}, NewAuthz(coversEvaluator{granted: tc.scopes}), tc.locked)
		ctx := startCtx()
		if d, err := s.Get(ctx); err != nil || !d.RepositoryContent {
			t.Errorf("%s: defaults = %+v, %v", name, d, err)
		}
		_, err := s.Put(ctx, false)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: put = %v, want %v", name, err, tc.want)
		}
		if d, err := s.Get(ctx); err != nil || d.RepositoryContent != (tc.want != nil) {
			t.Errorf("%s: after put = %+v, %v", name, d, err)
		}
	}
}
