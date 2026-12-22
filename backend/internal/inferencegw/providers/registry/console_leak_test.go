package registry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/openai/openai-go/v3"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
)

// The marker keys of the flow. Their secret portions appear nowhere else.
const (
	markerPrefix = "sk-proj-"
	markerFirst  = markerPrefix + "Jq8Wn3Zt6Yp1Rk5Xv"
	markerSecond = markerPrefix + "Bd4Gh9Mf2Cs7Lx0Vt"
)

// echoProvider accepts one key and repeats whatever else it gets in its errors,
// as OpenAI does on a 401.
func echoProvider(t *testing.T, accepted *string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case key != *accepted:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"Incorrect API key provided: `+key+`"}}`)
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1"}]}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"rejected, key `+key+`"}}`)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL + "/v1"
}

type flowStore interface {
	Store
	consoleStore
}

// runProviderFlow drives a provider through its life over HTTP with marker
// keys, and returns everything that was answered, logged or traced, and the
// errors the inference path gave.
func runProviderFlow(t *testing.T, store flowStore, name string) (*consoleAPI, string) {
	t.Helper()
	spans := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	accepted := markerFirst
	base := echoProvider(t, &accepted)
	guard := &httpclient.EndpointGuard{AllowPrivate: true, Check: func(netip.Addr) error { return nil }}
	a := newConsoleAPI(t, store, guard, true)
	var inference strings.Builder
	ctx, span := otel.Tracer("flow").Start(t.Context(), "inference")
	defer span.End()
	call := func() {
		connector, ok := a.router.Connector(inferencegw.ProviderName("compatible:" + name))
		if !ok {
			t.Fatal("no connector")
		}
		_, err := connector.ChatCompletion(ctx, openai.ChatCompletionNewParams{Model: "m1",
			Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")}})
		if err == nil {
			t.Fatal("the call did not fail")
		}
		if ce, ok := errors.AsType[*inferencegw.ConnectorError](err); ok {
			fmt.Fprint(&inference, ce.ProviderMessage)
		}
		fmt.Fprint(&inference, err)
		span.RecordError(err)
	}
	endpoint := `"preset":"compatible","apis":["chatCompletions"],"base_url":"` + base + `"`
	path := "/providers/" + name

	a.want(a.call("POST", "/providers/test", `{`+endpoint+`,"api_key":"`+markerSecond+`"}`), 200, "")
	a.want(a.call("POST", "/providers/test", `{`+endpoint+`,"api_key":"`+markerFirst+`"}`), 200, "")
	a.want(a.call("POST", "/providers", `{"name":"`+name+`",`+endpoint+`,"api_key":"`+markerFirst+`"}`), 201, "")
	a.reload()
	if got := a.want(a.call("GET", "/providers", ""), 200, ""); !listedAs(got, name, "ready") {
		t.Errorf("list = %v", got.list)
	}
	call()
	// The provider now refuses the stored key.
	accepted = markerSecond
	a.reload()
	if got := a.want(a.call("GET", "/providers", ""), 200, ""); !listedAs(got, name, "error") {
		t.Errorf("list = %v", got.list)
	}
	call()
	a.want(a.call("POST", path+"/test", ""), 200, "")
	a.want(a.call("PUT", path+"/credential", `{"api_key":"`+markerSecond+`"}`), 200, "")
	a.reload()
	call()
	a.want(a.call("PUT", path, `{"version":2,"display_name":"Mine","enabled":true,"base_url":"`+base+`x"}`), 400, "credential_required")
	a.want(a.call("PUT", path, `{"version":2,"display_name":"Mine","enabled":true}`), 200, "")
	a.want(a.call("PUT", path, `{"version":2,"display_name":"Late","enabled":true,"api_key":"`+markerFirst+`"}`), 409, "version_conflict")
	a.want(a.call("POST", "/providers", `{"name":"`+name+`",`+endpoint+`,"api_key":"`+markerFirst+`"}`), 409, "resource_exists")
	a.want(a.call("DELETE", path, ""), 204, "")

	seen := a.responses.String() + a.log.String() + inference.String()
	for _, s := range spans.Ended() {
		seen += fmt.Sprint(s.Name(), s.Status().Description, s.Attributes())
		for _, e := range s.Events() {
			seen += fmt.Sprint(e.Name, e.Attributes)
		}
	}
	if len(spans.Ended()) == 0 || inference.Len() == 0 {
		t.Error("the flow recorded no span or no error")
	}
	return a, seen
}

func listedAs(got answer, name, status string) bool {
	for _, row := range got.list {
		if row["resource"] == name {
			return row["status"] == status
		}
	}
	return false
}

// assertNoKey fails for any six characters of a marker's secret portion in text.
func assertNoKey(t *testing.T, where, text string) {
	t.Helper()
	for _, key := range []string{markerFirst, markerSecond} {
		secret := strings.TrimPrefix(key, markerPrefix)
		for i := 0; i+6 <= len(secret); i++ {
			if at := strings.Index(text, secret[i:i+6]); at >= 0 {
				t.Errorf("%s holds a part of a key: ...%s...", where, text[max(0, at-200):min(len(text), at+40)])
				return
			}
		}
	}
}

func TestConsoleFlowNeverShowsAKey(t *testing.T) {
	store := newMemConsole()
	_, seen := runProviderFlow(t, store, "flow")
	assertNoKey(t, "a response, log, span or error", seen)
	if len(store.events) != 4 {
		t.Errorf("events = %v", store.events)
	}
	assertNoKey(t, "an event", strings.Join(store.events, "\n"))
}

func TestPostgres_ConsoleFlowNeverShowsAKey(t *testing.T) {
	store, pool := testStore(t)
	name := "flow-" + uuid.NewString()[:8]
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM inference_providers WHERE name = $1`, name)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE envelope->>'subject' = $1`, "providers/"+name)
	})
	_, seen := runProviderFlow(t, store, name)
	assertNoKey(t, "a response, log, span or error", seen)
	types, envelopes := outbox(t, pool, name)
	if len(types) != 4 {
		t.Errorf("events = %v", types)
	}
	assertNoKey(t, "an event", envelopes)
	var rows string
	if err := pool.QueryRow(context.Background(),
		`SELECT COALESCE(string_agg(p::text, ''), '') FROM inference_providers p`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	assertNoKey(t, "a row", rows)
}
