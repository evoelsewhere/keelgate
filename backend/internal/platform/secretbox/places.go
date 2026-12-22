package secretbox

// The places a credential is sealed for. Every writer and reader of a sealed
// value names its place through one of these, so the two cannot differ.

// ProviderAPIKeyPlace is the API key of the inference provider name.
func ProviderAPIKeyPlace(name string) string { return "inference-provider/" + name + "/api-key" }
