package agents

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Evals compare two versions of an agent on cases that were taken from its real work.

const (
	maxEvalCases       = 50
	maxCaseName        = 120
	maxCaseMessage     = 32 << 10
	maxCaseCommand     = 8 << 10
	maxCaseQuestions   = 5
	maxCaseQuestion    = 500
	maxCaseOutput      = 4 << 10
	baseResultsFor     = 7 * 24 * time.Hour
	maxTrialRunTime    = time.Hour
	maxCaseErrors      = 3
	defaultTrialUSD    = 20
	maxTrialUSD        = 1000
	listedTrials       = 20
	maxRunsOfOneCase   = 4 * evalTries
	staleCheckingAfter = 3 * maxCheckTimeout
	// startingFor is how long a run that is recorded may not exist yet: the process that recorded it is about to create it.
	// The event that names the budget which stopped a run may be as late.
	startingFor = time.Minute
	// limitStep is the smallest difference between two limits in USD that the store keeps.
	limitStep = 0.0001
	// maxSealWait is how long the run that prepares a folder may wait for its agent, which is busy.
	maxSealWait = time.Hour
)

// SealState is how far the folder of a case is.
type SealState string

// The states of a folder.
const (
	SealWaiting SealState = "waiting"
	SealRunning SealState = "running"
	SealReady   SealState = "ready"
	SealFailed  SealState = "failed"
)

// EvalCase is one piece of work that tells whether an agent does it right.
type EvalCase struct {
	ID          string `json:"id"`
	AgentTypeID string `json:"agent_type_id"`
	CaseBody
	// FromRunID is the run the case was made from.
	FromRunID string `json:"from_run_id,omitempty"`
	Revision  int    `json:"revision"`
	// Folder says whether the prepared folder is kept, and FolderError why it is not.
	Folder      SealState  `json:"folder"`
	FolderRunID string     `json:"folder_run_id,omitempty"`
	FolderError string     `json:"folder_error,omitempty"`
	PreparedAt  *time.Time `json:"prepared_at,omitempty"`
	// folderBegan is when the run that makes the folder was recorded.
	folderBegan *time.Time
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	TenantID string `json:"-"`
	SealKey  string `json:"-"`
}

// CaseBody is what a person writes of a case.
type CaseBody struct {
	Name string `json:"name"`
	// Message is the first message of each trial. It must hold what the agent needs from outside, such as the text of an
	// issue, since a trial reaches nothing.
	Message string `json:"message"`
	// PrepareCommand fills the folder that a trial starts in, with the access of the agent. It runs once.
	PrepareCommand string `json:"prepare_command"`
	// CheckCommand runs in the workspace when the agent is done. Exit code 0 passes.
	CheckCommand string `json:"check_command"`
	// Questions are asked of a model about the run. They advise and decide nothing.
	Questions []CaseQuestion `json:"questions"`
}

// CaseQuestion is a yes or no question about a run, with the answer that is right.
type CaseQuestion struct {
	Question string `json:"question"`
	Expect   bool   `json:"expect"`
}

// CaseWrite is the body of a new case.
type CaseWrite struct {
	CaseBody
	FromRunID string `json:"from_run_id"`
}

// CaseChange is the body of a change of a case, whole. Revision and UpdatedAt are those that the caller read. The revision
// alone misses an edit of the name or the questions, after which earlier results still count.
type CaseChange struct {
	CaseBody
	Revision  int        `json:"revision"`
	UpdatedAt *time.Time `json:"updated_at"`
}

var (
	// ErrInvalidEval is returned for a case or a comparison that breaks a rule.
	ErrInvalidEval = errors.New("invalid eval")
	// ErrEvalConflict is returned when something else is in the way, such as a comparison that runs.
	ErrEvalConflict = errors.New("not now")
	errCaseChanged  = fmt.Errorf("%w: the case changed since it was read, or a comparison or its preparation runs", ErrEvalConflict)
)

func (b CaseBody) clean() (CaseBody, error) {
	b.Name, b.Message = strings.TrimSpace(b.Name), strings.TrimSpace(b.Message)
	b.PrepareCommand, b.CheckCommand = strings.TrimSpace(b.PrepareCommand), strings.TrimSpace(b.CheckCommand)
	b.Questions = append([]CaseQuestion{}, b.Questions...)
	switch {
	case b.Name == "" || utf8.RuneCountInString(b.Name) > maxCaseName:
		return b, fmt.Errorf("%w: name must be 1 to %d characters", ErrInvalidEval, maxCaseName)
	case b.Message == "" || len(b.Message) > maxCaseMessage:
		return b, fmt.Errorf("%w: message must be 1 to %d bytes", ErrInvalidEval, maxCaseMessage)
	case b.CheckCommand == "":
		return b, fmt.Errorf("%w: check_command is empty, so nothing would tell a pass from a failure", ErrInvalidEval)
	case len(b.PrepareCommand) > maxCaseCommand || len(b.CheckCommand) > maxCaseCommand:
		return b, fmt.Errorf("%w: a command must be %d bytes or fewer", ErrInvalidEval, maxCaseCommand)
	case strings.ContainsRune(b.PrepareCommand+b.CheckCommand, 0):
		return b, fmt.Errorf("%w: a command holds a NUL", ErrInvalidEval)
	case len(b.Questions) > maxCaseQuestions:
		return b, fmt.Errorf("%w: at most %d questions", ErrInvalidEval, maxCaseQuestions)
	}
	for i := range b.Questions {
		q := &b.Questions[i]
		if q.Question = strings.TrimSpace(q.Question); q.Question == "" || utf8.RuneCountInString(q.Question) > maxCaseQuestion {
			return b, fmt.Errorf("%w: a question must be 1 to %d characters", ErrInvalidEval, maxCaseQuestion)
		}
	}
	if slices.ContainsFunc([]string{b.Message, b.PrepareCommand, b.CheckCommand}, knownKeys.MatchString) {
		return b, fmt.Errorf("%w: it holds something that looks like a key or a token", ErrInvalidEval)
	}
	return b, nil
}

// sameTrial reports whether trials of a and b see and are held to the same. The name does not count, and neither do the
// questions, which decide nothing.
func (b CaseBody) sameTrial(o CaseBody) bool {
	return b.Message == o.Message && b.PrepareCommand == o.PrepareCommand && b.CheckCommand == o.CheckCommand
}

// TrialState is how far a comparison is.
type TrialState string

// The states of a comparison.
const (
	TrialQueued  TrialState = "queued"
	TrialRunning TrialState = "running"
	TrialDone    TrialState = "done"
	TrialStopped TrialState = "stopped"
)

// TrialCase is a case as it was when a comparison began.
type TrialCase struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
}

// TrialMemory is a note that both versions of a comparison work with, as it was when the comparison began.
type TrialMemory struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	// Start is true for one that each run starts with. The others are there for recall.
	Start bool `json:"start"`
}

// EvalTrial is a comparison of two versions.
type EvalTrial struct {
	ID          string                 `json:"id"`
	AgentTypeID string                 `json:"agent_type_id"`
	Before      AgentVersion           `json:"before"`
	After       AgentVersion           `json:"after"`
	Changes     []ConfigChange         `json:"changes"`
	Cases       []TrialCase            `json:"cases"`
	Memories    []TrialMemory          `json:"memories"`
	GraderModel string                 `json:"grader_model,omitempty"`
	LimitUSD    float64                `json:"limit_usd"`
	State       TrialState             `json:"state"`
	Verdict     TrialVerdict           `json:"verdict"`
	Verdicts    map[string]CaseVerdict `json:"case_verdicts"`
	StopReason  string                 `json:"stop_reason,omitempty"`
	CreatedBy   string                 `json:"created_by"`
	CreatedAt   time.Time              `json:"created_at"`
	EndedAt     *time.Time             `json:"ended_at,omitempty"`
	// Results are filled when one comparison is read, and SpentUSD and Runs count them in a list too.
	Results  []EvalResult `json:"results,omitempty"`
	SpentUSD float64      `json:"spent_usd"`
	Runs     int          `json:"runs"`
	// Reused counts the results of the present version that earlier comparisons left.
	Reused map[string]int `json:"reused,omitempty"`

	TenantID  string `json:"-"`
	BeforeKey string `json:"-"`
	AfterKey  string `json:"-"`
}

func (t EvalTrial) open() bool { return t.State == TrialQueued || t.State == TrialRunning }

// ResultState is how far one run of a comparison is.
type ResultState string

// The states of a result.
const (
	ResultRunning  ResultState = "running"
	ResultChecking ResultState = "checking"
	ResultDone     ResultState = "done"
	// ResultError is a run that says nothing about the version, such as one whose sandbox was lost.
	ResultError ResultState = "error"
)

// EvalResult is one run of one version on one case.
type EvalResult struct {
	ID     string      `json:"id"`
	CaseID string      `json:"case_id"`
	Side   evalSide    `json:"side"`
	Round  evalRound   `json:"round"`
	RunID  string      `json:"run_id"`
	State  ResultState `json:"state"`
	Passed *bool       `json:"passed"`
	// Output is the end of what the check wrote, or why there is no result.
	Output    string       `json:"output"`
	Answers   []CaseAnswer `json:"answers"`
	CostUSD   float64      `json:"cost_usd"`
	StartedAt time.Time    `json:"started_at"`
	EndedAt   *time.Time   `json:"ended_at,omitempty"`

	TenantID   string `json:"-"`
	TrialID    string `json:"-"`
	Revision   int    `json:"-"`
	VersionKey string `json:"-"`
	// questionsUSD is the part of CostUSD that asking the questions of the case took.
	questionsUSD float64
	// stops is why no further run of the comparison can go on, "" when one can.
	stops string
}

// CaseAnswer is what a model said to a question about a run.
type CaseAnswer struct {
	Question string `json:"question"`
	// Verdict is pass, fail or uncertain, or error when the model gave no answer.
	Verdict string `json:"verdict"`
	Reason  string `json:"reason,omitempty"`
}

// EvalGate says what happens to a new version that no comparison tried.
type EvalGate string

// The gates.
const (
	GateOff  EvalGate = "off"
	GateWarn EvalGate = "warn"
	// GateHold refuses to save a version until a comparison of exactly that version ended without a worse case, or a
	// person gives a reason to go on.
	GateHold EvalGate = "hold"
)

var evalGates = []EvalGate{GateOff, GateWarn, GateHold}

// tallyOf sorts the results of one case into its tally. base are the passes of the present version from before.
func tallyOf(caseID string, base []bool, results []EvalResult) (t caseTally, errs int, active bool) {
	t.base = slices.Clone(base)
	for _, r := range results {
		if r.CaseID != caseID {
			continue
		}
		switch r.State {
		case ResultError:
			errs++
			continue
		case ResultRunning, ResultChecking:
			active = true
			continue
		case ResultDone:
		}
		passed := r.Passed != nil && *r.Passed
		switch {
		case r.Round == roundBase:
			t.base = append(t.base, passed)
		case r.Round == roundScreen:
			t.screen = append(t.screen, passed)
		case r.Side == sideBefore:
			t.confirmBefore = append(t.confirmBefore, passed)
		default:
			t.confirmAfter = append(t.confirmAfter, passed)
		}
	}
	return t, errs, active
}
