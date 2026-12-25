package architecture

import (
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/agents"
	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// The inference gateway reads the runs table and cannot import the agents package, so it lists the open states itself.
// A new RunState has to be sorted into open or ended in the agents package, and an open one fails here until the
// gateway knows it. One that is ended needs nothing: the gateway takes every state it does not list for ended.
func TestInferenceGatewayKnowsTheOpenRunStates(t *testing.T) {
	var open []string
	for _, s := range agents.AllRunStates() {
		if !s.Terminal() {
			open = append(open, string(s))
		}
	}
	listed := inferencegw.OpenRunStates()
	slices.Sort(open)
	slices.Sort(listed)
	if !slices.Equal(open, listed) {
		t.Errorf("inferencegw.OpenRunStates() = %v, and the agents package has %v open", listed, open)
	}
}
