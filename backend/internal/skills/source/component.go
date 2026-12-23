package source

import skillsclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/skills"

// The parts of a plugin have one shape from the import to the run.
type (
	Component   = skillsclient.Component
	CommandPart = skillsclient.CommandPart
	AgentPart   = skillsclient.AgentPart
	RulePart    = skillsclient.RulePart
	HookPart    = skillsclient.HookPart
	ServerPart  = skillsclient.ServerPart
	ServerValue = skillsclient.ServerValue
	Option      = skillsclient.PluginOption
	Dependency  = skillsclient.PluginDependency
)
