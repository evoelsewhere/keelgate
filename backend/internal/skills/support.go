package skills

// What each harness uses of a plugin
// (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, decision 2). The API
// returns this table and run start delivers by it, so they cannot differ.

import (
	"fmt"
	"slices"
	"strings"

	sessionclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
	"github.com/evoelsewhere/keelgate/backend/internal/skills/source"
)

// The state of a part in a harness.
const (
	useYes     = "yes"
	useAccept  = "accept"
	useGateway = "gateway"
	useNo      = "no"
)

// Use is what one harness does with a part.
type Use struct {
	Harness string `json:"harness"`
	State   string `json:"state"`
	// Note is set for a "no" and where a limit applies.
	Note string `json:"note,omitempty"`
}

// Support returns what each harness does with c, in the order of the harnesses.
func Support(c source.Component) []Use {
	out := make([]Use, 0, len(harnesses.IDs()))
	for _, h := range harnesses.IDs() {
		state, note := usable(c, h)
		out = append(out, Use{Harness: h, State: state, Note: note})
	}
	return out
}

// pluginSupport is Support with the name each harness knows a command or agent
// of plugin by.
func pluginSupport(plugin string, c source.Component) []Use {
	out := Support(c)
	if c.Kind != skillsclient.KindCommand && c.Kind != skillsclient.KindAgent {
		return out
	}
	for i, u := range out {
		if u.State == useNo {
			continue
		}
		name := sessionclient.PluginPartName(u.Harness, c.Kind, sessionclient.PluginFolder(plugin), c.Name)
		var call string
		switch {
		case c.Kind == skillsclient.KindAgent:
			call = "Its name here is " + name + "."
		case u.Harness == harnesses.Codex:
			call = "Call it as $" + name + "."
		default:
			call = "Call it as /" + name + "."
		}
		out[i].Note = strings.TrimSpace(call + " " + u.Note)
	}
	return out
}

// noPartReasons are the kinds that no harness uses.
var noPartReasons = map[string]string{
	skillsclient.KindLSPServer:   "Language servers would run outside the sandbox.",
	skillsclient.KindMonitor:     "Monitors would run outside the sandbox.",
	skillsclient.KindOutputStyle: "Output styles are not used here.",
	skillsclient.KindTheme:       "Themes are not used here.",
	skillsclient.KindApp:         "ChatGPT apps are not used here.",
	skillsclient.KindExtension:   "Copilot extensions are not used here.",
	"workflow":                   "It is JavaScript that would run inside the harness, outside the sandbox.",
	"mod":                        "It is JavaScript that would run inside the harness, outside the sandbox.",
	"bin":                        "Its files are in the plugin's folder in the sandbox; they are not put on the PATH.",
	"channel":                    "Channels are not used here.",
	"eval":                       "Evals test the plugin and are not part of a run.",
}

// skillUses is the Support of a skill, which every harness uses.
func skillUses() []Use {
	out := make([]Use, 0, len(harnesses.IDs()))
	for _, h := range harnesses.IDs() {
		out = append(out, Use{Harness: h, State: useYes})
	}
	return out
}

// usable says what harness does with c, and why where that needs saying.
func usable(c source.Component, harness string) (state, note string) {
	if c.Problem != "" {
		return useNo, c.Problem
	}
	if !harnesses.Valid(harness) {
		return useNo, "This harness is not known."
	}
	label := harnessLabel(harness)
	switch c.Kind {
	case skillsclient.KindCommand, skillsclient.KindRule:
		return useYes, ""
	case skillsclient.KindAgent:
		if harness != harnesses.ClaudeCode && c.Agent != nil && len(c.Agent.Tools) > 0 {
			return useYes, "Tool limits do not apply in " + label + "."
		}
		return useYes, ""
	case skillsclient.KindHook:
		return hookUse(c.Hook, harness, label)
	case skillsclient.KindMCPServer:
		return serverUse(c.Server)
	}
	if reason := noPartReasons[c.Kind]; reason != "" {
		return useNo, reason
	}
	return useNo, "This part is not used here."
}

func harnessLabel(id string) string {
	for _, h := range harnesses.All() {
		if h.ID == id {
			return h.Label
		}
	}
	return id
}

func hookUse(h *source.HookPart, harness, label string) (string, string) {
	if harness != harnesses.ClaudeCode {
		return useNo, label + " does not run hooks from plugins here."
	}
	if h == nil {
		return useNo, "The hook has no definition."
	}
	switch {
	case h.Format != "" && h.Format != string(source.FormatClaude) && h.Format != string(source.FormatCodex):
		return useNo, fmt.Sprintf("Only hooks in the Claude Code format run. This one is in the %s format.", formatLabel(h.Format))
	case h.Type != "command":
		return useNo, "Only Claude Code hooks of the type command run. " + hookTypeNote(h.Type)
	case h.If != "":
		return useNo, `Hooks with an "if" condition do not run.`
	case !slices.Contains(harnesses.ClaudeHookEvents, h.Event):
		return useNo, "The event " + h.Event + " is not supported here."
	case !harnesses.ReadableHookMatcher(h.Matcher):
		return useNo, "Its matcher " + h.Matcher + " is a pattern that is not supported here, such as one with a lookahead."
	}
	return useAccept, ""
}

func formatLabel(f string) string {
	switch source.Format(f) {
	case source.FormatCursor:
		return "Cursor"
	case source.FormatCopilot:
		return "Copilot"
	}
	return "Agent Plugins"
}

func hookTypeNote(t string) string {
	switch t {
	case "http":
		return "This one calls a web address."
	case "prompt":
		return "This one asks a model."
	case "agent":
		return "This one starts an agent."
	case "mcp_tool":
		return "This one calls a tool of an MCP server."
	}
	return "This one is of another type."
}

func serverUse(s *source.ServerPart) (string, string) {
	switch {
	case s == nil:
		return useNo, "The server has no definition."
	case s.Transport == skillsclient.TransportStdio:
		return useAccept, ""
	case localAddress(s.URL):
		return useNo, "Its address is on the local machine, so it cannot be added."
	}
	return useGateway, "It becomes a server of the tool gateway. An admin adds it there."
}

// localAddress reports an address of the machine the server's author ran it on.
func localAddress(raw string) bool {
	_, rest, ok := strings.Cut(strings.ToLower(raw), "://")
	if !ok {
		return false
	}
	host, _, _ := strings.Cut(rest, "/")
	if _, after, has := strings.Cut(host, "@"); has {
		host = after
	}
	if strings.HasPrefix(host, "[::1]") {
		return true
	}
	host, _, _ = strings.Cut(host, ":")
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasPrefix(host, "127.") || host == "0.0.0.0"
}

// isProgram reports whether c runs a program that an admin has to accept.
func isProgram(c source.Component) bool {
	for _, h := range harnesses.IDs() {
		if state, _ := usable(c, h); state == useAccept {
			return true
		}
	}
	return false
}

// someHarnessUses reports whether c does anything anywhere.
func someHarnessUses(c source.Component) bool {
	return slices.ContainsFunc(Support(c), func(u Use) bool { return u.State != useNo })
}

// kindNouns name the kinds for the line a bundle gives about what is left out.
var kindNouns = map[string][2]string{
	skillsclient.KindCommand: {"command", "commands"}, skillsclient.KindAgent: {"agent", "agents"}, skillsclient.KindRule: {"rule", "rules"},
	skillsclient.KindHook: {"hook", "hooks"}, skillsclient.KindMCPServer: {"MCP server", "MCP servers"},
	skillsclient.KindLSPServer: {"language server", "language servers"}, skillsclient.KindOutputStyle: {"output style", "output styles"},
	skillsclient.KindApp: {"ChatGPT app", "ChatGPT apps"}, skillsclient.KindExtension: {"Copilot extension", "Copilot extensions"},
	skillsclient.KindTheme: {"theme", "themes"}, skillsclient.KindMonitor: {"monitor", "monitors"}, skillsclient.KindOther: {"other part", "other parts"},
	"workflow": {"workflow", "workflows"}, "bin": {"program folder", "program folders"}, "channel": {"channel", "channels"},
	"eval": {"eval", "evals"}, "mod": {"mod", "mods"},
}

// kindOrder lists the kinds in the order they are counted.
var kindOrder = []string{
	skillsclient.KindCommand, skillsclient.KindAgent, skillsclient.KindRule, skillsclient.KindHook, skillsclient.KindMCPServer, skillsclient.KindLSPServer,
	skillsclient.KindOutputStyle, skillsclient.KindApp, skillsclient.KindExtension, skillsclient.KindTheme, skillsclient.KindMonitor,
	"workflow", "bin", "channel", "eval", "mod", skillsclient.KindOther,
}

// leftOutLines names, per harness, what it leaves out of components.
func leftOutLines(components []source.Component) map[string][]string {
	out := map[string][]string{}
	for _, h := range harnesses.IDs() {
		n := map[string]int{}
		for _, c := range components {
			if state, _ := usable(c, h); state == useNo {
				n[c.Kind]++
			}
		}
		lines := []string{}
		for _, kind := range kindOrder {
			noun := kindNouns[kind]
			switch count := n[kind]; {
			case count == 1:
				lines = append(lines, "1 "+noun[0])
			case count > 1:
				lines = append(lines, fmt.Sprintf("%d %s", count, noun[1]))
			}
		}
		out[h] = lines
	}
	return out
}
