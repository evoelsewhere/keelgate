package inferencegw

import (
	"regexp"
	"slices"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/harnesses"
)

// anthropicHost is where Anthropic itself serves its models.
const anthropicHost = "api.anthropic.com"

// speechName finds the models that hear or speak. Endpoints list them beside
// those that chat, and do not say which is which.
var speechName = regexp.MustCompile(`(?i)(^|[^a-z])(tts|asr|stt|whisper|transcribe)([^a-z]|$)`)

// harnessOf is the harness that runs on the models of a provider: Claude Code on
// Anthropic's, Codex on OpenAI's and Evo Harness on every other. The gateway
// translates between the APIs, so another harness may reach a model too, but
// the translation loses what only the vendor's own API carries.
func harnessOf(info ProviderInfo) (string, APIDialect) {
	host := ""
	if info.Type == string(ProviderCompatible) {
		host = factsKey(info)
	}
	switch {
	case info.Preset == PresetAnthropic, host == anthropicHost:
		return harnesses.ClaudeCode, DialectAnthropic
	case info.Preset == PresetOpenAI, host == openAIHost:
		return harnesses.Codex, DialectResponses
	}
	return harnesses.Evo, ""
}

// HarnessesOf names the harnesses that run on a model of a provider. It is
// empty for a model no agent can work with, and never nil.
func (r *RoutingEngine) HarnessesOf(m ProviderModel) []string {
	infos := r.providers.Load().infos
	i := slices.IndexFunc(infos, func(info ProviderInfo) bool { return info.Name == m.Provider })
	if i < 0 || !slices.Contains(m.Capabilities, CapabilityChat) || len(m.Dialects) == 0 || speechName.MatchString(m.ModelID) {
		return []string{}
	}
	harness, dialect := harnessOf(infos[i])
	if dialect != "" && !slices.Contains(m.Dialects, dialect) {
		return []string{}
	}
	return []string{harness}
}

// vmHarnesses are the harnesses of the enabled routes of vm, in display order.
func vmHarnesses(vm VirtualModel, idx map[pmKey]*ProviderModel, of func(ProviderModel) []string) []string {
	found := map[string]bool{}
	for _, route := range vm.Routes {
		if pm, ok := idx[pmKey{route.Provider, route.ModelID}]; ok && route.Enabled {
			for _, id := range of(*pm) {
				found[id] = true
			}
		}
	}
	out := []string{}
	for _, id := range harnesses.IDs() {
		if found[id] {
			out = append(out, id)
		}
	}
	return out
}
