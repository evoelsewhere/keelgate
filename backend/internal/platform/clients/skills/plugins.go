package skills

// The plugins of a catalog (docs/adr/2026-12-23-catalogs-skills-and-plugins.md).

// The kinds of a plugin's component. Skills are listed apart.
const (
	KindCommand     = "command"
	KindAgent       = "agent"
	KindRule        = "rule"
	KindHook        = "hook"
	KindMCPServer   = "mcp_server"
	KindLSPServer   = "lsp_server"
	KindOutputStyle = "output_style"
	KindApp         = "app"
	KindExtension   = "extension"
	KindTheme       = "theme"
	KindMonitor     = "monitor"
	KindOther       = "other"
	KindWorkflow    = "workflow"
	KindBin         = "bin"
	KindChannel     = "channel"
	KindEval        = "eval"
	// KindMod is JavaScript that a harness loads as its hooks.
	KindMod = "mod"
)

// The transports of an MCP server.
const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
	TransportSSE   = "sse"
)

// Component is one part of a plugin other than a skill. The object of its kind
// is set and no other.
type Component struct {
	// ID is "<kind>:<name>", unique in the plugin.
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// NativeName is the name as the author's tool shows it, such as
	// "plugin:folder:command".
	NativeName  string `json:"nativeName,omitempty"`
	Description string `json:"description,omitempty"`
	// File is the path in the plugin the part was read from.
	File string `json:"file,omitempty"`
	// SourceFile is the author's file when File was generated from it, such as
	// the TOML of a Codex agent. It is shown to people and never delivered.
	SourceFile string `json:"sourceFile,omitempty"`
	// Problem says why the part cannot be used at all.
	Problem string `json:"problem,omitempty"`
	// Options are the keys of the plugin's options that the part uses.
	Options []string     `json:"options,omitempty"`
	Command *CommandPart `json:"command,omitempty"`
	Agent   *AgentPart   `json:"agent,omitempty"`
	Rule    *RulePart    `json:"rule,omitempty"`
	Hook    *HookPart    `json:"hook,omitempty"`
	Server  *ServerPart  `json:"server,omitempty"`
}

// CommandPart is a prompt that a person starts by name.
type CommandPart struct {
	ArgumentHint string   `json:"argumentHint,omitempty"`
	Tools        []string `json:"tools,omitempty"`
	// BodyStart is where the text after the frontmatter starts in File.
	BodyStart int `json:"bodyStart,omitempty"`
}

// AgentPart is a subagent definition. Format is the tool its tool names belong to.
type AgentPart struct {
	Tools     []string `json:"tools,omitempty"`
	Model     string   `json:"model,omitempty"`
	Format    string   `json:"format,omitempty"`
	BodyStart int      `json:"bodyStart,omitempty"`
}

// RulePart is an instruction, for every task or for files that match.
type RulePart struct {
	Always    bool     `json:"always,omitempty"`
	Globs     []string `json:"globs,omitempty"`
	BodyStart int      `json:"bodyStart,omitempty"`
}

// HookPart is a handler of a harness event.
type HookPart struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher,omitempty"`
	// Type is the kind of handler: command, http, prompt, agent or mcp_tool.
	Type        string   `json:"type"`
	Command     string   `json:"command,omitempty"`
	Args        []string `json:"args,omitempty"`
	TimeoutSecs int      `json:"timeoutSecs,omitempty"`
	If          string   `json:"if,omitempty"`
	Async       bool     `json:"async,omitempty"`
	// Format is the tool whose event names and payload it expects.
	Format string `json:"format,omitempty"`
}

// ServerPart is an MCP server: a program, or an address.
type ServerPart struct {
	Transport string        `json:"transport"`
	Command   string        `json:"command,omitempty"`
	Args      []string      `json:"args,omitempty"`
	Cwd       string        `json:"cwd,omitempty"`
	Env       []ServerValue `json:"env,omitempty"`
	URL       string        `json:"url,omitempty"`
	Headers   []ServerValue `json:"headers,omitempty"`
	// Placeholders are the ${NAME} variables of the definition that someone has to fill.
	Placeholders []string `json:"placeholders,omitempty"`
}

// ServerValue is an environment variable or a header. A credential has no Value.
type ServerValue struct {
	Name       string `json:"name"`
	Value      string `json:"value,omitempty"`
	Prefix     string `json:"prefix,omitempty"`
	Credential bool   `json:"credential,omitempty"`
	// Variable is the sandbox variable an environment entry takes its value
	// from, when its value is that one placeholder.
	Variable string `json:"variable,omitempty"`
	// Option is the option the value comes from, and Label its title.
	Option string `json:"option,omitempty"`
	Label  string `json:"label,omitempty"`
}

// PluginOption is a value that a plugin asks its user for. The default of a
// sensitive one is never kept.
type PluginOption struct {
	Key string `json:"key"`
	// Type is string, number, boolean, directory or file.
	Type        string   `json:"type"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Required    bool     `json:"required"`
	Sensitive   bool     `json:"sensitive"`
	Default     string   `json:"default,omitempty"`
	Choices     []string `json:"choices"`
	Multiple    bool     `json:"multiple"`
	Min         *float64 `json:"min"`
	Max         *float64 `json:"max"`
}

// PluginDependency is another plugin that a plugin needs.
type PluginDependency struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace,omitempty"`
	Version     string `json:"version,omitempty"`
}

// PluginRef names one plugin by the slug of its source and its name.
type PluginRef struct {
	Source string `json:"source"`
	Name   string `json:"name"`
}

// What became of a plugin's part in a run.
const (
	PartDelivered   = "delivered"
	PartNotAccepted = "not_accepted"
	PartUnused      = "unused"
	PartGateway     = "gateway"
	// PartBlocked needs an option that has no value here.
	PartBlocked = "blocked"
)

// RunPart says whether a run got one part of a plugin, and why not.
type RunPart struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// File is, on a run's record, where a delivered command, agent or rule lies
	// in the plugin's folder of the run, else the part's file in the plugin.
	File   string `json:"file,omitempty"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// RunPlugin is one plugin of a run. Components are the ones its harness gets.
// Files and Components are empty for a plugin not delivered, whose Error is
// set, and on a run's record, where Digest names the files.
type RunPlugin struct {
	Source  string `json:"source"`
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit,omitempty"`
	// Origin is "repository" for what a repository of the run holds, and empty
	// for a plugin of the catalog. Repository is its owner/name.
	Origin     string      `json:"origin,omitempty"`
	Repository string      `json:"repository,omitempty"`
	Bundles    []string    `json:"bundles"`
	Files      []SkillFile `json:"files,omitempty"`
	Components []Component `json:"components,omitempty"`
	// Options are the values of the plugin's options, never the secret ones.
	Options map[string]string `json:"options,omitempty"`
	Parts   []RunPart         `json:"parts"`
	Digest  string            `json:"digest,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// BlobPlugin names the files wanted of one plugin.
type BlobPlugin struct {
	Source string   `json:"source"`
	Commit string   `json:"commit"`
	Name   string   `json:"name"`
	SHAs   []string `json:"shas"`
}
