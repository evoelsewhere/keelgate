package policy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The internet a factory gives its agents.
const (
	InternetAny   = "any"
	InternetHosts = "hosts"
	InternetNone  = "none"
)

// maxLimitEntries caps each list of a limit.
const maxLimitEntries = 500

// ErrFactoryLimit is what an agent or a trigger would use although its factory does not allow it.
var ErrFactoryLimit = errors.New("the limit of its factory does not allow")

// FactoryLimit is what the agents of a factory may use and cost, beside what their maker holds. A list that is nil allows
// everything of its kind, and an empty one nothing.
//
// It bounds connections, tools, models, skills, hosts and money. It does not bound the scopes of the platform itself, such as
// that to start runs of another agent: only the maker of the agent bounds those.
type FactoryLimit struct {
	// Connections are names of connections, and of integrations for the triggers that listen on them.
	Connections []string `json:"connections"`
	// Tools are MCP servers, or one tool as server:tool.
	Tools []string `json:"tools"`
	// Models are family/name, or family/* for every model of a family.
	Models []string `json:"models"`
	// Skills are the slugs of skill bundles.
	Skills []string `json:"skills"`
	// Internet is one of the Internet constants, and Hosts what InternetHosts allows: a host, or *.example.com for those below it.
	// The hosts of an allowed connection are always reached.
	Internet string   `json:"internet"`
	Hosts    []string `json:"hosts,omitempty"`
	// MonthlyUSD is what the runs of the factory may cost in a calendar month before no more start, 0 for no limit.
	MonthlyUSD float64 `json:"monthly_usd,omitempty"`
}

// Limits reports whether the limit bounds anything.
func (l *FactoryLimit) Limits() bool {
	return l != nil && (l.Connections != nil || l.Tools != nil || l.Models != nil || l.Skills != nil || l.Internet != InternetAny || l.MonthlyUSD > 0)
}

// Clean trims and sorts the lists and checks the limit.
func (l *FactoryLimit) Clean() error {
	for name, list := range map[string]*[]string{"connections": &l.Connections, "tools": &l.Tools, "models": &l.Models, "skills": &l.Skills, "hosts": &l.Hosts} {
		if *list = tidyEntries(*list); len(*list) > maxLimitEntries {
			return fmt.Errorf("%s has more than %d entries", name, maxLimitEntries)
		}
	}
	for _, m := range l.Models {
		if family, name, ok := strings.Cut(m, "/"); !ok || family == "" || name == "" {
			return fmt.Errorf("model %q is neither family/name nor family/*", m)
		}
	}
	if l.Internet == "" {
		l.Internet = InternetAny
	}
	if !slices.Contains([]string{InternetAny, InternetHosts, InternetNone}, l.Internet) {
		return errors.New("internet is any, hosts or none")
	}
	if l.Internet != InternetHosts {
		l.Hosts = nil
	}
	if err := cleanHosts(l.Hosts); err != nil {
		return err
	}
	if l.MonthlyUSD < 0 || l.MonthlyUSD > 1_000_000 {
		return errors.New("monthly_usd is above 0 and at most 1000000")
	}
	return nil
}

// tidyEntries trims, sorts and deduplicates a list. Nil stays nil, since it allows everything.
func tidyEntries(list []string) []string {
	if list == nil {
		return nil
	}
	clean := []string{}
	for _, entry := range list {
		if entry = strings.TrimSpace(entry); entry != "" {
			clean = append(clean, entry)
		}
	}
	slices.Sort(clean)
	return slices.Compact(clean)
}

func cleanHosts(hosts []string) error {
	for i, h := range hosts {
		if strings.ContainsAny(h, " \t:/") || strings.Contains(strings.TrimPrefix(h, "*."), "*") {
			return fmt.Errorf("host %q is neither a host name nor *.example.com", h)
		}
		hosts[i] = strings.ToLower(h)
	}
	return nil
}

// Over names what the scopes of an agent use that the limit does not allow, in words.
func (l *FactoryLimit) Over(scopes []string) []string {
	if l == nil {
		return nil
	}
	var out []string
	for _, scope := range scopes {
		if what := l.refuses(scope); what != "" && !slices.Contains(out, what) {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}

// refuses says in words what the scope uses beyond the limit, "" for nothing.
func (l *FactoryLimit) refuses(scope string) string {
	parts := strings.Split(scope, ":")
	last := parts[len(parts)-1]
	switch {
	case parts[0] == "connection" && l.Connections != nil:
		name := ""
		if len(parts) > 2 {
			name = parts[1]
		}
		if !slices.Contains(l.Connections, name) {
			return named("the connection", name, "every connection")
		}
	case parts[0] == "egress" && last == "connect":
		if host := strings.Join(parts[1:len(parts)-1], ":"); !l.reaches(host) {
			return named("the host", host, "the open internet")
		}
	case last == "use":
		return l.refusesUse(scope, parts[0], parts[1:len(parts)-1])
	}
	return ""
}

// refusesUse is refuses for a tool, a model or a skill bundle, whose scopes end in use. name is what stands between.
func (l *FactoryLimit) refusesUse(scope, kind string, name []string) string {
	switch kind {
	case "mcp":
		if l.Tools != nil && !allows(l.Tools, scope, toolScope) {
			return named("the tool", strings.Join(name, ":"), "every tool")
		}
	case "inference":
		if l.Models != nil && !allows(l.Models, scope, modelScope) {
			return named("the model", strings.Join(name, "/"), "every model")
		}
	case "skills":
		bundle := ""
		if len(name) > 1 {
			bundle = strings.Join(name[1:], ":")
		}
		if l.Skills != nil && !slices.Contains(l.Skills, bundle) {
			return named("the skills of", bundle, "every skill")
		}
	}
	return ""
}

func named(kind, name, all string) string {
	if name == "" {
		return all
	}
	return kind + " " + name
}

func allows(list []string, scope string, scopeOf func(entry string) string) bool {
	return slices.ContainsFunc(list, func(entry string) bool { return ScopeCovers(scopeOf(entry), scope) })
}

func toolScope(entry string) string { return "mcp:" + entry + ":use" }

func modelScope(entry string) string {
	family, name, _ := strings.Cut(entry, "/")
	if name == "*" {
		return "inference:" + family + ":use"
	}
	return "inference:" + family + ":" + name + ":use"
}

// reaches reports whether the limit allows the host, "" being every one.
func (l *FactoryLimit) reaches(host string) bool {
	switch l.Internet {
	case InternetNone:
		return false
	case InternetHosts:
		return host != "" && slices.ContainsFunc(l.Hosts, func(h string) bool {
			below, wild := strings.CutPrefix(h, "*")
			return h == host || (wild && strings.HasSuffix(host, below))
		})
	}
	return true
}

// OverTrigger names what a trigger uses that the limit does not allow: the integration that its source belongs to or that its
// message goes through, with the connection of that, and the model that chooses among its agents. "" is for none.
func (l *FactoryLimit) OverTrigger(integration, connection, model string) []string {
	if l == nil {
		return nil
	}
	var out []string
	if l.Connections != nil && integration != "" && !slices.Contains(l.Connections, integration) &&
		(connection == "" || !slices.Contains(l.Connections, connection)) {
		out = append(out, "the integration "+integration)
	}
	if model != "" {
		out = append(out, l.Over([]string{modelScope(model)})...)
	}
	return out
}

// namedOver is how many things the text of a refusal names.
const namedOver = 10

// FactoryLimitError is ErrFactoryLimit with what is over the limit, the first of it by name.
func FactoryLimitError(over []string) error {
	text := strings.Join(over[:min(len(over), namedOver)], ", ")
	if more := len(over) - namedOver; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return fmt.Errorf("%w: %s", ErrFactoryLimit, text)
}
