package compatible

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
)

// reasoningHostsJSON names the hosts that want the reasoning of earlier turns
// back. scripts/evo_providers.py writes it.
//
//go:embed reasoning_hosts.json
var reasoningHostsJSON []byte

var reasoningHosts = mustReasoningHosts(reasoningHostsJSON)

func mustReasoningHosts(raw []byte) []string {
	var file struct {
		Hosts []string `json:"hosts"`
	}
	if err := json.Unmarshal(raw, &file); err != nil || len(file.Hosts) == 0 {
		panic("compatible: reasoning_hosts.json names no hosts")
	}
	return file.Hosts
}

// wantsReasoning reports whether the endpoint at baseURL refuses a tool result
// without the reasoning_content that came with the call.
func wantsReasoning(baseURL string) bool {
	u, err := url.Parse(baseURL)
	return err == nil && slices.Contains(reasoningHosts, strings.ToLower(u.Hostname()))
}

// withReasoning gives the assistant messages of params the reasoning_content the
// caller sent. It copies what it changes: a failover target shares params.
func (c *Connector) withReasoning(ctx context.Context, params openai.ChatCompletionNewParams) openai.ChatCompletionNewParams {
	byMessage := inferencegw.AssistantReasoningFromContext(ctx)
	if !c.wantsReasoning || len(byMessage) == 0 {
		return params
	}
	params.Messages = slices.Clone(params.Messages)
	for i, m := range params.Messages {
		if text, ok := byMessage[i]; ok && m.OfAssistant != nil {
			assistant := *m.OfAssistant
			assistant.SetExtraFields(map[string]any{"reasoning_content": text})
			params.Messages[i].OfAssistant = &assistant
		}
	}
	return params
}
