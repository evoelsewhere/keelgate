package inferencegw

import (
	"slices"
	"testing"
)

func TestHarnessesFollowTheProvider(t *testing.T) {
	compatible := func(name ProviderName, preset, address string) ProviderInfo {
		return ProviderInfo{Name: name, Type: string(ProviderCompatible), Preset: preset, Location: address}
	}
	router := NewRoutingEngine(nil, []ProviderInfo{
		compatible("compatible:claude", PresetAnthropic, "https://api.anthropic.com"),
		compatible("compatible:claude-in-a-file", "", "https://api.anthropic.com"),
		compatible("compatible:openai", PresetOpenAI, "https://api.openai.com/v1"),
		compatible("compatible:openai-from-the-list", PresetCompatible, "https://api.openai.com/v1"),
		compatible("compatible:xiaomi", PresetCompatible, "https://api.xiaomimimo.com/v1"),
		compatible("compatible:relay", PresetCompatible, "https://api.anthropic.com.example.com"),
		{Name: ProviderBedrock, Type: string(ProviderBedrock), Preset: PresetBedrock},
	}, nil)
	every := []APIDialect{DialectOpenAI, DialectAnthropic, DialectResponses}
	chat := []ModelCapability{CapabilityChat}
	for _, tc := range []struct {
		provider ProviderName
		model    string
		caps     []ModelCapability
		dialects []APIDialect
		want     []string
	}{
		{"compatible:claude", "claude-sonnet-5-6", chat, every, []string{"claude-code"}},
		{"compatible:claude-in-a-file", "claude-sonnet-5-6", chat, every, []string{"claude-code"}},
		{"compatible:openai", "gpt-5.4", chat, []APIDialect{DialectOpenAI, DialectResponses}, []string{"codex"}},
		{"compatible:openai-from-the-list", "gpt-5.4", chat, every, []string{"codex"}},
		{"compatible:openai", "gpt-chat-only", chat, []APIDialect{DialectOpenAI}, nil},
		{"compatible:xiaomi", "mimo-v2.6-pro", chat, []APIDialect{DialectOpenAI, DialectResponses}, []string{"evo"}},
		{"compatible:relay", "claude-sonnet-5-6", chat, every, []string{"evo"}},
		{ProviderBedrock, "us.anthropic.claude-sonnet-4-6", chat, every, []string{"evo"}},
		{"compatible:xiaomi", "mimo-v2.5-tts-voiceclone", chat, every, nil},
		{"compatible:xiaomi", "mimo-v2.5-asr", chat, every, nil},
		{"compatible:openai", "gpt-4o-mini-transcribe", chat, every, nil},
		{"compatible:xiaomi", "lasttsar-1", chat, every, []string{"evo"}},
		{"compatible:openai", "text-embedding-3-small", []ModelCapability{CapabilityEmbedding}, nil, nil},
		{"compatible:gone", "m", chat, every, nil},
	} {
		m := ProviderModel{Provider: tc.provider, ModelID: tc.model, Capabilities: tc.caps, Dialects: tc.dialects}
		if got := router.HarnessesOf(m); got == nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s %s = %#v, want %v", tc.provider, tc.model, got, tc.want)
		}
	}
}

func TestVirtualModelHasTheHarnessesOfItsRoutes(t *testing.T) {
	idx := buildProviderModelIndex([]ProviderModel{{Provider: "a", ModelID: "m"}, {Provider: "b", ModelID: "m"}, {Provider: "c", ModelID: "m"}})
	of := func(m ProviderModel) []string {
		return map[ProviderName][]string{"a": {"evo"}, "b": {"claude-code"}, "c": {"codex"}}[m.Provider]
	}
	route := func(p ProviderName, enabled bool) VirtualModelRoute {
		return VirtualModelRoute{Provider: p, ModelID: "m", Enabled: enabled}
	}
	vm := VirtualModel{Routes: []VirtualModelRoute{route("a", true), route("b", true), route("c", false), route("gone", true)}}
	if got := vmHarnesses(vm, idx, of); !slices.Equal(got, []string{"claude-code", "evo"}) {
		t.Errorf("harnesses = %v", got)
	}
	if got := vmHarnesses(VirtualModel{}, idx, of); got == nil || len(got) != 0 {
		t.Errorf("harnesses of no route = %#v, want an empty list", got)
	}
}
