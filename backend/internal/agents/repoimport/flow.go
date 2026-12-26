package repoimport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The bounds of a flow. The lengths are in characters and fit the console's diagram.
const (
	maxDescription     = 200
	maxFlowLanes       = 6
	maxFlowStarts      = 12
	maxFlowSteps       = 30
	maxFlowNames       = 20
	maxFlowNext        = 6
	maxFlowTitle       = 40
	maxFlowNote        = 30
	maxFlowDescription = 300
	// maxFlowProblems is how many problems of a flow are told at once.
	maxFlowProblems = 10
)

// StepKind is what a step of a flow does.
type StepKind string

// The kinds of step.
const (
	StepWork   StepKind = "work"
	StepCheck  StepKind = "check"
	StepDecide StepKind = "decide"
	StepWatch  StepKind = "watch"
	// StepPerson is a person's step. It has no agent and no trigger, so keelgate sees nothing of it.
	StepPerson StepKind = "person"
)

var stepKinds = []StepKind{StepWork, StepCheck, StepDecide, StepWatch, StepPerson}

var flowID = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Flow is how the work goes through the agents of a repository, for people to look at. It starts nothing: the triggers do.
// Its JSON is what keelgate.yml says, and the console reads the same.
type Flow struct {
	// Lanes are the rows of the diagram, from the top. Without one every step stands in the same row.
	Lanes  []string    `json:"lanes,omitempty"`
	Starts []FlowStart `json:"starts,omitempty"`
	// Steps are in the order the work goes through them.
	Steps []FlowStep `json:"steps"`
}

// FlowStart is an event from outside that begins the work.
type FlowStart struct {
	Title    string     `json:"title"`
	Note     string     `json:"note,omitempty"`
	Triggers []string   `json:"triggers"`
	Next     []FlowLink `json:"next"`
}

// FlowStep is a station of the work.
type FlowStep struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Kind        StepKind `json:"kind"`
	Lane        string   `json:"lane,omitempty"`
	Description string   `json:"description,omitempty"`
	Agents      []string `json:"agents,omitempty"`
	// Triggers start the step when the one before it is done.
	Triggers []string   `json:"triggers,omitempty"`
	Next     []FlowLink `json:"next,omitempty"`
	// ReturnsTo is the earlier step that the work goes back to.
	ReturnsTo *FlowLink `json:"returnsTo,omitempty"`
}

// FlowLink leads to a step. In the file it is the id of the step, or the id with a note.
type FlowLink struct {
	Step string `json:"step"`
	Note string `json:"note,omitempty"`
}

// UnmarshalJSON reads "build" and {"step": "build", "note": "a bug"}.
func (l *FlowLink) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		return json.Unmarshal(raw, &l.Step)
	}
	type link FlowLink
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode((*link)(l)); err != nil {
		return fmt.Errorf("a step to go to is an id, or `step` with a `note`: %w", err)
	}
	return nil
}

// tidy removes the line breaks and double spaces of a text that shows in one line.
func tidy(texts ...*string) {
	for _, t := range texts {
		*t = strings.Join(strings.Fields(*t), " ")
	}
}

func (f *Flow) tidy() {
	links := func(ls []FlowLink) {
		for i := range ls {
			tidy(&ls[i].Step, &ls[i].Note)
		}
	}
	for i := range f.Lanes {
		tidy(&f.Lanes[i])
	}
	for i := range f.Starts {
		s := &f.Starts[i]
		tidy(&s.Title, &s.Note)
		links(s.Next)
	}
	for i := range f.Steps {
		s := &f.Steps[i]
		tidy(&s.Title, &s.Lane, &s.Description)
		links(s.Next)
		if s.ReturnsTo != nil {
			tidy(&s.ReturnsTo.Step, &s.ReturnsTo.Note)
		}
	}
}

// flowCheck collects what is wrong with a flow, so that its author hears of everything at once.
type flowCheck struct {
	flow     *Flow
	steps    map[string]*FlowStep
	starts   map[string][]string // the agents each trigger can start
	agents   map[string]bool
	usedBy   map[string]string // where each trigger stands
	problems []string
}

func (c *flowCheck) problem(where, format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf("%s: flow, %s %s", FileName, where, fmt.Sprintf(format, args...)))
}

// checkFlow refuses a flow that is out of bounds, or that names what the repository or the flow itself does not hold.
func checkFlow(f *Flow, items []Item) error {
	if f == nil {
		return nil
	}
	c := &flowCheck{flow: f, steps: map[string]*FlowStep{}, starts: map[string][]string{}, agents: map[string]bool{}, usedBy: map[string]string{}}
	for _, item := range items {
		switch item.Kind {
		case declarative.KindAgents:
			c.agents[item.Resource.Name] = true
		case declarative.KindTriggers:
			names := []string{}
			for _, need := range item.Needs {
				if _, name, ok := strings.Cut(need, "/"); ok {
					names = append(names, name)
				}
			}
			c.starts[item.Resource.Name] = names
		}
	}
	if c.counts(); len(c.problems) == 0 {
		c.lanes()
		c.index()
		for i := range f.Steps {
			c.step(&f.Steps[i])
		}
		for i := range f.Starts {
			c.start(&f.Starts[i])
		}
		if len(c.problems) == 0 {
			c.circle()
		}
	}
	if n := len(c.problems); n > maxFlowProblems {
		c.problems = append(c.problems[:maxFlowProblems], fmt.Sprintf("and %d more", n-maxFlowProblems))
	}
	if len(c.problems) > 0 {
		return invalid("%s", strings.Join(c.problems, "\n"))
	}
	return nil
}

func (c *flowCheck) counts() {
	for _, n := range []struct {
		what     string
		has, max int
	}{{"steps", len(c.flow.Steps), maxFlowSteps}, {"lanes", len(c.flow.Lanes), maxFlowLanes}, {"starts", len(c.flow.Starts), maxFlowStarts}} {
		if n.has > n.max {
			c.problem(n.what+":", "there are %d, and at most %d are allowed", n.has, n.max)
		}
	}
	if len(c.flow.Steps) == 0 {
		c.problem("steps:", "there is none. Name one at least, or leave flow out")
	}
}

func (c *flowCheck) lanes() {
	for i, lane := range c.flow.Lanes {
		c.text(fmt.Sprintf("lane %d", i+1), "name", lane, maxFlowTitle, true)
		if slices.Contains(c.flow.Lanes[:i], lane) {
			c.problem("lanes:", "%q stands there twice", lane)
		}
	}
}

func (c *flowCheck) text(where, what, value string, most int, needed bool) {
	switch {
	case needed && value == "":
		c.problem(where, "has no %s", what)
	case utf8.RuneCountInString(value) > most:
		c.problem(where, "has a %s of more than %d characters", what, most)
	}
}

func (c *flowCheck) index() {
	for i := range c.flow.Steps {
		s := &c.flow.Steps[i]
		switch where := fmt.Sprintf("step %d", i+1); {
		case s.ID == "":
			c.problem(where, "has no id")
		case !flowID.MatchString(s.ID) || len(s.ID) > maxFlowTitle:
			c.problem(where, "has the id %q. Use at most %d small letters, digits and single hyphens", s.ID, maxFlowTitle)
		case c.steps[s.ID] != nil:
			c.problem(where, "has the id %q, which another step has", s.ID)
		default:
			c.steps[s.ID] = s
		}
	}
}

func (c *flowCheck) step(s *FlowStep) {
	where := fmt.Sprintf("step %q", s.ID)
	c.text(where, "title", s.Title, maxFlowTitle, true)
	c.text(where, "description", s.Description, maxFlowDescription, false)
	if !slices.Contains(stepKinds, s.Kind) {
		c.problem(where, "has the kind %q. It is work, check, decide, watch or person", s.Kind)
	}
	switch {
	case s.Lane == "" && len(c.flow.Lanes) > 0:
		c.problem(where, "has no lane. Name one of lanes")
	case s.Lane != "" && !slices.Contains(c.flow.Lanes, s.Lane):
		c.problem(where, "stands in the lane %q, which lanes does not list", s.Lane)
	}
	switch {
	case s.Kind == StepPerson && len(s.Agents)+len(s.Triggers) > 0:
		c.problem(where, "is a person's, so it has no agents and no triggers")
	case s.Kind != StepPerson && len(s.Agents) == 0:
		c.problem(where, "names no agent. Only the step of a person has none")
	}
	c.names(where, "agents", s.Agents)
	for _, a := range s.Agents {
		if !c.agents[a] {
			c.problem(where, "names the agent %q, which the repository does not hold", a)
		}
	}
	c.triggers(where, s.Triggers, s.Agents)
	c.links(where, s.ID, s.Next)
	if s.ReturnsTo != nil {
		c.link(where, s.ID, "returnsTo", *s.ReturnsTo)
	}
}

func (c *flowCheck) start(s *FlowStart) {
	where := fmt.Sprintf("start %q", s.Title)
	c.text(where, "title", s.Title, maxFlowTitle, true)
	c.text(where, "note", s.Note, maxFlowNote, false)
	if len(s.Triggers) == 0 {
		c.problem(where, "names no trigger")
	}
	if len(s.Next) == 0 {
		c.problem(where, "has no next, so it leads to no step")
	}
	c.links(where, "", s.Next)
	var agents []string
	for _, l := range s.Next {
		if to := c.steps[l.Step]; to != nil {
			agents = append(agents, to.Agents...)
		}
	}
	c.triggers(where, s.Triggers, agents)
}

func (c *flowCheck) names(where, what string, names []string) {
	if len(names) > maxFlowNames {
		c.problem(where, "has %d %s, and at most %d are allowed", len(names), what, maxFlowNames)
	}
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			c.problem(where, "names %q twice in %s", name, what)
		}
	}
}

// triggers checks the triggers of a step or a start. A trigger says at which step a run stands, so it stands in one place,
// and it has to start an agent that works there.
func (c *flowCheck) triggers(where string, names, agents []string) {
	c.names(where, "triggers", names)
	for _, name := range names {
		starts, held := c.starts[name]
		if !held {
			c.problem(where, "names the trigger %q, which the repository does not hold", name)
			continue
		}
		if other := c.usedBy[name]; other != "" && other != where {
			c.problem(where, "names the trigger %q, which stands at %s already", name, other)
		}
		c.usedBy[name] = where
		if len(agents) > 0 && !slices.ContainsFunc(starts, func(a string) bool { return slices.Contains(agents, a) }) {
			c.problem(where, "names the trigger %q, which starts %s and no agent that works there", name, strings.Join(starts, ", "))
		}
	}
}

func (c *flowCheck) links(where, from string, links []FlowLink) {
	if len(links) > maxFlowNext {
		c.problem(where, "leads to %d steps, and at most %d are allowed", len(links), maxFlowNext)
	}
	for i, l := range links {
		if slices.ContainsFunc(links[:i], func(o FlowLink) bool { return o.Step == l.Step }) {
			c.problem(where, "leads to %q twice", l.Step)
		}
		c.link(where, from, "next", l)
	}
}

func (c *flowCheck) link(where, from, what string, l FlowLink) {
	switch {
	case l.Step == "":
		c.problem(where, "has a %s without a step", what)
	case l.Step == from:
		c.problem(where, "leads to itself in %s", what)
	case c.steps[l.Step] == nil:
		c.problem(where, "leads to %q in %s, and no step has that id", l.Step, what)
	}
	c.text(where, "note", l.Note, maxFlowNote, false)
}

// circle refuses steps that lead back to themselves through next. The diagram goes one way, and returnsTo goes back.
func (c *flowCheck) circle() {
	const open, done = 1, 2
	state := map[string]int{}
	var path []string
	var visit func(id string) bool
	visit = func(id string) bool {
		state[id], path = open, append(path, id)
		for _, l := range c.steps[id].Next {
			if state[l.Step] == open {
				ring := slices.Concat(path[slices.Index(path, l.Step):], []string{l.Step})
				c.problem("steps:", "%s go in a circle. Write the way back as returnsTo", strings.Join(ring, ", "))
				return false
			}
			if state[l.Step] == 0 && !visit(l.Step) {
				return false
			}
		}
		state[id], path = done, path[:len(path)-1]
		return true
	}
	for _, s := range c.flow.Steps {
		if state[s.ID] == 0 && !visit(s.ID) {
			return
		}
	}
}
