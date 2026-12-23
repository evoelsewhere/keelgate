package secretbox

// The places a credential is sealed for. Every writer and reader of a sealed
// value names its place through one of these, so the two cannot differ.

// ProviderAPIKeyPlace is the API key of the inference provider name.
func ProviderAPIKeyPlace(name string) string { return "inference-provider/" + name + "/api-key" }

// ConsoleCredentialPlace is the place of one credential of a console resource in the database of keelgate-agents.
func ConsoleCredentialPlace(kind, tenantID, name, field string) string {
	return "console-resource/" + kind + "/" + tenantID + "/" + name + "/" + field
}

// IntegrationSetupPlace is the place of the credentials of an unfinished setup.
func IntegrationSetupPlace(id, field string) string { return "integration-setup/" + id + "/" + field }

// RegistryFilePlace is the place of a sealed file of the registry volume.
func RegistryFilePlace(dir, file string) string { return "registry/" + dir + "/" + file }
