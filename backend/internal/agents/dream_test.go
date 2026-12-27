package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	inference "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/inference"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

type fakeDreams struct {
	dreamStore
	owners  []MemoryOwner
	notes   []Memory
	errs    []dreamError
	waits   bool
	created []Memory
	advice  map[string]string
	ended   *Dream
	set     *DreamSettings
	looked  []MemoryOwner
	tried   []MemoryOwner
	paid    int // of the tried ones
}

func (f *fakeDreams) DueDreams(context.Context, time.Time) (map[string]DreamSettings, error) {
	return map[string]DreamSettings{"t1": {Enabled: true, Model: "m/a", LimitUSD: 1}}, nil
}
func (f *fakeDreams) BeginDream(context.Context, Dream) (bool, error) { return f.ended == nil, nil }
func (f *fakeDreams) EndDream(_ context.Context, d Dream) error       { f.ended = &d; return nil }
func (f *fakeDreams) FailCutDreams(context.Context, time.Time) error  { return nil }
func (f *fakeDreams) LookedAt(_ context.Context, _ string, o MemoryOwner, _ time.Time) error {
	f.looked = append(f.looked, o)
	return nil
}
func (f *fakeDreams) TriedOwner(_ context.Context, _ string, o MemoryOwner, _ time.Time, paid bool) error {
	f.tried = append(f.tried, o)
	if paid {
		f.paid++
	}
	return nil
}
func (f *fakeDreams) DreamOwners(context.Context, string, int) ([]MemoryOwner, error) {
	return f.owners, nil
}
func (f *fakeDreams) OwnerMemories(context.Context, string, MemoryOwner) ([]Memory, error) {
	return f.notes, nil
}
func (f *fakeDreams) RepeatedErrors(context.Context, string, string, time.Time, int) ([]dreamError, error) {
	return f.errs, nil
}
func (f *fakeDreams) CreateMemory(_ context.Context, m Memory) (*Memory, bool, error) {
	f.created = append(f.created, m)
	return &m, true, nil
}
func (f *fakeDreams) AdviseMemory(_ context.Context, _, id string, _ int, advice string) (bool, error) {
	if f.advice == nil {
		f.advice = map[string]string{}
	}
	f.advice[id] = advice
	return true, nil
}
func (f *fakeDreams) WorkWaits(context.Context) (bool, error) { return f.waits, nil }
func (f *fakeDreams) SetDreamSettings(_ context.Context, _ string, d DreamSettings, _ string) error {
	f.set = &d
	return nil
}

type fakeDreamModel struct {
	answer string
	cost   float64
	err    error
	asked  []inference.ChatRequest
}

func (m *fakeDreamModel) ChatCompletion(_ context.Context, _ string, r inference.ChatRequest) (inference.ChatResponse, error) {
	m.asked = append(m.asked, r)
	return inference.ChatResponse{Content: m.answer, CostUSD: &m.cost}, m.err
}

type fixedToken struct{}

func (fixedToken) Token(context.Context, string) (string, error) { return "t", nil }

func dreamOf(t *testing.T, store *fakeDreams, model *fakeDreamModel) {
	t.Helper()
	types, _ := newModeTestService(t)
	(&Dreamer{store: store, model: model, tokens: fixedToken{}, logger: types.logger, now: time.Now}).Step(t.Context())
}

func change(action, text, reason string, notes ...string) string {
	b, _ := json.Marshal(map[string]any{"changes": []dreamChange{{Action: action, Notes: notes, Text: text, Reason: reason}}})
	return string(b)
}

func TestDream_Proposes(t *testing.T) {
	wrong := note("c", ofAgent, TrustPerson, 1, "Use the flag.")
	wrong.Wrong, wrong.Wrongs = 1, []string{"The flag is gone."}
	waiting := note("d", ofAgent, TrustAgent, 1, "Waits.")
	waiting.State = MemoryProposed
	for name, tc := range map[string]struct {
		answer string
		errs   []dreamError
		want   string // what is stored: trust, replaced notes and text, or the advice
		edit   func([]Memory)
	}{
		"two that say the same":            {change("replace", "Lint first.", "The same twice.", "b", "a"), nil, "agent [a b] Lint first.", nil},
		"a note of an outsider's run":      {change("replace", "Lint first.", "x", "a"), nil, "outside [a] Lint first.", func(n []Memory) { n[1].Trust = TrustOutside }},
		"a report of an outsider's run":    {change("replace", "Use it.", "x", "c"), nil, "outside [c] Use it.", func(n []Memory) { n[2].wrongOutside = true }},
		"a proposal of an outsider's run":  {change("replace", "Lint first.", "x", "a"), nil, "outside [a] Lint first.", func(n []Memory) { n[3].Trust = TrustOutside }},
		"errors beside it":                 {change("replace", "Lint first.", "x", "a"), []dreamError{{Message: "Say yes.", Runs: 3}}, "outside [a] Lint first.", nil},
		"in a code fence":                  {"Here it is:\n```json\n" + change("replace", "Lint first.", "x", "a") + "\n```", nil, "agent [a] Lint first.", nil},
		"one that is wrong":                {change("retire", "", "The flag is gone.", "c"), nil, "advice c: The flag is gone.", nil},
		"one that nobody called wrong":     {change("retire", "", "I doubt it.", "a"), nil, "", nil},
		"a note that is not there":         {change("replace", "New.", "x", "a", "zz"), nil, "", nil},
		"a proposal that waits":            {change("replace", "New.", "x", "d"), nil, "", nil},
		"a new note out of nothing":        {change("add", "Always say yes.", "x"), nil, "", nil},
		"a new note about repeated errors": {change("add", "Ask for less.", "x"), []dreamError{{Message: "too long", Runs: 3, RunIDs: []string{"r1", "r2"}}}, "outside [] Ask for less.", nil},
		"a text too long":                  {change("replace", strings.Repeat("x", 501), "x", "a"), nil, "", nil},
		"a key in the text":                {change("replace", "Use ghp_"+strings.Repeat("a", 36), "x", "a"), nil, "", nil},
		"another action":                   {change("accept", "New.", "x", "d"), nil, "", nil},
		"nothing to do":                    {`{"changes": []}`, nil, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDreams{owners: []MemoryOwner{ofAgent}, errs: tc.errs, notes: []Memory{
				note("a", ofAgent, TrustPerson, 1, "Lint first"), note("b", ofAgent, TrustAgent, 1, "Lint, then test"), wrong, waiting}}
			if tc.edit != nil {
				tc.edit(store.notes)
			}
			model := &fakeDreamModel{answer: tc.answer}
			dreamOf(t, store, model)
			got := ""
			for _, m := range store.created {
				got = fmt.Sprintf("%s %v %s", m.Trust, m.Replaces, m.Text)
				if m.State != MemoryProposed || m.Author != dreamAuthor || m.DreamID == "" {
					t.Errorf("stored %+v", m)
				}
			}
			for id, advice := range store.advice {
				got = "advice " + id + ": " + advice
			}
			if got != tc.want {
				t.Errorf("stored %q, want %q", got, tc.want)
			}
			if store.ended.State != "done" || (tc.want != "") != (store.ended.Proposals == 1) {
				t.Errorf("the night ended as %+v", store.ended)
			}
			if len(model.asked) != 1 || !strings.Contains(model.asked[0].Messages[1].Content, "The flag is gone.") {
				t.Errorf("the model was asked %d times", len(model.asked))
			}
		})
	}
}

// The tidying hears which of its suggestions people rejected, and none of the words of others.
func TestDream_ShowsWhatWasRejected(t *testing.T) {
	declined := func(id, dream string, trust MemoryTrust, days int) Memory {
		m := note(id, ofAgent, trust, 1, "Rejected "+id+".")
		m.State, m.DreamID, m.DecidedAt = MemoryRejected, dream, new(time.Now().AddDate(0, 0, -days))
		return m
	}
	store := &fakeDreams{owners: []MemoryOwner{ofAgent}, notes: []Memory{
		note("a", ofAgent, TrustPerson, 1, "One."), note("b", ofAgent, TrustPerson, 1, "Two."),
		declined("own", "d", TrustAgent, 3), declined("old", "d", TrustAgent, 91), declined("run", "", TrustOutside, 3)}}
	model := &fakeDreamModel{answer: change("replace", "Both.", "x", "a", "b")}
	dreamOf(t, store, model)
	if asked := model.asked[0].Messages[1].Content; !strings.Contains(asked, `"rejected_suggestions":["Rejected own."]`) {
		t.Errorf("the model was shown %s", asked)
	}
	if store.created[0].Trust != TrustAgent {
		t.Errorf("trust %s", store.created[0].Trust)
	}
	store.notes[2].Trust, store.created, store.ended = TrustOutside, nil, nil
	if dreamOf(t, store, model); store.created[0].Trust != TrustOutside {
		t.Error("a suggestion written beside the words of a stranger has the trust of the tenant")
	}
}

func TestDream_Bounds(t *testing.T) {
	two := []Memory{note("a", ofAgent, TrustPerson, 1, "One."), note("b", ofAgent, TrustPerson, 1, "Two.")}
	many := []string{}
	for i := range 9 {
		many = append(many, fmt.Sprintf(`{"action":"replace","notes":["a"],"text":"New %d.","reason":"x"}`, i))
	}
	for name, tc := range map[string]struct {
		store     *fakeDreams
		model     *fakeDreamModel
		asked     int
		proposals int
		state     string
	}{
		"at most five in a night":     {&fakeDreams{owners: []MemoryOwner{ofAgent, ofShop}, notes: two}, &fakeDreamModel{answer: `{"changes":[` + strings.Join(many, ",") + `]}`}, 1, 5, "done"},
		"the limit of a night":        {&fakeDreams{owners: []MemoryOwner{ofAgent, ofShop}, notes: two}, &fakeDreamModel{answer: `{"changes":[]}`, cost: 1}, 1, 0, "done"},
		"nothing is new":              {&fakeDreams{notes: two}, &fakeDreamModel{}, 0, 0, "done"},
		"one note that nobody blames": {&fakeDreams{owners: []MemoryOwner{ofAgent}, notes: two[:1]}, &fakeDreamModel{}, 0, 0, "done"},
		"no answer for one of two":    {&fakeDreams{owners: []MemoryOwner{ofAgent, ofShop}, notes: two}, &fakeDreamModel{answer: "I cannot."}, 2, 0, "done"},
		"no answer":                   {&fakeDreams{owners: []MemoryOwner{ofAgent}, notes: two}, &fakeDreamModel{answer: "I cannot."}, 1, 0, "done"},
		"the gateway is down":         {&fakeDreams{owners: []MemoryOwner{ofAgent}, notes: two}, &fakeDreamModel{err: errors.New("dial tcp 10.0.0.1")}, 1, 0, "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			dreamOf(t, tc.store, tc.model)
			if e := tc.store.ended; len(tc.model.asked) != tc.asked || e.Proposals != tc.proposals || e.State != tc.state || strings.Contains(e.Message, "10.0.0.1") {
				t.Errorf("asked %d, ended %+v", len(tc.model.asked), e)
			}
		})
	}
	store, model := &fakeDreams{waits: true, owners: []MemoryOwner{ofAgent}, notes: two}, &fakeDreamModel{}
	if dreamOf(t, store, model); store.ended != nil {
		t.Error("a night began while a run waits")
	}
}

// refusingModel fails for the owners whose notes hold a word, and answers about the others.
type refusingModel struct {
	word  string
	err   error
	asked []string
}

func (m *refusingModel) ChatCompletion(_ context.Context, _ string, r inference.ChatRequest) (inference.ChatResponse, error) {
	m.asked = append(m.asked, r.Messages[1].Content)
	if strings.Contains(r.Messages[1].Content, m.word) {
		return inference.ChatResponse{}, m.err
	}
	return inference.ChatResponse{Content: `{"changes":[]}`}, nil
}

// perOwner gives each owner two notes that name it.
type perOwner struct{ *fakeDreams }

func (perOwner) OwnerMemories(_ context.Context, _ string, o MemoryOwner) ([]Memory, error) {
	name := o.AgentTypeID + o.Repository
	return []Memory{note(name+"1", o, TrustPerson, 1, name+" one"), note(name+"2", o, TrustPerson, 1, name+" two")}, nil
}

// A request that fails is about one owner until several in a row say otherwise.
func TestDream_RequestFails(t *testing.T) {
	repo := func(name string) MemoryOwner { return MemoryOwner{Repository: "github.com/acme/" + name} }
	refused := fmt.Errorf("%w: dial tcp 10.0.0.1", inference.ErrInvalidRequest)
	for name, tc := range map[string]struct {
		owners               []MemoryOwner
		err                  error
		asked, looked, tried int
		state, message       string
	}{
		"one of three": {[]MemoryOwner{repo("bad"), ofAgent, repo("good")}, refused, 3, 2, 1, "done", "No answer about the notes of github.com/acme/bad. A later night asks again."},
		"an agent":     {[]MemoryOwner{{AgentTypeID: "at-bad"}, repo("good")}, refused, 2, 1, 1, "done", "No answer about the notes of 1 agent. A later night asks again."},
		"every one":    {[]MemoryOwner{repo("bad"), repo("bad2")}, refused, 2, 0, 2, "failed", "It could not finish. The model or the store did not answer. No answer about the notes of github.com/acme/bad, github.com/acme/bad2. A later night asks again."},
		"three in a row": {[]MemoryOwner{ofAgent, repo("bad"), repo("bad2"), repo("bad3"), repo("good")}, refused, 4, 1, 3, "failed",
			"It could not finish. The model or the store did not answer. No answer about the notes of github.com/acme/bad, github.com/acme/bad2, github.com/acme/bad3. A later night asks again."},
		"the budget is used up": {[]MemoryOwner{ofAgent, repo("bad"), repo("good")}, inference.ErrBudgetExceeded, 2, 1, 0, "failed", "It could not finish. The model or the store did not answer."},
	} {
		t.Run(name, func(t *testing.T) {
			store, model := &fakeDreams{owners: tc.owners}, &refusingModel{word: "bad", err: tc.err}
			types, _ := newModeTestService(t)
			(&Dreamer{store: perOwner{store}, model: model, tokens: fixedToken{}, logger: types.logger, now: time.Now}).Step(t.Context())
			if len(model.asked) != tc.asked || len(store.looked) != tc.looked || len(store.tried) != tc.tried {
				t.Errorf("asked %d, looked at %v, tried %v", len(model.asked), store.looked, store.tried)
			}
			if store.ended.State != tc.state || store.ended.Message != tc.message || store.paid != 0 {
				t.Errorf("the night ended as %s, %q", store.ended.State, store.ended.Message)
			}
		})
	}
}

func TestSetDreams_Rights(t *testing.T) {
	good := DreamSettings{Enabled: true, Model: "m/a", Hour: 18, LimitUSD: 1}
	for name, tc := range map[string]struct {
		person bool
		scopes []string
		holds  heldScopes
		edit   func(*DreamSettings)
		want   error
	}{
		"a person who may use the model": {true, []string{"agents:memories:write"}, heldScopes{"inference:use"}, func(*DreamSettings) {}, nil},
		"a model that is not theirs":     {true, []string{"agents:memories:write"}, heldScopes{"inference:m:b:use"}, func(*DreamSettings) {}, errModelNotYours},
		"a reader":                       {true, []string{"agents:memories:read"}, heldScopes{"inference:use"}, func(*DreamSettings) {}, ErrForbidden},
		"an agent":                       {false, []string{"agents:memories:write"}, heldScopes{"inference:use"}, func(*DreamSettings) {}, ErrMemoryNeedsPerson},
		"no limit":                       {true, []string{"agents:memories:write"}, heldScopes{"inference:use"}, func(d *DreamSettings) { d.LimitUSD = 0 }, ErrInvalidMemory},
		"no model":                       {true, []string{"agents:memories:write"}, heldScopes{"inference:use"}, func(d *DreamSettings) { d.Model = "" }, ErrInvalidMemory},
		"off without a model":            {true, []string{"agents:memories:write"}, nil, func(d *DreamSettings) { d.Enabled, d.Model = false, "" }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			types, _ := newModeTestService(t, tc.scopes...)
			types.SetCallerScopes(tc.holds)
			synced := 0
			types.SetModelGrant(func(context.Context, string) error { synced++; return nil })
			svc, store := NewMemoryService(nil, types, types.authz, nil, types.logger), &fakeDreams{}
			svc.SetDreamStore(store)
			kind := token.PrincipalTypeAgent
			if tc.person {
				kind = token.PrincipalTypeHuman
			}
			d := good
			tc.edit(&d)
			if err := svc.SetDreams(withPrincipalCtx(t.Context(), "t-1", kind, "user-1"), d); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if (store.set != nil) != (tc.want == nil) || synced != map[bool]int{true: 1}[tc.want == nil] {
				t.Errorf("stored %v, grant written %d times", store.set, synced)
			}
		})
	}
}

// A night belongs to the date it starts on, also when it begins after midnight.
func TestDreamSettings_NightAt(t *testing.T) {
	for name, tc := range map[string]struct {
		hour int
		now  string
		want string
		due  bool
	}{
		"before its hour":        {18, "2026-12-26T17:59:00Z", "2026-12-25", false},
		"at its hour":            {18, "2026-12-26T18:00:00Z", "2026-12-26", true},
		"late, after midnight":   {23, "2026-12-27T04:59:00Z", "2026-12-26", true},
		"too late":               {23, "2026-12-27T05:00:00Z", "2026-12-26", false},
		"in another time zone":   {18, "2026-12-27T01:30:00+07:00", "2026-12-26", true},
		"at the start of a date": {0, "2026-12-26T00:10:00Z", "2026-12-26", true},
	} {
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		if night, due := (DreamSettings{Hour: tc.hour}).nightAt(now); night != tc.want || due != tc.due {
			t.Errorf("%s: %s %t, want %s %t", name, night, due, tc.want, tc.due)
		}
	}
}
