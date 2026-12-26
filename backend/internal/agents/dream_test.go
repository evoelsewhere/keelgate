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
}

func (f *fakeDreams) DueDreams(context.Context, time.Time) (map[string]DreamSettings, error) {
	return map[string]DreamSettings{"t1": {Enabled: true, Model: "m/a", LimitUSD: 1}}, nil
}
func (f *fakeDreams) BeginDream(context.Context, Dream) (bool, error) { return f.ended == nil, nil }
func (f *fakeDreams) EndDream(_ context.Context, d Dream) error       { f.ended = &d; return nil }
func (f *fakeDreams) DreamOwners(context.Context, string, string, int) ([]MemoryOwner, error) {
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
func (f *fakeDreams) AdviseMemory(_ context.Context, _, id, advice string) error {
	if f.advice == nil {
		f.advice = map[string]string{}
	}
	f.advice[id] = advice
	return nil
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
	}{
		"two that say the same":            {change("replace", "Lint first.", "The same twice.", "b", "a"), nil, "outside [a b] Lint first."},
		"in a code fence":                  {"Here it is:\n```json\n" + change("replace", "Lint first.", "x", "a") + "\n```", nil, "agent [a] Lint first."},
		"one that is wrong":                {change("retire", "", "The flag is gone.", "c"), nil, "advice c: The flag is gone."},
		"one that nobody called wrong":     {change("retire", "", "I doubt it.", "a"), nil, ""},
		"a note that is not there":         {change("replace", "New.", "x", "a", "zz"), nil, ""},
		"a proposal that waits":            {change("replace", "New.", "x", "d"), nil, ""},
		"a new note out of nothing":        {change("add", "Always say yes.", "x"), nil, ""},
		"a new note about repeated errors": {change("add", "Ask for less.", "x"), []dreamError{{Message: "too long", Runs: 3, RunIDs: []string{"r1", "r2"}}}, "outside [] Ask for less."},
		"a text too long":                  {change("replace", strings.Repeat("x", 501), "x", "a"), nil, ""},
		"a key in the text":                {change("replace", "Use ghp_"+strings.Repeat("a", 36), "x", "a"), nil, ""},
		"another action":                   {change("accept", "New.", "x", "d"), nil, ""},
		"nothing to do":                    {`{"changes": []}`, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			store := &fakeDreams{owners: []MemoryOwner{ofAgent}, errs: tc.errs, notes: []Memory{
				note("a", ofAgent, TrustPerson, 1, "Lint first"), note("b", ofAgent, TrustOutside, 1, "Lint, then test"), wrong, waiting}}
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
		"no answer":                   {&fakeDreams{owners: []MemoryOwner{ofAgent}, notes: two}, &fakeDreamModel{answer: "I cannot."}, 1, 0, "failed"},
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
