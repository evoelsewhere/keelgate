package policy

import "slices"

// The rights in one factory, each a scope factories:<id>:<right>.
const (
	FactoryRead            = "read"
	FactoryRun             = "run"
	FactoryTriggersSwitch  = "triggers:switch"
	FactoryTriggersWrite   = "triggers:write"
	FactoryDelegatedWrite  = "agents:delegated:write"
	FactoryAutonomousWrite = "agents:autonomous:write"
	FactoryManage          = "manage"

	// FactoriesCreate allows making a factory, which its maker then manages.
	FactoriesCreate = "factories:create"
)

// FactoryScope is the scope of a right in the factory.
func FactoryScope(id, right string) string { return "factories:" + id + ":" + right }

// FactoryRole is what a person can be in a factory.
type FactoryRole struct {
	Name string
	// Rights make the role.
	Rights []string
	// Wide are scopes over all factories that make somebody as much without a right in this one.
	Wide []string
}

// Scopes are the scopes of the role in the factory.
func (r FactoryRole) Scopes(id string) []string {
	out := make([]string, len(r.Rights))
	for i, right := range r.Rights {
		out[i] = FactoryScope(id, right)
	}
	return out
}

// FactoryRoles are the roles from the least to the most. Each holds what the one before it holds.
var FactoryRoles = []FactoryRole{
	{Name: "viewer", Rights: []string{FactoryRead}, Wide: []string{"agents:types:read"}},
	{Name: "runner", Rights: []string{FactoryRead, FactoryRun}, Wide: []string{"agents:types:read", "agents:runs:write"}},
	{
		Name: "builder", Rights: []string{FactoryRead, FactoryRun, FactoryTriggersSwitch, FactoryDelegatedWrite},
		Wide: []string{"agents:types:read", "agents:runs:write", "triggers:write", "agents:types:delegated:write"},
	},
	{
		Name: "manager",
		Rights: []string{
			FactoryRead, FactoryRun, FactoryTriggersSwitch, FactoryDelegatedWrite, FactoryTriggersWrite, FactoryAutonomousWrite, FactoryManage,
		},
		Wide: []string{"agents:types:read", "agents:runs:write", "triggers:write", "agents:types:write"},
	},
}

// FactoryManager is the role of who made the factory.
func FactoryManager() FactoryRole { return FactoryRoles[len(FactoryRoles)-1] }

// FactoryRoleNamed returns the role with the name.
func FactoryRoleNamed(name string) (FactoryRole, bool) {
	i := slices.IndexFunc(FactoryRoles, func(r FactoryRole) bool { return r.Name == name })
	if i < 0 {
		return FactoryRole{}, false
	}
	return FactoryRoles[i], true
}
