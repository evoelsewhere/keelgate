package agents

import (
	"math/rand/v2"
	"testing"
)

const yes, no = true, false

func TestCaseTally_Next(t *testing.T) {
	base := []bool{yes, yes, yes}
	for name, tc := range map[string]struct {
		c       caseTally
		step    evalStep
		verdict CaseVerdict
	}{
		"nothing yet":                          {caseTally{}, evalStep{sideBefore, roundBase}, ""},
		"the present version passed twice":     {caseTally{base: base[:2]}, evalStep{sideBefore, roundBase}, ""},
		"the present version failed once":      {caseTally{base: []bool{yes, no}}, evalStep{}, CaseUnstable},
		"the new version's turn":               {caseTally{base: base}, evalStep{sideAfter, roundScreen}, ""},
		"it passes at once":                    {caseTally{base: base, screen: []bool{yes}}, evalStep{}, CaseSame},
		"it fails at first":                    {caseTally{base: base, screen: []bool{no}}, evalStep{sideAfter, roundScreen}, ""},
		"it fails and passes":                  {caseTally{base: base, screen: []bool{no, yes}}, evalStep{sideAfter, roundScreen}, ""},
		"two of three":                         {caseTally{base: base, screen: []bool{no, yes, yes}}, evalStep{}, CaseSame},
		"two failures need no third":           {caseTally{base: base, screen: []bool{no, no}}, evalStep{sideBefore, roundConfirm}, ""},
		"then the new one":                     {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes}}, evalStep{sideAfter, roundConfirm}, ""},
		"in turn":                              {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes}, confirmAfter: []bool{no}}, evalStep{sideBefore, roundConfirm}, ""},
		"both sides told":                      {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes, yes}, confirmAfter: []bool{no, no}}, evalStep{}, CaseWorse},
		"the present one is told, the new not": {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes, yes}, confirmAfter: []bool{no, yes}}, evalStep{sideAfter, roundConfirm}, ""},
		"the new one is told, the present not": {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes, no}, confirmAfter: []bool{no, no}}, evalStep{sideBefore, roundConfirm}, ""},
		"it passes when run again":             {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{yes, no}, confirmAfter: []bool{yes, yes}}, evalStep{}, CaseSame},
		"the present one fails now as well":    {caseTally{base: base, screen: []bool{no, no}, confirmBefore: []bool{no, no}, confirmAfter: []bool{no}}, evalStep{}, CaseUnsure},
	} {
		t.Run(name, func(t *testing.T) {
			step, verdict := tc.c.next()
			var got evalStep
			if step != nil {
				got = *step
			}
			if got != tc.step || verdict != tc.verdict {
				t.Errorf("got %+v %q, want %+v %q", got, verdict, tc.step, tc.verdict)
			}
		})
	}
}

func TestTrialVerdict(t *testing.T) {
	for name, tc := range map[string]struct {
		cases []CaseVerdict
		want  TrialVerdict
	}{
		"one is worse":                   {[]CaseVerdict{CaseSame, CaseUnsure, CaseWorse}, TrialWorse},
		"all the same":                   {[]CaseVerdict{CaseSame, CaseSame}, TrialNoDifference},
		"an unstable case tells nothing": {[]CaseVerdict{CaseSame, CaseUnstable}, TrialNoDifference},
		"most cases tell nothing":        {[]CaseVerdict{CaseSame, CaseUnstable, CaseUnstable, CaseUnstable, CaseUnstable}, TrialUnsure},
		"two of five count":              {[]CaseVerdict{CaseSame, CaseSame, CaseUnstable, CaseUnstable, CaseUnstable}, TrialUnsure},
		"one of many broke":              {[]CaseVerdict{CaseWorse, CaseUnstable, CaseUnstable}, TrialWorse},
		"only unstable ones":             {[]CaseVerdict{CaseUnstable}, TrialUnsure},
		"one not sure":                   {[]CaseVerdict{CaseSame, CaseUnsure}, TrialUnsure},
		"one without results":            {[]CaseVerdict{CaseSame, CaseBroken}, TrialUnsure},
		"no case":                        {nil, TrialUnsure},
	} {
		if got := trialVerdict(tc.cases); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}

// compare plays one case with versions that pass with the given chances, and counts the runs.
func compare(r *rand.Rand, before, after float64) (CaseVerdict, int) {
	var c caseTally
	for runs := 0; ; runs++ {
		step, verdict := c.next()
		if step == nil {
			return verdict, runs
		}
		p, list := before, &c.base
		switch *step {
		case evalStep{sideAfter, roundScreen}:
			p, list = after, &c.screen
		case evalStep{sideAfter, roundConfirm}:
			p, list = after, &c.confirmAfter
		case evalStep{sideBefore, roundConfirm}:
			list = &c.confirmBefore
		}
		*list = append(*list, r.Float64() < p)
	}
}

// What the rule promises: it seldom blames a version that did not change, and it finds one that broke.
func TestEvalRule_Rates(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	const sets = 4000
	rate := func(cases int, before, after float64) (worse, runs float64) {
		n, spent := 0, 0
		for range sets {
			var verdicts []CaseVerdict
			for range cases {
				v, k := compare(r, before, after)
				verdicts, spent = append(verdicts, v), spent+k
			}
			if trialVerdict(verdicts) == TrialWorse {
				n++
			}
		}
		return float64(n) / sets, float64(spent) / sets
	}
	for _, tc := range []struct {
		name          string
		cases         int
		before, after float64
		least, most   float64
	}{
		{"20 cases, nothing changed, 90% each", 20, .9, .9, 0, .03},
		{"20 cases, nothing changed, 80% each", 20, .8, .8, 0, .10},
		{"one case broke completely", 1, 1, 0, 1, 1},
		{"5 of 5 cases broke", 5, .95, .2, .95, 1},
	} {
		worse, runs := rate(tc.cases, tc.before, tc.after)
		t.Logf("%s: worse in %.1f%%, %.1f runs", tc.name, 100*worse, runs)
		if worse < tc.least || worse > tc.most {
			t.Errorf("%s: worse in %.1f%%, want %.0f to %.0f%%", tc.name, 100*worse, 100*tc.least, 100*tc.most)
		}
	}
}
