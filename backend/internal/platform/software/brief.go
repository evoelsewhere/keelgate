package software

import (
	"fmt"
	"slices"
	"strings"
)

// GuideFile is the file of a sandbox's workspace that holds what the agent was told about its software.
const GuideFile = ".keelgate/software.md"

// DockerSentence tells an agent what it must not try. A run with services adds ComposeSentence.
const (
	DockerSentence  = "Docker and `docker compose` do not exist here."
	ComposeSentence = "The listed services take the place of a project's Compose file."
)

// RestartSentence names the way back when a service stops.
const RestartSentence = "When a service stops, call provision_sandbox: it starts the service again and says why it stopped."

// Summary is one line with the names and versions of the software, for the instructions of a run and for the list of
// environments. It is empty without software. Tools that came with another entry are left out.
func (r Resolved) Summary() string {
	var names []string
	for _, i := range slices.Concat(r.Services, r.Tools) {
		if !i.Implicit {
			names = append(names, i.Title())
		}
	}
	return strings.Join(names, ", ")
}

// Problem is a service that does not run, or one that was started again, with the reason.
type Problem struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Restarted reports a service that stopped and runs again.
	Restarted bool `json:"restarted,omitempty"`
}

// Guide is what the agent is told when its sandbox is ready, and what GuideFile holds: for each service its address,
// variables and usage, for each tool its commands and usage. It is empty without software and problems.
func (r Resolved) Guide(password string, problems []Problem) string {
	if r.Empty() {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Software in this sandbox\n\n" + DockerSentence)
	if len(r.Services) > 0 {
		b.WriteString(" " + ComposeSentence)
	}
	b.WriteString("\n")
	for _, s := range r.Services {
		i := slices.IndexFunc(problems, func(p Problem) bool { return p.Name == s.Name })
		if i >= 0 && !problems[i].Restarted {
			fmt.Fprintf(&b, "\n## %s: not running\n%s\n", s.Title(), problems[i].Reason)
			continue
		}
		fmt.Fprintf(&b, "\n## %s on localhost:%d\n", s.Title(), s.Port)
		if i >= 0 {
			fmt.Fprintf(&b, "It stopped and was started again: %s\n", problems[i].Reason)
		}
		writeVariables(&b, fill(s.Variables, password))
		b.WriteString(s.Usage + "\n")
	}
	for _, t := range r.Tools {
		fmt.Fprintf(&b, "\n## %s\n", t.Title())
		if len(t.Commands) > 0 {
			b.WriteString("Commands: " + strings.Join(t.Commands, ", ") + "\n")
		}
		writeVariables(&b, fill(t.Variables, password))
		b.WriteString(t.Usage + "\n")
	}
	if len(r.Services) > 0 {
		b.WriteString("\n" + RestartSentence + "\n")
	}
	return b.String()
}

func writeVariables(b *strings.Builder, variables []Variable) {
	for _, v := range variables {
		b.WriteString(v.Name + "=" + v.Value + "\n")
	}
}
