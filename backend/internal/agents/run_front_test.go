package agents

import (
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

func places(ids string) []linePlace {
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	out := make([]linePlace, len(ids))
	for i, id := range ids {
		out[i] = linePlace{ID: string(id), LineAt: at.Add(time.Duration(i) * time.Minute), NotBefore: at.Add(time.Duration(i) * time.Hour)}
	}
	return out
}

// reorder puts the changed places into the line and orders it as the database does.
func reorder(line, changed []linePlace) []linePlace {
	line = slices.Clone(line)
	for _, c := range changed {
		line[slices.IndexFunc(line, func(p linePlace) bool { return p.ID == c.ID })] = c
	}
	slices.SortStableFunc(line, func(a, b linePlace) int { return a.LineAt.Compare(b.LineAt) })
	return line
}

func order(line []linePlace) string {
	s := ""
	for _, p := range line {
		s += p.ID
	}
	return s
}

func TestMoveToFront(t *testing.T) {
	line := places("abcd")
	after := reorder(line, moveToFront(line, "c"))
	if got := order(after); got != "cabd" {
		t.Fatalf("line = %s, want cabd", got)
	}
	for i := range line {
		if !after[i].LineAt.Equal(line[i].LineAt) || !after[i].NotBefore.Equal(line[i].NotBefore) {
			t.Errorf("place %d changed its times: %+v, want those of %+v", i, after[i], line[i])
		}
	}
	if passed := []int{after[0].Passed, after[1].Passed, after[2].Passed, after[3].Passed}; !slices.Equal(passed, []int{0, 1, 1, 0}) {
		t.Errorf("passed = %v, want only those that c passed to count it", passed)
	}
	if again := moveToFront(after, "c"); again != nil {
		t.Errorf("the first run moved: %+v", again)
	}
	if gone := moveToFront(line, "x"); gone != nil {
		t.Errorf("a run that is not in line moved: %+v", gone)
	}
}

func TestMoveToFront_GoesBehindARunPassedOften(t *testing.T) {
	line := places("abcd")
	line[1].Passed = maxTimesPassed
	if got := order(reorder(line, moveToFront(line, "d"))); got != "abdc" {
		t.Errorf("line = %s, want abdc", got)
	}
}

// A run that pauses after a failed start keeps its pause, and gives it to nobody.
func TestMoveToFront_KeepsThePauseOfAFailedStart(t *testing.T) {
	line := places("abc")
	line[0].Failing, line[0].NotBefore = true, line[2].NotBefore.Add(time.Hour)
	after := reorder(line, moveToFront(line, "c"))
	if order(after) != "cab" || !after[1].NotBefore.Equal(line[0].NotBefore) ||
		!after[0].NotBefore.Equal(line[1].NotBefore) || !after[2].NotBefore.Equal(line[2].NotBefore) {
		t.Errorf("line = %+v", after)
	}
}

func TestMoveToFront_TellsRunsOfOneTimeApart(t *testing.T) {
	line := places("abc")
	line[1].LineAt, line[2].LineAt = line[0].LineAt, line[0].LineAt
	if got := order(reorder(line, moveToFront(line, "c"))); got != "cab" {
		t.Errorf("line = %s, want cab", got)
	}
}

// Whoever is moved, and however often, nobody is passed more than maxTimesPassed times.
func TestMoveToFront_StarvesNobody(t *testing.T) {
	line := places("abcdefghij")
	rng := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		line = reorder(line, moveToFront(line, line[rng.IntN(len(line))].ID))
		for _, p := range line {
			if p.Passed > maxTimesPassed {
				t.Fatalf("%s was passed %d times", p.ID, p.Passed)
			}
		}
	}
	// Every run was passed as often as it may be, so the line stands still.
	last := line[len(line)-1].ID
	before := order(line)
	line = reorder(line, moveToFront(line, last))
	if i := slices.IndexFunc(line, func(p linePlace) bool { return p.ID == last }); i == 0 {
		t.Errorf("the last run still passed everybody: %s, then %s", before, order(line))
	}
}

func TestHandleMoveRunToFront(t *testing.T) {
	const all, own = "agents:runs:write", "agents:runs:bot:write"
	for name, tc := range map[string]struct {
		grants    []string
		principal token.PrincipalType
		tenant    string
		moveErr   error
		started   bool
		status    int
		says      string
		moves     int
	}{
		"a person who may stop every run":   {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeHuman, status: 200, says: `"moved":true`, moves: 1},
		"a personal access token":           {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypePAT, status: 200, says: `"place":1`, moves: 1},
		"a person with the runs of one":     {grants: []string{own, "agents:runs:bot:read"}, principal: token.PrincipalTypeHuman, status: 403, says: "agents:runs:write"},
		"an agent with every right":         {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeAgent, status: 403, says: "only a person"},
		"a service with every right":        {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeService, status: 403, says: "only a person"},
		"a person who may not read the run": {grants: []string{"agents:runs:other:read"}, principal: token.PrincipalTypeHuman, status: 404, says: "run not found"},
		"a person of another tenant":        {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeHuman, tenant: "t2", status: 404, says: "run not found"},
		"a run that left the queue": {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeHuman, moveErr: ErrRunNotQueued,
			status: 409, says: "not queued any more", moves: 1},
		"a run that starts meanwhile": {grants: []string{all, "agents:runs:read"}, principal: token.PrincipalTypeHuman, started: true,
			status: 409, says: "not queued any more", moves: 1},
	} {
		t.Run(name, func(t *testing.T) {
			c, repo, _, _ := newTestControllerWithEval(t, coversEvaluator{granted: tc.grants})
			seedAgentType(t, repo, AgentType{ID: "at-1", TenantID: "t1", Slug: "bot"})
			repo.runs["r1"] = &Run{ID: "r1", TenantID: "t1", AgentTypeID: "at-1", State: RunStatePending, CreatedBy: "user:2"}
			repo.moveErr = tc.moveErr
			if !tc.started {
				repo.line.runs = []lineRun{queued("r1", "at-1", time.Now(), nil)}
			}
			tenant := tc.tenant
			if tenant == "" {
				tenant = "t1"
			}
			req := httptest.NewRequestWithContext(withPrincipalCtx(t.Context(), tenant, tc.principal, "user:1"), http.MethodPost, "/api/v1/runs/r1/front", nil)
			req.SetPathValue("id", "r1")
			w := httptest.NewRecorder()
			c.handleMoveRunToFront(w, req)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.says) {
				t.Errorf("%d %s, want %d with %q", w.Code, w.Body, tc.status, tc.says)
			}
			if len(repo.movedRuns) != tc.moves {
				t.Errorf("moves = %v, want %d", repo.movedRuns, tc.moves)
			}
		})
	}
}
