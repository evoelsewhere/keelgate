package inferencegw_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
)

// streamedAPIs are a request on each API and what an endpoint that has it sends.
var streamedAPIs = map[string]struct {
	served                  ip.API
	path, body, whole, half string
}{
	"chat":      {ip.APIChatCompletions, "/v1/chat/completions", `{"model":"listed/m","stream":true,"messages":[{"role":"user","content":"ping"}]}`, stubChat, halfChat},
	"messages":  {ip.APIMessages, "/v1/messages", `{"model":"listed/m","stream":true,"max_tokens":9,"messages":[{"role":"user","content":"ping"}]}`, stubMessages, halfMessages},
	"responses": {ip.APIResponses, "/v1/responses", `{"model":"listed/m","stream":true,"input":"ping"}`, stubResponses, "event: response.output_text.delta\n" + `data: {"type":"response.output_text.delta","sequence_number":1,"item_id":"m1","output_index":0,"content_index":0,"delta":"half an answer to the question"}` + "\n\n"},
}

const testSilence = time.Second

// says sends text, and nothing more until the gateway leaves.
func says(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		if text != "" {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, text)
			_ = http.NewResponseController(w).Flush()
		}
		<-r.Context().Done()
	}
}

func TestASilentProvider_IsFailedOver(t *testing.T) {
	for name, a := range streamedAPIs {
		for how, first := range map[string]http.HandlerFunc{"no headers": says(""), "headers and a comment": says(": hello\n\n")} {
			t.Run(name+"/"+how, func(t *testing.T) {
				t.Parallel()
				silent := 0
				gateway, usage := gatewayOver(t, "https://api.example.com/v1", a.served, testSilence,
					func(w http.ResponseWriter, r *http.Request) { silent++; first(w, r) },
					func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = io.WriteString(w, a.whole)
					})

				if got := post(t, gateway, a.path, a.body, ""); !strings.Contains(got, "pong") {
					t.Fatalf("the second provider did not answer: %s", got)
				}
				if row := usage.only(t); row.Status != inferencegw.UsageStatusSuccess || *row.Provider != "compatible:listed-2" || silent != 1 {
					t.Errorf("record = %s of %s after %d calls of the silent one, want a success of the second after one", row.Status, *row.Provider, silent)
				}
			})
		}
	}
}

func TestASilentProvider_EndsTheStreamWithAnError(t *testing.T) {
	for name, a := range streamedAPIs {
		for how, text := range map[string]string{"from the start": "", "in the middle of an answer": a.half} {
			t.Run(name+"/"+how, func(t *testing.T) {
				t.Parallel()
				gateway, usage := gatewayOver(t, "https://api.example.com/v1", a.served, testSilence, says(text))

				got := post(t, gateway, a.path, a.body, "")

				if !strings.Contains(got, "the provider sent nothing for 1s") {
					t.Errorf("the client is not told why: %s", got)
				}
				row := usage.only(t)
				if row.Status != inferencegw.UsageStatusProviderError || row.ErrorCode == nil || *row.ErrorCode != "PROVIDER_SILENT" {
					t.Errorf("record = %s %v, want a provider error with PROVIDER_SILENT", row.Status, row.ErrorCode)
				}
				if charged := row.CompletionTokens > 0; charged != (text != "") {
					t.Errorf("%d tokens out are recorded for %q", row.CompletionTokens, text)
				}
			})
		}
	}
}

// A provider that thinks for longer than the limit sends signs of life, such as
// the comments of OpenRouter and the pings of Anthropic.
func TestAThinkingProvider_IsWaitedFor(t *testing.T) {
	for name, a := range streamedAPIs {
		sign := ": still thinking\n\n"
		if name == "messages" {
			sign = "event: ping\ndata: {\"type\":\"ping\"}\n\n"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gateway, _ := gatewayOver(t, "https://api.example.com/v1", a.served, testSilence, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for range 6 {
					_, _ = io.WriteString(w, sign)
					_ = http.NewResponseController(w).Flush()
					time.Sleep(testSilence / 4)
				}
				_, _ = io.WriteString(w, a.whole)
			})
			if got := post(t, gateway, a.path, a.body, ""); !strings.Contains(got, "pong") {
				t.Errorf("answer = %s, want that of the provider", got)
			}
		})
	}
}
