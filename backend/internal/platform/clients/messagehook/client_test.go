package messagehook

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestParseAddress(t *testing.T) {
	for raw, want := range map[string]error{
		"https://hooks.example.com/services/T0/secret?x=1": nil,
		"https://hooks.example.com:8443/x":                 nil,
		"https://93.184.216.34/x":                          nil,
		"":                                                 ErrAddress,
		"http://hooks.example.com/x":                       ErrAddress,
		"ftp://hooks.example.com/x":                        ErrAddress,
		"https:///x":                                       ErrAddress,
		"https:hooks.example.com":                          ErrAddress,
		"https://user:pass@hooks.example.com/x":            ErrAddress,
		"https://hooks.example.com/x#y":                    ErrAddress,
		"https://hooks.example.com/%zz":                    ErrAddress,
		"https://" + strings.Repeat("a", maxAddressLen):    ErrAddress,
		"https://127.0.0.1/x":                              ErrPrivate,
		"https://[::1]/x":                                  ErrPrivate,
		"https://10.0.0.5/x":                               ErrPrivate,
		"https://169.254.169.254/latest/meta-data":         ErrPrivate,
		"https://[::ffff:192.168.1.1]/x":                   ErrPrivate,
		"https://100.64.0.1/x":                             ErrPrivate,
	} {
		_, err := ParseAddress(raw)
		if !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("%q: err = %v, want %v", raw, err, want)
		}
		if err != nil && raw != "" && strings.Contains(err.Error(), raw) {
			t.Errorf("%q: the error holds the address: %v", raw, err)
		}
	}
}

// localClient reaches the test server, which is on a loopback address with a certificate of its own.
func localClient(t *testing.T, srv *httptest.Server, logs io.Writer) *Client {
	t.Helper()
	guard := &httpclient.EndpointGuard{Check: func(netip.Addr) error { return nil }}
	transport := guard.Transport()
	transport.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	return newClient(logging.NewLoggerWithOutput(logs), transport)
}

func address(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestPost_SignsAndHidesTheAddress(t *testing.T) {
	spans := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(before) })
	ctx, span := provider.Tracer("test").Start(context.Background(), "parent")
	defer span.End()

	var got *http.Request
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var logs bytes.Buffer
	c := localClient(t, srv, &logs)
	if err := c.Post(ctx, address(t, srv.URL+"/services/SECRETPATH?token=SECRETQUERY"), "key", "d-1", []byte(`{"text":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	if got.URL.Path != "/services/SECRETPATH" || got.URL.RawQuery != "token=SECRETQUERY" || got.Method != http.MethodPost {
		t.Errorf("request = %s %s", got.Method, got.URL)
	}
	if want := "sha256=" + Sign("key", got.Header.Get(HeaderTimestamp), body); got.Header.Get(HeaderSignature) != want || got.Header.Get(HeaderDelivery) != "d-1" {
		t.Errorf("headers = %v, want signature %s", got.Header, want)
	}
	if got.Header.Get("Traceparent") != "" {
		t.Error("the platform's trace went out")
	}
	for _, s := range spans.GetSpans() {
		if text := s.Name + s.Status.Description; strings.Contains(text, "SECRET") {
			t.Errorf("span %q holds the address", s.Name)
		}
		for _, a := range s.Attributes {
			if strings.Contains(a.Value.Emit(), "SECRET") {
				t.Errorf("span attribute %s holds the address", a.Key)
			}
		}
	}
	if strings.Contains(logs.String(), "SECRET") {
		t.Error("the log holds the address")
	}
}

func TestPost_Answers(t *testing.T) {
	var inside int
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { inside++ }))
	defer target.Close()
	for name, tc := range map[string]struct {
		status int
		header map[string]string
		want   error
	}{
		"ok":           {http.StatusOK, nil, nil},
		"not found":    {http.StatusNotFound, nil, ErrRefused},
		"gone":         {http.StatusGone, nil, ErrRefused},
		"server error": {http.StatusBadGateway, nil, ErrUnavailable},
		"rate limited": {http.StatusTooManyRequests, map[string]string{"Retry-After": "30"}, ErrUnavailable},
		"redirect":     {http.StatusTemporaryRedirect, map[string]string{"Location": target.URL}, ErrRedirect},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			for k, v := range tc.header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte("INSIDE"))
		}))
		err := localClient(t, srv, io.Discard).Post(context.Background(), address(t, srv.URL+"/SECRETPATH"), "k", "d", []byte(`{}`))
		srv.Close()
		if !errors.Is(err, tc.want) || (tc.want == nil) != (err == nil) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
		if err != nil && (strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "INSIDE")) {
			t.Errorf("%s: the error holds the address or the answer: %v", name, err)
		}
		var retry *RetryError
		if name == "rate limited" && (!errors.As(err, &retry) || retry.After.Seconds() != 30) {
			t.Errorf("err = %v, want to wait 30 seconds", err)
		}
	}
	if inside != 0 {
		t.Error("the redirect was followed")
	}
}

// The check is on the address the socket connects to, so a name that leads inside is refused, and no name or address of
// the inside is told.
func TestPost_RefusesAnAddressInside(t *testing.T) {
	var reached bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	c := NewClient(logging.NewLoggerWithOutput(io.Discard), &httpclient.EndpointGuard{})
	port := address(t, srv.URL).Port()
	for _, host := range []string{"127.0.0.1", "localhost"} {
		err := c.Post(context.Background(), address(t, "https://"+host+":"+port+"/x"), "k", "d", []byte(`{}`))
		if !errors.Is(err, ErrPrivate) || strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("%s: err = %v, want ErrPrivate without the address", host, err)
		}
	}
	if reached {
		t.Error("the message reached the inside")
	}
}

func TestPost_NoAnswer(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	c := localClient(t, srv, io.Discard)
	addr := address(t, srv.URL+"/SECRETPATH")
	srv.Close()
	if err := c.Post(context.Background(), addr, "k", "d", []byte(`{}`)); !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("err = %v, want ErrUnavailable without the address", err)
	}
}
