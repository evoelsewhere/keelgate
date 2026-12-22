package compatible

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestAnAnswerWithNoStreamEventsIsAnError(t *testing.T) {
	bodies := map[string]string{"application/json": `{"id":"msg_1","type":"message","content":[]}`, "text/html": "<html></html>", "text/event-stream": ""}
	for contentType, body := range bodies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			_, _ = io.WriteString(w, body)
		}))
		t.Cleanup(srv.Close)
		connect := func(apis ...ip.API) *Connector {
			c, err := New(Config{BaseURL: srv.URL + "/v1", APIKey: "sk-test", APIs: apis}, "compatible:router", logging.NewLoggerWithOutput(io.Discard))
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		all, messagesOnly := connect(ip.APIChatCompletions, ip.APIResponses, ip.APIMessages), connect(ip.APIMessages)
		ctx := context.Background()
		calls := map[string]func() error{
			"messages": func() error { _, err := all.AnthropicMessages(ctx, messageParams()); return err },
			"messages stream": func() error {
				ch, err := all.AnthropicMessagesStream(ctx, messageParams())
				for ev := range ch {
					err = errors.Join(err, ev.Err)
				}
				return err
			},
			"chat stream": func() error {
				ch, err := all.ChatCompletionStream(ctx, chatParams())
				for ev := range ch {
					err = errors.Join(err, ev.Err)
				}
				return err
			},
			"responses stream": func() error {
				ch, err := all.ResponsesStream(ctx, responsesParams())
				for ev := range ch {
					err = errors.Join(err, ev.Err)
				}
				return err
			},
			"chat over messages": func() error { _, err := messagesOnly.ChatCompletion(ctx, chatParams()); return err },
			"chat stream over messages": func() error {
				ch, err := messagesOnly.ChatCompletionStream(ctx, chatParams())
				for ev := range ch {
					err = errors.Join(err, ev.Err)
				}
				return err
			},
		}
		for name, call := range calls {
			got, ok := errors.AsType[*inferencegw.ConnectorError](call())
			if !ok || !errors.Is(got.Underlying, errEmptyStream) || !strings.Contains(got.ProviderMessage, "no stream events") {
				t.Errorf("%s, %s: error = %v, want the empty stream error", contentType, name, got)
			}
		}
	}
}
