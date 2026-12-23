package software

import (
	"slices"
	"strings"
	"testing"
)

// ToolPath names the folder of every tool, so that a tool a sandbox mounts is found whatever it is, and no service.
func TestToolPath(t *testing.T) {
	folders := strings.Split(Default().ToolPath(), ":")
	for _, e := range Default().Entries() {
		if got := slices.Contains(folders, Root+"/"+e.Name+"/exports"); got != (e.Kind == KindTool) {
			t.Errorf("%s (%s): in the path = %v", e.Name, e.Kind, got)
		}
	}
}
