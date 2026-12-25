package registry

import (
	"io"
	"net/http"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// A Bedrock API key goes as a bearer token to every host the connector calls,
// and nothing is signed.
func TestBedrockAPIKeyIsABearerToken(t *testing.T) {
	const key = "ABSKmade-up-Qx7Vn2Lk9"
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "of-the-server")
	fake := &fakeClouds{}
	sealed, err := credentialText(inferencegw.PresetBedrock, inferencegw.ProviderCredential{APIKey: secretbox.Secret(key)})
	if err != nil {
		t.Fatal(err)
	}
	spec := ip.Spec{Type: ip.TypeBedrock, Bedrock: &ip.Bedrock{Region: "us-east-1"}}
	conn, err := newCloudConnector(inferencegw.PresetBedrock, spec, "bedrock:key", sealed, cloudNet{replaced: fake},
		logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if models, err := conn.ListModels(t.Context()); err != nil || len(models) != 1 {
		t.Fatalf("models = %v, %v", models, err)
	}
	_, _ = conn.ChatCompletion(t.Context(), openai.ChatCompletionNewParams{Model: "amazon.nova-pro-v1:0", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}})
	_, _ = conn.AnthropicMessages(t.Context(), anthropic.MessageNewParams{Model: "anthropic.claude-sonnet-v1:0", MaxTokens: 5,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))}})
	hosts := strings.Join(fake.hosts, " ")
	for _, want := range []string{"bedrock.us-east-1.amazonaws.com", "bedrock-runtime.us-east-1.amazonaws.com", "bedrock-mantle.us-east-1.api.aws"} {
		if !strings.Contains(hosts, want) {
			t.Errorf("%s was not called: %s", want, hosts)
		}
	}
	for i, auth := range fake.auth {
		if auth != "Bearer "+key {
			t.Errorf("%s got %q", fake.hosts[i], auth)
		}
	}
}

func TestBedrockTakesOneCredential(t *testing.T) {
	a := newConsoleAPI(t, newMemConsole(), publicGuard(), true)
	body := func(rest string) string {
		return `{"name":"b","preset":"bedrock","bedrock":{"region":"us-east-1"` + rest + `}`
	}
	role := `,"assume_role_arn":"arn:aws:iam::123456789012:role/x"}`
	a.want(a.call("POST", "/providers", body(role+`,"api_key":"ABSKmade-up"`)), 400, "invalid_request")
	a.want(a.call("POST", "/providers", body(`},"api_key":"ABSKmade-up","aws_key":{"access_key_id":"`+markerKeyID+`","secret_access_key":"`+markerSecretKey+`"}`)), 400, "invalid_request")
	a.want(a.call("POST", "/providers", body(`}`)), 400, "invalid_request")
	a.want(a.call("POST", "/providers", body(`},"api_key":"ABSKmade-up"`)), 201, "")
	// It can change to a pair of keys and back.
	a.want(a.call("PUT", "/providers/b/credential", `{"aws_key":{"access_key_id":"`+markerKeyID+`","secret_access_key":"`+markerSecretKey+`"}}`), 200, "")
	a.want(a.call("PUT", "/providers/b/credential", `{"api_key":"ABSKmade-up"}`), 200, "")
}

// The version v1 of a Foundry resource serves the models of every vendor.
func TestFoundryV1(t *testing.T) {
	var calls []string
	refuse := true
	fake := roundTrip(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String()+" "+r.Header.Get("Api-Key")+" "+r.Header.Get("X-Api-Key")+" "+r.Header.Get("Authorization"))
		if r.Method == http.MethodGet && !refuse {
			return reply(http.StatusOK, `{"object":"list","data":[{"id":"gpt-4o"},{"id":"grok-4"}]}`), nil
		}
		return reply(http.StatusBadRequest, `{}`), nil
	})
	spec := ip.Spec{Type: ip.TypeAzure, Azure: &ip.Azure{
		Endpoint: "https://made-up.services.ai.azure.com", APIVersion: "v1", AnthropicEndpoint: "https://made-up.services.ai.azure.com/anthropic",
	}}
	conn, err := newCloudConnector(inferencegw.PresetAzure, spec, "azure:foundry", markerAzureKey, cloudNet{replaced: fake},
		logging.NewLoggerWithOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.ChatCompletion(t.Context(), openai.ChatCompletionNewParams{Model: "grok-4", Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}})
	_, _ = conn.AnthropicMessages(t.Context(), anthropic.MessageNewParams{Model: "claude-sonnet-4-6", MaxTokens: 5,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))}})
	want := []string{
		"https://made-up.services.ai.azure.com/openai/v1/chat/completions " + markerAzureKey + "  ",
		"https://made-up.services.ai.azure.com/anthropic/v1/messages " + markerAzureKey + " " + markerAzureKey + " ",
	}
	listed := withModelList(conn, []string{"claude-of-mine", "grok-4"})
	if _, err := listed.ListModels(t.Context()); err == nil {
		t.Error("a refused list passed")
	}
	calls = calls[:2]
	// The resource lists what it could deploy. The provider has what was named.
	refuse = false
	models, err := listed.ListModels(t.Context())
	if err != nil || len(models) != 2 || models[0].ModelID != "claude-of-mine" || len(models[0].Dialects) != 2 {
		t.Errorf("deployments = %+v, %v", models, err)
	}
	calls = calls[:2]
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}
