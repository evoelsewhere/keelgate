package skills

// What a tenant sets on a plugin: its option values and the MCP servers its
// remote servers were connected as
// (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, sections 9 and 12).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"
)

// OptionValue is the value of one option of a plugin. A secret option never
// has one.
type OptionValue struct {
	Plugin        string
	Key           string
	Value         json.RawMessage
	UpdatedBy     string
	UpdatedByName string
	UpdatedAt     time.Time
}

// ServerDefinition is the part of a remote server that an MCP server is made from.
type ServerDefinition struct {
	URL     string                     `json:"url"`
	Headers []skillsclient.ServerValue `json:"headers"`
}

// ServerLink records the MCP server a remote server was connected as, and what
// it looked like then.
type ServerLink struct {
	Plugin          string
	Component       string
	Server          string
	Digest          string
	Definition      ServerDefinition
	ConnectedBy     string
	ConnectedByName string
	ConnectedAt     time.Time
}

// maxOptionBytes bounds one option value.
const maxOptionBytes = 4 << 10

var userConfigRef = regexp.MustCompile(`\$\{user_config\.([A-Za-z0-9_.\-]+)\}`)

// usedOptions are the option keys c uses: those the reader found and those its
// definition refers to.
func usedOptions(c skillsclient.Component) []string {
	var texts []string
	if h := c.Hook; h != nil {
		texts = append(texts, h.Command)
		texts = append(texts, h.Args...)
	}
	out := slices.Clone(c.Options)
	if s := c.Server; s != nil {
		texts = append(texts, s.Command, s.Cwd, s.URL)
		texts = append(texts, s.Args...)
		for _, v := range slices.Concat(s.Env, s.Headers) {
			texts = append(texts, v.Value, v.Prefix)
			if v.Option != "" {
				out = append(out, v.Option)
			}
		}
		for _, p := range s.Placeholders {
			if key, ok := strings.CutPrefix(p, "user_config."); ok {
				out = append(out, key)
			}
		}
	}
	for _, t := range texts {
		for _, m := range userConfigRef.FindAllStringSubmatch(t, -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func optionOf(p SourcePlugin, key string) (skillsclient.PluginOption, bool) {
	i := slices.IndexFunc(p.Options, func(o skillsclient.PluginOption) bool { return o.Key == key })
	if i < 0 {
		return skillsclient.PluginOption{}, false
	}
	return p.Options[i], true
}

func optionTitle(o skillsclient.PluginOption) string {
	if o.Title != "" {
		return o.Title
	}
	return o.Key
}

// checkOption says why raw is not a value of o, "" when it is one, and gives
// its text form. A reason never holds the value.
func checkOption(o skillsclient.PluginOption, raw json.RawMessage) (text, reason string) {
	if len(raw) > maxOptionBytes {
		return "", "The value is too long."
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return "", "The value cannot be read."
	}
	if !o.Multiple {
		return checkScalar(o, v)
	}
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return "", "It has to be a list of values."
	}
	texts := make([]string, len(list))
	for i, item := range list {
		if texts[i], reason = checkScalar(o, item); reason != "" {
			return "", reason
		}
	}
	return strings.Join(texts, ","), ""
}

func checkScalar(o skillsclient.PluginOption, v any) (text, reason string) {
	switch o.Type {
	case "number":
		n, ok := v.(float64)
		switch {
		case !ok:
			return "", "It has to be a number."
		case o.Min != nil && n < *o.Min:
			return "", fmt.Sprintf("It has to be at least %v.", *o.Min)
		case o.Max != nil && n > *o.Max:
			return "", fmt.Sprintf("It has to be at most %v.", *o.Max)
		}
		text = strconv.FormatFloat(n, 'f', -1, 64)
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return "", "It has to be true or false."
		}
		text = strconv.FormatBool(b)
	default:
		s, ok := v.(string)
		if !ok || strings.ContainsRune(s, 0) {
			return "", "It has to be a text."
		}
		text = s
	}
	if len(o.Choices) > 0 && !slices.Contains(o.Choices, text) {
		return "", "It has to be one of: " + strings.Join(o.Choices, ", ") + "."
	}
	return text, ""
}

// optionValues are the text values that count for the plugin: the one that
// was set, else the default. A secret option has none.
func optionValues(state *SourceState, p SourcePlugin) map[string]string {
	out := map[string]string{}
	for _, o := range p.Options {
		if o.Sensitive {
			continue
		}
		if o.Default != "" {
			out[o.Key] = o.Default
		}
		i := slices.IndexFunc(state.Options, func(v OptionValue) bool { return v.Plugin == p.Name && v.Key == o.Key })
		if i < 0 {
			continue
		}
		if text, reason := checkOption(o, state.Options[i].Value); reason == "" {
			out[o.Key] = text
		}
	}
	return out
}

// blockedReason says why a part that needs an option stays off, "" when it has
// what it needs.
func blockedReason(p SourcePlugin, values map[string]string, c skillsclient.Component) string {
	for _, key := range usedOptions(c) {
		o, ok := optionOf(p, key)
		switch {
		case ok && o.Sensitive:
			return fmt.Sprintf("Needs the secret option %q, which stays off here.", optionTitle(o))
		case ok && values[key] != "":
		case ok:
			return fmt.Sprintf("Needs the option %q.", optionTitle(o))
		default:
			return fmt.Sprintf("Needs the option %q.", key)
		}
	}
	return ""
}

func fill(s string, values map[string]string) string {
	return userConfigRef.ReplaceAllStringFunc(s, func(ref string) string {
		if v, ok := values[userConfigRef.FindStringSubmatch(ref)[1]]; ok {
			return v
		}
		return ref
	})
}

// fillValues fills environment variables and headers. A secret option stays a
// credential without a value.
func fillValues(p SourcePlugin, in []skillsclient.ServerValue, values map[string]string) []skillsclient.ServerValue {
	out := slices.Clone(in)
	for i, v := range out {
		out[i].Value, out[i].Prefix = fill(v.Value, values), fill(v.Prefix, values)
		o, ok := optionOf(p, v.Option)
		switch {
		case !ok:
		case o.Sensitive:
			out[i].Credential, out[i].Value, out[i].Label = true, "", optionTitle(o)
		case values[v.Option] != "":
			out[i].Credential, out[i].Value = false, values[v.Option]
		}
	}
	return out
}

func fillList(in []string, values map[string]string) []string {
	out := slices.Clone(in)
	for i := range out {
		out[i] = fill(out[i], values)
	}
	return out
}

// filledComponent is c with the option values in its definition. A hook in
// shell form is not filled, as in Claude Code: its shell would read the value.
func filledComponent(p SourcePlugin, c skillsclient.Component, values map[string]string) skillsclient.Component {
	if c.Hook != nil && len(c.Hook.Args) > 0 {
		h := *c.Hook
		h.Command, h.Args = fill(h.Command, values), fillList(h.Args, values)
		c.Hook = &h
	}
	if c.Server != nil {
		s := *c.Server
		s.Command, s.Cwd, s.URL = fill(s.Command, values), fill(s.Cwd, values), fill(s.URL, values)
		s.Args, s.Env, s.Headers = fillList(s.Args, values), fillValues(p, s.Env, values), fillValues(p, s.Headers, values)
		c.Server = &s
	}
	return c
}

// remoteServer reports whether c is an MCP server at an address.
func remoteServer(c skillsclient.Component) bool {
	return c.Server != nil && c.Server.Transport != skillsclient.TransportStdio
}

func definitionOf(p SourcePlugin, c skillsclient.Component, values map[string]string) ServerDefinition {
	s := filledComponent(p, c, values).Server
	return ServerDefinition{URL: s.URL, Headers: append([]skillsclient.ServerValue{}, s.Headers...)}
}

// digest names the address and the headers an MCP server was made from.
func (d ServerDefinition) digest() string {
	data, _ := json.Marshal(d) // strings and bools only
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// The states of a remote server's connection.
const (
	connected    = "connected"
	notConnected = "not_connected"
	changedSince = "changed"
	impossible   = "impossible"
)

// Connection is what the API says about a remote server and its MCP server.
type Connection struct {
	State       string            `json:"state"`
	Reason      string            `json:"reason,omitempty"`
	Server      string            `json:"server,omitempty"`
	Digest      string            `json:"digest"`
	ConnectedBy *PersonView       `json:"connectedBy,omitempty"`
	ConnectedAt *time.Time        `json:"connectedAt,omitempty"`
	Previous    *ServerDefinition `json:"previous,omitempty"`
}

// privateHost reports a host that only the author's own network reaches. A
// name without a dot is one of the deployment's own services.
func privateHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return !strings.Contains(host, ".") ||
		slices.ContainsFunc([]string{".localhost", ".local", ".internal"}, func(s string) bool { return strings.HasSuffix(host, s) })
}

// impossibleReason says why a remote server cannot be connected, "" when it can.
func impossibleReason(p SourcePlugin, values map[string]string, c skillsclient.Component) string {
	if c.Problem != "" {
		return c.Problem
	}
	// A secret option is entered in the form of the MCP server, so only the
	// others have to have a value here.
	for _, key := range usedOptions(c) {
		if o, ok := optionOf(p, key); ok && !o.Sensitive && values[key] == "" {
			return fmt.Sprintf("Needs the option %q.", optionTitle(o))
		}
	}
	u, err := url.Parse(definitionOf(p, c, values).URL)
	switch {
	case err != nil || u.Host == "":
		return "Its address is not complete."
	case u.Scheme != "https":
		return "Its address does not use https."
	case privateHost(u.Hostname()):
		return "Its address is private or on the author's own computer."
	}
	return ""
}

// connectionOf is the connection state of the remote server c of p.
func connectionOf(state *SourceState, p SourcePlugin, c skillsclient.Component) Connection {
	values := optionValues(state, p)
	out := Connection{State: notConnected, Digest: definitionOf(p, c, values).digest()}
	if reason := impossibleReason(p, values, c); reason != "" {
		out.State, out.Reason = impossible, reason
		return out
	}
	i := slices.IndexFunc(state.Servers, func(l ServerLink) bool { return l.Plugin == p.Name && l.Component == c.ID })
	if i < 0 {
		return out
	}
	l := state.Servers[i]
	out.State, out.Server = connected, l.Server
	out.ConnectedBy, out.ConnectedAt = &PersonView{ID: l.ConnectedBy, Name: l.ConnectedByName}, &l.ConnectedAt
	if l.Digest != out.Digest {
		out.State, out.Previous = changedSince, &l.Definition
		out.Reason = "The address or the headers changed. Review them and connect again."
	}
	return out
}

// ServerCounts counts the remote servers of a plugin.
type ServerCounts struct {
	Total     int `json:"total"`
	Connected int `json:"connected"`
	Changed   int `json:"changed"`
}

func serverCounts(state *SourceState, p SourcePlugin) ServerCounts {
	var out ServerCounts
	for _, c := range p.Components {
		if !remoteServer(c) {
			continue
		}
		out.Total++
		switch connectionOf(state, p, c).State {
		case connected:
			out.Connected++
		case changedSince:
			out.Changed++
		}
	}
	return out
}

// settleSettings drops what no longer fits the plugins of state and ends the
// acceptances whose program changed.
func settleSettings(state *SourceState) {
	state.Options = slices.DeleteFunc(state.Options, func(v OptionValue) bool {
		p, ok := state.plugin(v.Plugin)
		if !ok {
			return true
		}
		o, ok := optionOf(p, v.Key)
		if !ok || o.Sensitive {
			return true
		}
		_, reason := checkOption(o, v.Value)
		return reason != ""
	})
	state.Servers = slices.DeleteFunc(state.Servers, func(l ServerLink) bool {
		p, ok := state.plugin(l.Plugin)
		return !ok || !slices.ContainsFunc(p.Components, func(c skillsclient.Component) bool { return c.ID == l.Component && remoteServer(c) })
	})
	endAcceptances(state)
}
