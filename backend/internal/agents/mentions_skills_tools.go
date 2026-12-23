package agents

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/sessionmanager"
	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// skillCacheTTL keeps the list from resolving the bundles again at each key.
const skillCacheTTL = time.Minute

// skillMentions are the skills recorded for a run, or those of the agent's bundles before it starts.
// A skill's id is <marketplace>/<path>.
type skillMentions struct {
	runs  *RunService
	cache *ttlCache[skillsclient.RunSkills]
}

func (m *skillMentions) skills(ctx context.Context, q *mentionQuery) (skillsclient.RunSkills, error) {
	if q.run != nil {
		return decodeRunSkills(q.run.Skills)
	}
	var none skillsclient.RunSkills
	if m.runs.skills == nil || len(q.at.Bundles) == 0 {
		return none, nil
	}
	key := q.at.TenantID + "\x00" + string(q.at.Framework) + "\x00" + strconv.FormatBool(q.at.repositoryContentOn()) + "\x00" + strings.Join(q.at.Bundles, "\x00")
	if cached, ok := m.cache.get(key); ok {
		return cached, nil
	}
	out, err := m.runs.skills.ResolveRunSkills(ctx, q.at.TenantID, string(q.at.Framework), q.at.Bundles)
	if err != nil {
		return none, err
	}
	// The run's record form, so that the list offers what a run would get.
	m.runs.acceptRunSkills(ctx, "", q.at, &out)
	m.cache.put(key, out)
	return out, nil
}

func skillName(s skillsclient.RunSkill) string {
	if s.Name != "" {
		return s.Name
	}
	return s.Path[strings.LastIndex(s.Path, "/")+1:]
}

const skillNotDelivered = "This skill cannot be given to a run"

func (m *skillMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	skills, err := m.skills(ctx, q)
	if err != nil {
		return taggedThing{}, err
	}
	i := slices.IndexFunc(skills.Skills, func(s skillsclient.RunSkill) bool { return s.Marketplace+"/"+s.Path == id })
	if i < 0 {
		return taggedThing{}, errMentionNotFound
	}
	s := skills.Skills[i]
	if s.Error != "" {
		return taggedThing{unavailable: skillNotDelivered}, nil
	}
	// A plugin's skill goes by the name the harness gives it.
	return taggedThing{name: cmp.Or(s.Load, skillName(s))}, nil
}

func (m *skillMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	skills, err := m.skills(ctx, q)
	if err != nil {
		return nil, "", err
	}
	var out []Mentionable
	for _, s := range skills.Skills {
		name := sessionmanager.CleanField(skillName(s))
		if !matches(text, name, s.Marketplace+"/"+s.Path) {
			continue
		}
		detail := strings.Join(s.Bundles, ", ")
		if s.Plugin != "" {
			title := sessionmanager.CleanField(s.Plugin)
			if i := slices.IndexFunc(skills.Plugins, func(p skillsclient.RunPlugin) bool {
				return p.Source == s.PluginSource && p.Name == s.Plugin
			}); i >= 0 {
				title = pluginTitle(skills.Plugins[i])
			}
			detail += ", from plugin " + title
		}
		item := Mentionable{Kind: MentionSkill, ID: s.Marketplace + "/" + s.Path, Label: name, Detail: detail}
		if s.Error != "" {
			item.Unavailable = skillNotDelivered
		}
		out = append(out, item)
	}
	return out, "", nil
}

// toolMentions are the connections and MCP servers of the agent's effective access.
// A tool's id is connection:<name> or mcp:<server>.
type toolMentions struct {
	connections *ConnectionCatalog
}

const (
	toolConnection = "connection:"
	toolServer     = "mcp:"
)

func (m *toolMentions) tools(ctx context.Context, q *mentionQuery) ([]Mentionable, error) {
	access, err := q.effectiveAccess(ctx)
	if err != nil {
		return nil, err
	}
	var out []Mentionable
	for _, server := range q.at.MCPServers() {
		name := sessionmanager.CleanField(server)
		out = append(out, Mentionable{Kind: MentionTool, ID: toolServer + server, Label: name, Detail: "MCP server"})
	}
	for _, c := range access.Connectors {
		detail := "connection"
		adapter, _, ok, err := m.connections.ResolveConnection(ctx, q.at.TenantID, c.Connection)
		if err != nil {
			return nil, err
		}
		item := Mentionable{Kind: MentionTool, ID: toolConnection + c.Connection, Label: sessionmanager.CleanField(c.Connection)}
		if ok {
			detail += " " + adapter
		} else {
			item.Unavailable = "This connection is not set up"
		}
		item.Detail = detail
		out = append(out, item)
	}
	return out, nil
}

func (m *toolMentions) resolve(ctx context.Context, q *mentionQuery, id string) (taggedThing, error) {
	tools, err := m.tools(ctx, q)
	if err != nil {
		return taggedThing{}, err
	}
	i := slices.IndexFunc(tools, func(t Mentionable) bool { return t.ID == id })
	if i < 0 {
		return taggedThing{}, errMentionNotFound
	}
	what := "connection"
	name, ok := strings.CutPrefix(id, toolConnection)
	if !ok {
		what, name = "MCP server", strings.TrimPrefix(id, toolServer)
	}
	return taggedThing{what: what, name: name, unavailable: tools[i].Unavailable}, nil
}

func (m *toolMentions) list(ctx context.Context, q *mentionQuery, text string) ([]Mentionable, string, error) {
	tools, err := m.tools(ctx, q)
	if err != nil {
		return nil, "", err
	}
	return slices.DeleteFunc(tools, func(t Mentionable) bool { return !matches(text, t.Label, t.Detail) }), "", nil
}
