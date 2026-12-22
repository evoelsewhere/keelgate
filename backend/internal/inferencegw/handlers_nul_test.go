package inferencegw

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/openai/openai-go/v3"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// promptStub keeps the chat request the gateway hands to the provider.
type promptStub struct {
	stubConnector
	params openai.ChatCompletionNewParams
}

func (s *promptStub) ChatCompletion(_ context.Context, p openai.ChatCompletionNewParams) (*OpenAIResult, error) {
	s.params = p
	return &OpenAIResult{Completion: &openai.ChatCompletion{}}, nil
}

// The control plane drops NUL characters from the JSON it reads; a prompt is not its own.
func TestChatCompletionsForwardANULCharacterUnchanged(t *testing.T) {
	t.Parallel()
	stub := &promptStub{}
	router := NewRoutingEngine(map[ProviderName]ProviderConnector{"mixed": stub}, nil, nil)
	router.LoadVirtualCatalog(newTestSnap(decisionModel(VirtualModelRoute{Provider: "mixed", ModelID: "m"}), nil))
	logger := logging.NewLoggerWithOutput(io.Discard)
	svc := NewService(allow(), router, NewStaticPricingCache(nil), newMockUsageRepo(), &mockSpendCounter{}, logger)
	c := &Controller{svc: svc, logger: logger}

	req := httptest.NewRequest(http.MethodPost, "/chat/completions",
		strings.NewReader(`{"model":"decide/jev","messages":[{"role":"user","content":"a\u0000b"}]}`))
	req = req.WithContext(token.WithClaims(req.Context(), testClaims("tenant-1")))
	rec := httptest.NewRecorder()
	c.handleChatCompletions(rec, req)

	if rec.Code != http.StatusOK || len(stub.params.Messages) != 1 {
		t.Fatalf("status = %d, %d messages, body %s", rec.Code, len(stub.params.Messages), rec.Body)
	}
	if got := stub.params.Messages[0].OfUser.Content.OfString.Value; got != "a\x00b" {
		t.Errorf("prompt %q, want it unchanged", got)
	}
}
