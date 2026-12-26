package grading

import (
	"errors"
	"testing"
)

// With the default band a low confidence is uncertain whatever the answer and however many options
// are accepted or skip the question. High and medium give the verdict of the answer.
func TestStated_VerdictsUnderTheDefaultBand(t *testing.T) {
	questions := map[string]Question{
		"expects yes": {Name: "q", Type: Boolean, Expect: true, Options: []string{Yes, No}, Accept: []string{Yes}},
		"expects no":  {Name: "q", Type: Boolean, Options: []string{Yes, No}, Accept: []string{No}},
		"many accepted": {Name: "q", Type: Choice, Options: []string{"a", "b", "c", "d", "none"},
			Accept: []string{"a", "b", "c", "d"}},
		"one accepted": {Name: "q", Type: Choice, Options: []string{"a", "b", "c", "d", "none"}, Accept: []string{"a"}},
		"skips": {Name: "q", Type: Scale, Options: []string{"nothing", "one", "two", "three"},
			Accept: []string{"one"}, SkipOn: []string{"nothing"}},
		"accepts all that do not skip": {Name: "q", Type: Scale, Options: []string{"nothing", "one", "two"},
			Accept: []string{"one", "two"}, SkipOn: []string{"nothing"}},
	}
	for name, q := range questions {
		for _, chosen := range q.Options {
			want := Fail
			for _, a := range q.Accept {
				if a == chosen {
					want = Pass
				}
			}
			for _, s := range q.SkipOn {
				if s == chosen {
					want = Skipped
				}
			}
			for c, verdict := range map[Confidence]Verdict{High: want, Medium: want, Low: Uncertain} {
				a, err := Stated(q, chosen, c)
				if err != nil {
					t.Fatalf("%s: Stated(%s, %s): %v", name, chosen, c, err)
				}
				got, err := scoreQuestion(q, DefaultThreshold, a)
				if err != nil || got.Verdict != verdict {
					t.Errorf("%s: %s at %s = %v, %v, want %s", name, chosen, c, got.Verdict, err, verdict)
				}
				if q.Type != Boolean {
					if total := sum(a.Dist, q.Options); total < 1-epsilon || total > 1+epsilon {
						t.Errorf("%s: %s at %s adds up to %v", name, chosen, c, total)
					}
				}
			}
		}
	}
}

// A band stricter than the default takes a high confidence only.
func TestStated_StrictBand(t *testing.T) {
	q := Question{Name: "q", Type: Boolean, Expect: true}
	for c, want := range map[Confidence]Verdict{High: Pass, Medium: Uncertain, Low: Uncertain} {
		a, err := Stated(q, Yes, c)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := scoreQuestion(q, Threshold{Pass: 0.9, Fail: 0.1}, a); got.Verdict != want {
			t.Errorf("%s = %s, want %s", c, got.Verdict, want)
		}
	}
}

func TestStated_RefusesWhatWasNotAsked(t *testing.T) {
	choice := Question{Name: "q", Type: Choice, Options: []string{"a", "none"}, Accept: []string{"a"}}
	for name, tc := range map[string]struct {
		q      Question
		chosen string
		c      Confidence
	}{
		"confidence": {choice, "a", "certain"},
		"option":     {choice, "b", High},
		"boolean":    {Question{Name: "q", Type: Boolean}, "maybe", High},
	} {
		if _, err := Stated(tc.q, tc.chosen, tc.c); !errors.Is(err, ErrBadAnswer) {
			t.Errorf("%s: err = %v, want ErrBadAnswer", name, err)
		}
	}
}
