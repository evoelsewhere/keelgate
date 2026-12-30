package agents

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token/tokentest"
)

// grantedEvaluator answers lists from the scopes too, not only single checks, and counts what it is asked.
type grantedEvaluator struct {
	scopedEvaluator
	asked int
	err   error
}

func (e *grantedEvaluator) Check(ctx context.Context, in policy.CheckInput) (policy.Result, error) {
	e.asked++
	if e.err != nil {
		return policy.Result{}, e.err
	}
	return e.scopedEvaluator.Check(ctx, in)
}

func (e *grantedEvaluator) Query(ctx context.Context, in policy.QueryInput) ([]string, error) {
	e.asked++
	var out []string
	for _, c := range in.Candidates {
		r, err := e.scopedEvaluator.Check(ctx, policy.CheckInput{ResourceType: in.ResourceType, PathSegments: c.PathSegments, Action: in.Action})
		if err != nil {
			return nil, err
		}
		if r.Allow {
			out = append(out, c.ID)
		}
	}
	return out, e.err
}

func (s *memNotes) WaitingProposals(context.Context, string) ([]WaitingOwner, []AgentType, error) {
	return slices.Clone(s.waiting), slices.Clone(s.agents), s.readErr
}

func waitingService(store memoryStore, granted ...string) (*MemoryService, *grantedEvaluator) {
	eval := &grantedEvaluator{scopedEvaluator: scopedEvaluator{granted: granted}}
	return NewMemoryService(store, nil, NewAuthz(eval), nil, logging.NewLoggerWithOutput(io.Discard)), eval
}

func saidOf(w *WaitingMemories) string {
	var owners []string
	for _, o := range w.Owners {
		owners = append(owners, fmt.Sprintf("%s%s %d %t", o.AgentSlug, o.Repository, o.Waiting, o.CanDecide))
	}
	return fmt.Sprintf("%s; %d owners, %d to decide", strings.Join(owners, ", "), w.Total, w.ToDecide)
}

// Each owner takes the right that its own list takes. What the caller may not read is in no row and in no figure.
func TestMemoryService_Waiting(t *testing.T) {
	agent := func(id, slug string, mode IdentityMode, factory, by string) AgentType {
		return AgentType{ID: id, TenantID: "t-1", Slug: slug, Name: strings.ToUpper(slug), IdentityMode: mode, FactoryID: factory, CreatedBy: by}
	}
	store := &memNotes{
		waiting: []WaitingOwner{
			{MemoryOwner: MemoryOwner{AgentTypeID: "at-1"}, Waiting: 3}, {MemoryOwner: ofShop, Waiting: 5},
			{MemoryOwner: MemoryOwner{AgentTypeID: "at-2"}, Waiting: 7}, {MemoryOwner: MemoryOwner{AgentTypeID: "at-3"}, Waiting: 11},
			{MemoryOwner: MemoryOwner{AgentTypeID: "at-deleted"}, Waiting: 13},
		},
		agents: []AgentType{
			agent("at-1", "coder", IdentityModeAutonomous, "", "user-9"), agent("at-2", "scoper", IdentityModeDelegated, "f-1", "user-1"),
			agent("at-3", "qa", IdentityModeAutonomous, "f-1", "user-9"),
		},
	}
	const nothing = "; 0 owners, 0 to decide"
	for name, tc := range map[string]struct {
		granted []string
		caller  token.PrincipalType
		want    string
	}{
		"no right at all":              {nil, token.PrincipalTypeHuman, nothing},
		"a right to something else":    {[]string{"triggers:read", "agents:runs:read"}, token.PrincipalTypeHuman, nothing},
		"one agent":                    {[]string{"agents:types:coder:read"}, token.PrincipalTypeHuman, "coder 3 false; 1 owners, 0 to decide"},
		"every agent":                  {[]string{"agents:types:read"}, token.PrincipalTypeHuman, "coder 3 false, scoper 7 false, qa 11 false; 3 owners, 0 to decide"},
		"repositories":                 {[]string{"agents:memories:read"}, token.PrincipalTypeHuman, "github.com/acme/shop 5 false; 1 owners, 0 to decide"},
		"writes repositories":          {[]string{"agents:memories:read", "agents:memories:write"}, token.PrincipalTypeHuman, "github.com/acme/shop 5 true; 1 owners, 5 to decide"},
		"writes and may not read them": {[]string{"agents:memories:write", "agents:types:autonomous:write"}, token.PrincipalTypeHuman, nothing},
		"reads all, writes one kind": {[]string{"agents:types:read", "agents:types:autonomous:write"}, token.PrincipalTypeHuman,
			"coder 3 true, scoper 7 false, qa 11 true; 3 owners, 14 to decide"},
		"writes in one factory": {[]string{"agents:types:read", "factories:f-1:agents:autonomous:write"}, token.PrincipalTypeHuman,
			"coder 3 false, scoper 7 false, qa 11 true; 3 owners, 11 to decide"},
		"made one and may write it": {[]string{"agents:types:delegated:write"}, token.PrincipalTypeHuman, "scoper 7 true; 1 owners, 7 to decide"},
		"everything": {[]string{"agents:read", "agents:write"}, token.PrincipalTypePAT,
			"coder 3 true, github.com/acme/shop 5 true, scoper 7 true, qa 11 true; 4 owners, 26 to decide"},
		"an agent, which decides nothing": {[]string{"agents:read", "agents:write"}, token.PrincipalTypeAgent,
			"coder 3 false, github.com/acme/shop 5 false, scoper 7 false, qa 11 false; 4 owners, 0 to decide"},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := waitingService(store, tc.granted...)
			got, err := svc.Waiting(withPrincipalCtx(t.Context(), "t-1", tc.caller, "user-1"))
			if err != nil {
				t.Fatal(err)
			}
			if saidOf(got) != tc.want {
				t.Errorf("got  %s\nwant %s", saidOf(got), tc.want)
			}
		})
	}
}

// The list ends, its figures do not, and many owners are not many questions.
func TestMemoryService_WaitingIsBounded(t *testing.T) {
	store := &memNotes{}
	for i := range maxWaitingOwners + 20 {
		id := fmt.Sprintf("at-%d", i)
		store.waiting = append(store.waiting, WaitingOwner{MemoryOwner: MemoryOwner{AgentTypeID: id}, Waiting: 2})
		store.agents = append(store.agents, AgentType{ID: id, TenantID: "t-1", Slug: id, IdentityMode: IdentityModeAutonomous})
	}
	svc, eval := waitingService(store, "agents:read", "agents:write")
	got, err := svc.Waiting(withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Owners) != maxWaitingOwners || got.Total != 120 || got.ToDecide != 240 || got.Owners[0].AgentTypeID != "at-0" {
		t.Errorf("%d owners of %d, %d to decide", len(got.Owners), got.Total, got.ToDecide)
	}
	if eval.asked > 4 {
		t.Errorf("asked the policy %d times", eval.asked)
	}
}

// An answer that could not be checked or read is an error, and never "nothing waits".
func TestMemoryService_WaitingFails(t *testing.T) {
	broken := errors.New("no bundle")
	svc, eval := waitingService(&memNotes{}, "agents:read")
	eval.err = broken
	ctx := withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1")
	if got, err := svc.Waiting(ctx); !errors.Is(err, broken) || got != nil {
		t.Errorf("without policy: %+v, %v", got, err)
	}
	svc, _ = waitingService(&memNotes{readErr: broken}, "agents:read")
	if got, err := svc.Waiting(ctx); !errors.Is(err, broken) || got != nil {
		t.Errorf("without the store: %+v, %v", got, err)
	}
}

func serveMemories(ctx context.Context, svc *MemoryService, method, path, body string) *httptest.ResponseRecorder {
	log := logging.NewLoggerWithOutput(io.Discard)
	c := NewController(nil, nil, nil, nil, nil, nil, tokentest.Blocklist{}, &allowAllEvaluator{}, nil, "", log)
	c.SetMemories(svc)
	mux := api.NewMux(ctx, log)
	c.bootMemories(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	return rec
}

func TestHandleWaitingMemories(t *testing.T) {
	store := &memNotes{waiting: []WaitingOwner{{MemoryOwner: ofShop, Waiting: 2, OldestAt: time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}}}
	svc, _ := waitingService(store, "agents:memories:read")
	ctx := withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1")
	rec := serveMemories(ctx, svc, http.MethodGet, "/api/v1/memories/waiting", "")
	want := `{"owners":[{"repository":"github.com/acme/shop","waiting":2,"oldest_at":"2026-12-27T00:00:00Z","can_decide":false}],"total":1,"to_decide":0}`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Errorf("answered %d %s\nwant %s", rec.Code, got, want)
	}
	svc, _ = waitingService(store)
	if got := strings.TrimSpace(serveMemories(ctx, svc, http.MethodGet, "/api/v1/memories/waiting", "").Body.String()); got != `{"owners":[],"total":0,"to_decide":0}` {
		t.Errorf("without a right: %s", got)
	}
}

// The API refuses what the console does not offer, in the same words, and not as a change by somebody else.
func TestHandleChangeMemory_AcceptsNothingUndecided(t *testing.T) {
	old := note("mem-old", ofShop, TrustAgent, 1, "Lint first.")
	old.State, old.CreatedAt = MemoryProposed, time.Now().Add(-proposalWaits)
	svc, _ := waitingService(&memNotes{listed: []Memory{old}}, "agents:read", "agents:write")
	ctx := withPrincipalCtx(t.Context(), "t-1", token.PrincipalTypeHuman, "user-1")
	for name, body := range map[string]string{
		"accept":              `{"version":1,"decision":"accept"}`,
		"accept other words":  `{"version":1,"decision":"accept","text":"Lint before you push."}`,
		"accept for 180 days": `{"version":1,"decision":"accept","expires_in_days":180}`,
	} {
		rec := serveMemories(ctx, svc, http.MethodPatch, "/api/v1/memories/mem-old", body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"memory_undecided"`) || !strings.Contains(rec.Body.String(), "nobody decided within 30 days") {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := serveMemories(ctx, svc, http.MethodPatch, "/api/v1/memories/mem-old", `{"version":1,"decision":"reject"}`); rec.Code != http.StatusOK {
		t.Errorf("reject: %d %s", rec.Code, rec.Body)
	}
}
