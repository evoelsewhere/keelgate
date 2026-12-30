package agents

// The rule that compares two versions of an agent, one case at a time. It looks for a version that broke something and
// spends few runs on it. Runs of one agent on one case differ by chance, so a case that fails at first is run again with
// both versions before anything is said about it.
//
//  1. A case counts when the present version passes it three times of three. Results of the last days are used again.
//  2. The new version runs once. When it fails it runs up to two times more.
//  3. When it passes at most once of three, both versions run three times more, in turn.
//  4. The new version is worse when it passes at most one of those three and the present one at least two.
//
// A run that decides nothing any more is left out.

// evalSide says which of the two versions a run tries.
type evalSide string

const (
	sideBefore evalSide = "before"
	sideAfter  evalSide = "after"
)

// evalRound is what a run is for.
type evalRound string

const (
	roundBase    evalRound = "base"
	roundScreen  evalRound = "screen"
	roundConfirm evalRound = "confirm"
)

const (
	evalTries = 3
	// evalMost is how many passes of three still count as failing.
	evalMost = 1
)

// CaseVerdict is what a comparison says about one case.
type CaseVerdict string

// The verdicts of a case. There is none for a version that is better: a few runs cannot show it.
const (
	CaseSame  CaseVerdict = "same"
	CaseWorse CaseVerdict = "worse"
	// CaseUnsure is a case that the present version failed as well when both ran again.
	CaseUnsure CaseVerdict = "unsure"
	// CaseUnstable is one that the present version does not pass three times of three, so it can tell nothing.
	CaseUnstable CaseVerdict = "unstable"
	// CaseBroken is one whose runs kept ending without a result.
	CaseBroken CaseVerdict = "broken"
)

// caseTally is what is known of one case, passes in the order of the runs. A run without a result is not in it.
type caseTally struct {
	base          []bool
	screen        []bool
	confirmBefore []bool
	confirmAfter  []bool
}

// evalStep is the next run of a case.
type evalStep struct {
	side  evalSide
	round evalRound
}

func tally(results []bool) (passed, failed int) {
	for _, ok := range results {
		if ok {
			passed++
		} else {
			failed++
		}
	}
	return passed, failed
}

// next returns the run that a case needs, or its verdict when it needs none.
func (c caseTally) next() (*evalStep, CaseVerdict) {
	passed, failed := tally(c.base)
	switch {
	case failed > 0:
		return nil, CaseUnstable
	case passed < evalTries:
		return &evalStep{sideBefore, roundBase}, ""
	}

	passed, failed = tally(c.screen)
	switch {
	case failed == 0 && passed > 0 || passed > evalMost:
		return nil, CaseSame
	case evalTries-failed > evalMost:
		return &evalStep{sideAfter, roundScreen}, ""
	}

	oldPassed, oldFailed := tally(c.confirmBefore)
	newPassed, newFailed := tally(c.confirmAfter)
	oldFails, newFails := evalTries-oldFailed <= evalMost, evalTries-newFailed <= evalMost
	oldPasses, newPasses := oldPassed > evalMost, newPassed > evalMost
	switch {
	case newPasses:
		return nil, CaseSame
	case oldFails:
		return nil, CaseUnsure
	case oldPasses && newFails:
		return nil, CaseWorse
	case oldPasses, !newFails && len(c.confirmAfter) < len(c.confirmBefore):
		return &evalStep{sideAfter, roundConfirm}, ""
	}
	return &evalStep{sideBefore, roundConfirm}, ""
}

// TrialVerdict is what a comparison says.
type TrialVerdict string

// The verdicts of a comparison.
const (
	// TrialWorse has a case that the new version broke.
	TrialWorse TrialVerdict = "worse"
	// TrialNoDifference found none among the cases that count. Small losses stay unseen.
	TrialNoDifference TrialVerdict = "no_difference"
	// TrialUnsure has no case that broke for sure, and one that could not be told or fewer than half that count.
	TrialUnsure TrialVerdict = "unsure"
)

func trialVerdict(cases []CaseVerdict) TrialVerdict {
	same, unsure, unstable := 0, 0, 0
	for _, v := range cases {
		switch v {
		case CaseWorse:
			return TrialWorse
		case CaseSame:
			same++
		case CaseUnsure, CaseBroken:
			unsure++
		case CaseUnstable:
			unstable++
		}
	}
	if same == 0 || unsure > 0 || same < unstable {
		return TrialUnsure
	}
	return TrialNoDifference
}
