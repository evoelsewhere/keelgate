package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// fakeLinkChainReader keeps the chain's runs in scope with readsRun, the Go twin of the list's SQL.
type fakeLinkChainReader struct {
	runs  []Run
	label string
	read  bool
	scope RunScope
	err   error
	// idsErr fails linkChainRunIDs alone.
	idsErr error
}

func (f *fakeLinkChainReader) linkChainRuns(_ context.Context, tenantID, chainID string, scope RunScope, limit int) ([]Run, string, error) {
	f.read, f.scope = true, scope
	if f.err != nil {
		return nil, "", f.err
	}
	var out []Run
	for _, r := range f.runs {
		if r.LinkChainID == chainID && readsRun(tenantID, scope, &r) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, f.label, nil
}

func (f *fakeLinkChainReader) linkChainRunIDs(_ context.Context, tenantID, chainID string, scope RunScope) (ids []string, all int, err error) {
	if f.idsErr != nil {
		return nil, 0, f.idsErr
	}
	for _, r := range f.runs {
		if r.TenantID != tenantID || r.LinkChainID != chainID {
			continue
		}
		all++
		if readsRun(tenantID, scope, &r) {
			ids = append(ids, r.ID)
		}
	}
	return ids, all, nil
}

func (f *fakeLinkChainReader) linkChainsRuns(_ context.Context, tenantID string, chainIDs []string, scope RunScope, since time.Time, limit int) ([]Run, error) {
	f.read, f.scope = true, scope
	if f.err != nil {
		return nil, f.err
	}
	var out []Run
	for _, r := range f.runs {
		if slices.Contains(chainIDs, r.LinkChainID) && !r.CreatedAt.Before(since) && readsRun(tenantID, scope, &r) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

// The chain read lists only the runs the caller may read under the run list's scope, and a
// caller who cannot read the open run gets not found without a chain read.
func TestLinkChain_Visibility(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:helper:read"}})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
	seedAgentType(t, repo, AgentType{ID: "at-other", TenantID: "t1", Slug: "other"})
	chain := []Run{
		{ID: "run-0", TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", CreatedBy: "carol"},
		{ID: "run-1", TenantID: "t1", AgentTypeID: "at-other", LinkChainID: "c1", CreatedBy: "carol"},
		{ID: "run-2", TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", CreatedBy: "carol"},
	}
	for _, r := range chain {
		r.State = RunStateCompleted
		seedRun(t, repo, r)
	}
	reader := &fakeLinkChainReader{runs: chain, label: "CON-355"}
	svc.run.SetLinkChainReader(reader)
	ctx := patCtx("t1")

	got, err := svc.run.LinkChain(ctx, "run-2")
	if err != nil {
		t.Fatalf("LinkChain: %v", err)
	}
	if !slices.Equal(runIDs(got.Runs), []string{"run-0", "run-2"}) {
		t.Errorf("runs = %v, want run-0 and run-2", runIDs(got.Runs))
	}
	if !slices.Equal(reader.scope.AgentTypeIDs, []string{"at-auto"}) || reader.scope.Vis.Subject != "bob" {
		t.Errorf("scope = %+v, want the run list's scope", reader.scope)
	}
	if got.LinkedBy == nil || *got.LinkedBy != "CON-355" {
		t.Errorf("linked_by = %v, want CON-355", got.LinkedBy)
	}

	reader.read = false
	if _, err := svc.run.LinkChain(ctx, "run-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("LinkChain of an unreadable run = %v, want ErrNotFound", err)
	}
	if reader.read {
		t.Error("a denied read reached storage")
	}
}

// A run in no chain returns itself, and the open run stays in the chain when the cap leaves it out.
func TestLinkChain_OpenRun(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	seedRun(t, repo, Run{ID: "alone", TenantID: "t1", AgentTypeID: "at-auto", State: RunStateCompleted})
	reader := &fakeLinkChainReader{}
	start := time.Now()
	seedRun(t, repo, Run{ID: "late", TenantID: "t1", AgentTypeID: "at-auto", State: RunStateCompleted, LinkChainID: "c1", CreatedAt: start.Add(time.Hour)})
	for i := range maxLinkChainRuns {
		reader.runs = append(reader.runs, Run{ID: fmt.Sprintf("early-%03d", i), TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", CreatedAt: start.Add(time.Duration(i) * time.Second)})
	}
	reader.runs = append(reader.runs, Run{ID: "late", TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", CreatedAt: start.Add(time.Hour)})
	svc.run.SetLinkChainReader(reader)
	ctx := patCtx("t1")

	got, err := svc.run.LinkChain(ctx, "alone")
	if err != nil || !slices.Equal(runIDs(got.Runs), []string{"alone"}) || got.LinkedBy != nil || reader.read {
		t.Errorf("LinkChain(alone) = %v, %v, read %v; want only the run", runIDs(got.Runs), err, reader.read)
	}
	got, err = svc.run.LinkChain(ctx, "late")
	if err != nil || len(got.Runs) != maxLinkChainRuns+1 || got.Runs[maxLinkChainRuns].ID != "late" {
		t.Errorf("LinkChain(late) = %d runs, %v; want the cap and the open run last", len(got.Runs), err)
	}
}

// An open run the chain read leaves out lands in start order, and every run carries its usage.
func TestLinkChain_OpenRunInOrder(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	start := time.Now()
	run := func(id string, minutes int) Run {
		return Run{ID: id, TenantID: "t1", AgentTypeID: "at-auto", State: RunStateCompleted, LinkChainID: "c1",
			CreatedAt: start.Add(time.Duration(minutes) * time.Minute)}
	}
	seedRun(t, repo, run("middle", 5))
	repo.usage = map[string]RunUsage{"first": {CostUSD: 0.5}, "middle": {CostUSD: 0.25}}
	// The fake returns the first and last runs only, as a read that leaves the open run out does.
	svc.run.SetLinkChainReader(&fakeLinkChainReader{runs: []Run{run("first", 0), run("last", 10)}})

	got, err := svc.run.LinkChain(patCtx("t1"), "middle")
	if err != nil || !slices.Equal(runIDs(got.Runs), []string{"first", "middle", "last"}) {
		t.Fatalf("LinkChain = %v, %v; want first, middle, last", runIDs(got.Runs), err)
	}
	if got.Runs[0].Usage.CostUSD != 0.5 || got.Runs[1].Usage.CostUSD != 0.25 || got.Runs[2].Usage.CostUSD != 0 {
		t.Errorf("usage = %v, %v, %v; want each run's own", got.Runs[0].Usage, got.Runs[1].Usage, got.Runs[2].Usage)
	}
}

// A service built without a chain reader reads every chain as not found instead of panicking.
func TestLinkChain_NoReader(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	seedRun(t, repo, Run{ID: "run-1", TenantID: "t1", AgentTypeID: "at-auto", State: RunStateCompleted})
	if _, err := svc.run.LinkChain(patCtx("t1"), "run-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("LinkChain = %v, want ErrNotFound", err)
	}
}

func TestChainLabel(t *testing.T) {
	linkable := &RunObject{Key: "plane:x/1", Linkable: true}
	for _, tc := range []struct {
		name    string
		sources []RunSource
		want    string
	}{
		{"none", nil, ""},
		{"first direct linkable", []RunSource{
			{Label: "repo", Object: &RunObject{Key: "github:x"}},
			{Label: "KEELGATE-1", Origin: RunSourceInherited, Object: linkable},
			{Label: "CON-355", Object: linkable},
			{Label: "PR #2", Origin: RunSourceDirect, Object: linkable},
		}, "CON-355"},
		{"inferred only", []RunSource{{Label: "KEELGATE-1", Origin: RunSourceInferred, Object: linkable}}, ""},
		{"no object", []RunSource{{Label: "link"}}, ""},
	} {
		if got := chainLabel(tc.sources); got != tc.want {
			t.Errorf("%s: chainLabel = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestHandleLinkChain(t *testing.T) {
	c, repo, _, _ := newTestController(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: defaultTestTenant, AgentTypeID: "at-1", State: RunStateCompleted})
	c.runs.SetLinkChainReader(&fakeLinkChainReader{})
	get := func(id string) *httptest.ResponseRecorder {
		req := withTenantRequest(httptest.NewRequest(http.MethodGet, "/", nil), defaultTestTenant)
		req.SetPathValue("id", id)
		w := httptest.NewRecorder()
		c.handleLinkChain(w, req)
		return w
	}
	if w := get("missing"); w.Code != http.StatusNotFound {
		t.Errorf("unknown run: status %d, want 404", w.Code)
	}
	w := get("run-1")
	var body struct {
		Runs     []Run           `json:"runs"`
		LinkedBy json.RawMessage `json:"linked_by"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); w.Code != http.StatusOK || err != nil {
		t.Fatalf("status %d, %v: %s", w.Code, err, w.Body.String())
	}
	if len(body.Runs) != 1 || body.Runs[0].ID != "run-1" || string(body.LinkedBy) != "null" {
		t.Errorf("body = %s, want the run and a null linked_by", w.Body.String())
	}
}

// A failed chain read is a 500.
func TestHandleLinkChain_ReadFails(t *testing.T) {
	c, repo, _, _ := newTestController(t)
	seedRun(t, repo, Run{ID: "run-1", TenantID: defaultTestTenant, AgentTypeID: "at-1", State: RunStateCompleted, LinkChainID: "c1"})
	c.runs.SetLinkChainReader(&fakeLinkChainReader{err: errors.New("database down")})
	req := withTenantRequest(httptest.NewRequest(http.MethodGet, "/", nil), defaultTestTenant)
	req.SetPathValue("id", "run-1")
	w := httptest.NewRecorder()
	c.handleLinkChain(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500: %s", w.Code, w.Body.String())
	}
}

// linkChainTotal is the total of run's link chain as the API writes it.
func linkChainTotal(t *testing.T, svc *testServiceFacade, runID string) map[string]any {
	t.Helper()
	chain, err := svc.run.LinkChain(patCtx("t1"), runID)
	if err != nil {
		t.Fatalf("LinkChain: %v", err)
	}
	raw, err := json.Marshal(chain)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Total map[string]any `json:"total"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body.Total
}

// The total holds the runs the caller may read and nothing of the others, and says that there are others.
func TestLinkChain_TotalOfTheRunsTheCallerMayRead(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:helper:read"}})
	seedAgentType(t, repo, AgentType{ID: "at-auto", TenantID: "t1", Slug: "helper"})
	seedAgentType(t, repo, AgentType{ID: "at-other", TenantID: "t1", Slug: "other"})
	reader := &fakeLinkChainReader{}
	for i, r := range []Run{
		{ID: "first", AgentTypeID: "at-auto", LinkChainID: "c1", State: RunStateCompleted},
		{ID: "secret", AgentTypeID: "at-other", LinkChainID: "c1", State: RunStateCompleted},
		{ID: "working", AgentTypeID: "at-auto", LinkChainID: "c1", State: RunStateActive},
		{ID: "elsewhere", AgentTypeID: "at-auto", LinkChainID: "c2", State: RunStateCompleted},
		{ID: "alone", AgentTypeID: "at-auto", State: RunStateCompleted},
	} {
		r.TenantID, r.CreatedBy, r.CreatedAt = "t1", "carol", time.Now().Add(time.Duration(i)*time.Second)
		seedRun(t, repo, r)
		reader.runs = append(reader.runs, r)
	}
	repo.usage = map[string]RunUsage{"first": {CostUSD: 1.5}, "secret": {CostUSD: 40}, "working": {CostUSD: 0.25}, "elsewhere": {CostUSD: 3}, "alone": {CostUSD: 2}}
	svc.run.SetLinkChainReader(reader)

	for run, want := range map[string]map[string]any{
		"working":   {"cost_usd": 1.75, "runs": 2.0, "others_hidden": true},
		"elsewhere": {"cost_usd": 3.0, "runs": 1.0, "others_hidden": false},
		"alone":     {"cost_usd": 2.0, "runs": 1.0, "others_hidden": false},
	} {
		if got := linkChainTotal(t, svc, run); !maps.Equal(got, want) {
			t.Errorf("total of the chain of %s = %v, want %v", run, got, want)
		}
	}
}

// The total covers the runs past the cap of the list.
func TestLinkChain_TotalPastTheCap(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	reader := &fakeLinkChainReader{}
	repo.usage = map[string]RunUsage{}
	for i := range maxLinkChainRuns + 20 {
		r := Run{ID: fmt.Sprintf("run-%03d", i), TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", State: RunStateCompleted, CreatedAt: time.Now().Add(time.Duration(i) * time.Second)}
		seedRun(t, repo, r)
		reader.runs = append(reader.runs, r)
		repo.usage[r.ID] = RunUsage{CostUSD: 0.5}
	}
	svc.run.SetLinkChainReader(reader)
	want := map[string]any{"cost_usd": 60.0, "runs": 120.0, "others_hidden": false}
	if got := linkChainTotal(t, svc, "run-000"); !maps.Equal(got, want) {
		t.Errorf("total = %v, want %v", got, want)
	}
}

// A total that could not be read fails the read. It does not say "nothing is hidden".
func TestLinkChain_TotalUnreadable(t *testing.T) {
	svc, repo, _, _ := newTestServiceWithEval(t, coversEvaluator{granted: []string{"agents:runs:read"}})
	run := Run{ID: "run-1", TenantID: "t1", AgentTypeID: "at-auto", LinkChainID: "c1", State: RunStateCompleted}
	seedRun(t, repo, run)
	broken := errors.New("connection lost")
	svc.run.SetLinkChainReader(&fakeLinkChainReader{runs: []Run{run}, idsErr: broken})
	if _, err := svc.run.LinkChain(patCtx("t1"), "run-1"); !errors.Is(err, broken) {
		t.Errorf("LinkChain = %v, want %v", err, broken)
	}
}
