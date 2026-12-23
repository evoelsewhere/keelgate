package agents

import "encoding/json"

// OptionalBool is a request field that tells a value left out from one set to null.
type OptionalBool struct {
	Set   bool
	Value *bool
}

// UnmarshalJSON is called for null too, which sets the field to no value.
func (o *OptionalBool) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

// repositoryContentOn reports whether a run of at uses what its repositories
// bring: the agent's own setting, else the tenant's default, which is on.
func (at AgentType) repositoryContentOn() bool {
	if at.RepositoryContent != nil {
		return *at.RepositoryContent
	}
	return at.RepositoryContentEffective == nil || *at.RepositoryContentEffective
}
