package agents

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type fakeAgentDefaults struct{ saved map[string]AgentDefaults }

func (f fakeAgentDefaults) GetAgentDefaults(_ context.Context, tenantID string) (AgentDefaults, error) {
	if d, ok := f.saved[tenantID]; ok {
		return d, nil
	}
	return AgentDefaults{RepositoryContent: true}, nil
}

func (f fakeAgentDefaults) PutAgentDefaults(ctx context.Context, tenantID string, change AgentDefaultsChange) (AgentDefaults, error) {
	d, _ := f.GetAgentDefaults(ctx, tenantID)
	d.RepositoryContent = *cmp.Or(change.RepositoryContent, &d.RepositoryContent)
	d.StageLabelPrefix = *cmp.Or(change.StageLabelPrefix, &d.StageLabelPrefix)
	f.saved[tenantID] = d
	return d, nil
}

// fakeDeclarations is a tenant's file: whether it locks the API, and its prefix of stage labels.
type fakeDeclarations struct {
	lockedTenants
	prefix string
}

func (f fakeDeclarations) StageLabelPrefix(string) string { return f.prefix }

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
		s := NewAgentDefaultsService(fakeAgentDefaults{map[string]AgentDefaults{}}, NewAuthz(coversEvaluator{granted: tc.scopes}), fakeDeclarations{lockedTenants: tc.locked})
		ctx := startCtx()
		if d, err := s.Get(ctx); err != nil || !d.RepositoryContent || d.StageLabelPrefix != "" {
			t.Errorf("%s: defaults = %+v, %v", name, d, err)
		}
		_, err := s.Put(ctx, AgentDefaultsChange{RepositoryContent: new(false)})
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: put = %v, want %v", name, err, tc.want)
		}
		if d, err := s.Get(ctx); err != nil || d.RepositoryContent != (tc.want != nil) {
			t.Errorf("%s: after put = %+v, %v", name, d, err)
		}
	}
}

// The tenant's file wins over the console, which can still save the other default.
func TestAgentDefaults_DeclaredStagePrefix(t *testing.T) {
	store := fakeAgentDefaults{map[string]AgentDefaults{"t1": {RepositoryContent: true, StageLabelPrefix: "old:"}}}
	authz := NewAuthz(coversEvaluator{granted: []string{"agents:types:read", "agents:types:write"}})
	s := NewAgentDefaultsService(store, authz, fakeDeclarations{prefix: "stage:"})
	ctx := startCtx()
	if _, err := s.Put(ctx, AgentDefaultsChange{StageLabelPrefix: new("x:")}); !errors.Is(err, ErrStagePrefixDeclared) {
		t.Errorf("put = %v, want ErrStagePrefixDeclared", err)
	}
	if d, err := s.Put(ctx, AgentDefaultsChange{RepositoryContent: new(false)}); err != nil || d.RepositoryContent || d.StageLabelPrefix != "stage:" || !d.StageLabelPrefixDeclared {
		t.Errorf("put of the other default = %+v, %v", d, err)
	}
	if prefix, declared, err := s.StageLabelPrefix(ctx, "t1"); err != nil || prefix != "stage:" || !declared {
		t.Errorf("prefix = %q, %v, %v", prefix, declared, err)
	}
	if store.saved["t1"].StageLabelPrefix != "old:" {
		t.Errorf("stored prefix = %q, want it untouched", store.saved["t1"].StageLabelPrefix)
	}
}

func TestPutAgentDefaults_Request(t *testing.T) {
	authz := NewAuthz(coversEvaluator{granted: []string{"agents:types:read", "agents:types:write"}})
	for body, want := range map[string]int{
		`{}`:                               http.StatusBadRequest,
		`{"stage_label_prefix":"stage:"}`:  http.StatusOK,
		`{"stage_label_prefix":""}`:        http.StatusOK,
		`{"repository_content":false}`:     http.StatusOK,
		`{"stage_label_prefix":" stage:"}`: http.StatusBadRequest,
		`{"stage_label_prefix":"a\nb"}`:    http.StatusBadRequest,
		`{"stage_label_prefix":"` + strings.Repeat("a", 51) + `"}`: http.StatusBadRequest,
	} {
		c := &Controller{logger: logging.NewLoggerWithOutput(io.Discard)}
		c.SetAgentDefaults(NewAgentDefaultsService(fakeAgentDefaults{map[string]AgentDefaults{}}, authz, fakeDeclarations{}))
		w := httptest.NewRecorder()
		c.handlePutAgentDefaults(w, httptest.NewRequestWithContext(startCtx(), http.MethodPut, "/api/v1/agent-defaults", strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("PUT %s = %d %s, want %d", body, w.Code, w.Body, want)
		}
	}
}
