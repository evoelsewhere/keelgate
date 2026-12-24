package declarative

import "testing"

func TestSameWriter(t *testing.T) {
	file, console := "5f0c-uuid", ConsoleUID("1")
	one, other := RepositoryUID("a", KindAgents, "po"), RepositoryUID("b", KindAgents, "po")
	for name, tc := range map[string]struct {
		a, b string
		want bool
	}{
		"two files":            {file, "other-uuid", true},
		"file and console":     {file, console, true},
		"file and import":      {file, one, false},
		"console and import":   {console, one, false},
		"items of one import":  {one, RepositoryUID("a", KindTriggers, "t"), true},
		"items of two imports": {one, other, false},
	} {
		if got := SameWriter(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: SameWriter(%q, %q) = %v, want %v", name, tc.a, tc.b, got, tc.want)
		}
	}
}
