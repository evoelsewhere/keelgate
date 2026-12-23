// Package effort is the one vocabulary of reasoning efforts that the gateway,
// the agent resources and the harnesses share.
package effort

import "slices"

// Level is one reasoning effort.
type Level string

// The levels, lowest first.
const (
	Low    Level = "low"
	Medium Level = "medium"
	High   Level = "high"
	XHigh  Level = "xhigh"
	Max    Level = "max"
)

var levels = []Level{Low, Medium, High, XHigh, Max}

// Levels returns the vocabulary, lowest first.
func Levels() []Level { return slices.Clone(levels) }

// Rank is the position of l in the vocabulary, or -1 for a value outside it.
func Rank(l Level) int { return slices.Index(levels, l) }

// Valid reports whether l is in the vocabulary.
func Valid(l Level) bool { return Rank(l) >= 0 }
