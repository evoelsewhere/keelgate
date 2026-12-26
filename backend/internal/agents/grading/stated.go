package grading

import (
	"fmt"
	"slices"
)

// Confidence is how sure a chat model says it is of an answer.
type Confidence string

const (
	High   Confidence = "high"
	Medium Confidence = "medium"
	Low    Confidence = "low"
)

// statedProbability is the probability that stands for each word. A chat model gives no
// calibrated probability, so these are fixed points placed against DefaultThreshold: high and
// medium pass or fail, and low is uncertain. A stricter band, such as pass 0.9, takes high only.
var statedProbability = map[Confidence]float64{High: 0.95, Medium: 0.8, Low: 0.6}

// Yes and No are the answers to a boolean question.
const (
	Yes = "yes"
	No  = "no"
)

// Stated turns the one answer a chat model chose, and how sure it said it was, into the Answer
// Score reads. This is the only place where words become probabilities.
//
// The chosen answer gets the probability p of its word. The rest, 1-p, is the chance that the
// model is wrong, so it goes to the answers that would change the verdict: from an accepted
// answer to those that fail, and from any other to the accepted ones. Spread over every answer
// instead, a doubt between two accepted options would turn into a pass.
func Stated(q Question, chosen string, c Confidence) (Answer, error) {
	p, ok := statedProbability[c]
	if !ok {
		return Answer{}, fmt.Errorf("%w: confidence is not high, medium or low", ErrBadAnswer)
	}
	if q.Type == Boolean {
		switch chosen {
		case Yes:
			return Answer{P: p}, nil
		case No:
			return Answer{P: 1 - p}, nil
		}
		return Answer{}, fmt.Errorf("%w: not yes or no", ErrBadAnswer)
	}
	if !slices.Contains(q.Options, chosen) {
		return Answer{}, fmt.Errorf("%w: not one of the answers", ErrBadAnswer)
	}
	dist := map[string]float64{chosen: p}
	against := q.against(chosen)
	for _, name := range against {
		dist[name] = (1 - p) / float64(len(against))
	}
	return Answer{Dist: dist}, nil
}

// against lists the answers that give another verdict than chosen does.
func (q Question) against(chosen string) []string {
	var accepted, failing, skipping []string
	for _, name := range q.Options {
		switch {
		case name == chosen:
		case slices.Contains(q.Accept, name):
			accepted = append(accepted, name)
		case slices.Contains(q.SkipOn, name):
			skipping = append(skipping, name)
		default:
			failing = append(failing, name)
		}
	}
	order := [][]string{accepted, failing, skipping}
	if slices.Contains(q.Accept, chosen) {
		order = [][]string{failing, skipping, accepted}
	}
	for _, names := range order {
		if len(names) > 0 {
			return names
		}
	}
	return nil
}
