package sessionmanager

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// captureAuth stands in for a session-manager instance, recording the Authorization
// header it was sent.
func captureAuth(t *testing.T, status int) (*httptest.Server, *string) {
	t.Helper()
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func staticToken(tok string) TokenFunc {
	return func(context.Context) (string, error) { return tok, nil }
}

// Every session-control call must carry the caller's platform token: the
// session-manager now authenticates them and checks the principal is
// keelgate-agents.
func TestClient_SendsBearerOnEverySessionCall(t *testing.T) {
	logger := logging.NewLoggerWithOutput(io.Discard)

	tests := []struct {
		name   string
		status int
		call   func(c *Client, target Target) error
	}{
		{
			name:   "CreateSession",
			status: http.StatusCreated,
			call: func(c *Client, target Target) error {
				return c.CreateSession(context.Background(), target, CreateSessionRequest{RunID: "run-1"})
			},
		},
		{
			name:   "SendMessage",
			status: http.StatusAccepted,
			call: func(c *Client, target Target) error {
				return c.SendMessage(context.Background(), target, "run-1", "hello", 0, false, nil)
			},
		},
		{
			name:   "InterruptSession",
			status: http.StatusAccepted,
			call: func(c *Client, target Target) error {
				return c.InterruptSession(context.Background(), target, "run-1")
			},
		},
		{
			name:   "CloseSession",
			status: http.StatusNoContent,
			call: func(c *Client, target Target) error {
				return c.CloseSession(context.Background(), target, "run-1")
			},
		},
		{
			name:   "DeleteRunFolders",
			status: http.StatusAccepted,
			call: func(c *Client, target Target) error {
				return c.DeleteRunFolders(context.Background(), target, "run-1")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, got := captureAuth(t, tc.status)
			c := NewClient(logger, staticToken("tok-123"))

			if err := tc.call(c, Target{URL: srv.URL}); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if *got != "Bearer tok-123" {
				t.Errorf("Authorization = %q, want %q", *got, "Bearer tok-123")
			}
		})
	}
}

// A token that cannot be obtained must fail the call rather than send an
// unauthenticated request that the instance would reject with a confusing 401.
func TestClient_TokenErrorFailsTheCall(t *testing.T) {
	srv, got := captureAuth(t, http.StatusCreated)
	sentinel := errors.New("credential exchange unavailable")
	c := NewClient(logging.NewLoggerWithOutput(io.Discard), func(context.Context) (string, error) {
		return "", sentinel
	})

	err := c.CreateSession(context.Background(), Target{URL: srv.URL}, CreateSessionRequest{RunID: "run-1"})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want it to wrap %v", err, sentinel)
	}
	if *got != "" {
		t.Errorf("request was sent despite the token failure (Authorization %q)", *got)
	}
}

// A nil TokenFunc is the local-dev escape hatch and must not panic.

func TestTargetAt(t *testing.T) {
	if got, want := TargetAt("10.42.1.7"), (Target{URL: "http://10.42.1.7:8090"}); got != want {
		t.Errorf("TargetAt = %+v, want %+v", got, want)
	}
}

// The idle timeout rides on the message only when there is one to change.
func TestClient_SendMessageIdleTimeout(t *testing.T) {
	tests := []struct {
		name   string
		secs   int
		person bool
		want   string
	}{
		{name: "omitted when zero", secs: 0, want: `{"content":"hi"}`},
		{name: "sent when set", secs: 1200, want: `{"content":"hi","idle_timeout_secs":1200}`},
		{name: "from a person", person: true, want: `{"content":"hi","from_person":true}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusAccepted)
			}))
			t.Cleanup(srv.Close)
			c := NewClient(logging.NewLoggerWithOutput(io.Discard), staticToken("tok"))

			if err := c.SendMessage(context.Background(), Target{URL: srv.URL}, "run-1", "hi", tc.secs, tc.person, nil); err != nil {
				t.Fatalf("SendMessage: %v", err)
			}
			if got := strings.TrimSpace(string(body)); got != tc.want {
				t.Errorf("body = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestClient_Memory(t *testing.T) {
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		_, _ = io.WriteString(w, `{"working_set_bytes":350000000,"limit_bytes":1073741824}`)
	}))
	t.Cleanup(srv.Close)

	got, err := NewClient(logging.NewLoggerWithOutput(io.Discard), staticToken("tok-123")).Memory(context.Background(), Target{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Memory{WorkingSetBytes: 350000000, LimitBytes: 1073741824}); got != want {
		t.Errorf("Memory = %+v, want %+v", got, want)
	}
	if auth != "Bearer tok-123" || path != "/memory" {
		t.Errorf("request = %s with Authorization %q, want /memory with the bearer", path, auth)
	}
}

func TestClient_Bound(t *testing.T) {
	tests := []struct {
		status    int
		want      bool
		wantError bool
	}{
		{status: http.StatusOK, want: true},
		{status: http.StatusServiceUnavailable, want: false},
		{status: http.StatusForbidden, wantError: true},
	}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var auth, path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth, path = r.Header.Get("Authorization"), r.URL.Path
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(srv.Close)

			got, err := NewClient(logging.NewLoggerWithOutput(io.Discard), staticToken("tok-123")).Bound(context.Background(), Target{URL: srv.URL})
			if (err != nil) != tc.wantError || got != tc.want {
				t.Fatalf("Bound = %v, %v; want %v with error %v", got, err, tc.want, tc.wantError)
			}
			if auth != "Bearer tok-123" || path != "/health/bound" {
				t.Errorf("request = %s with Authorization %q, want /health/bound with the bearer", path, auth)
			}
		})
	}
}

// An answer without a list must not read as an instance without sessions.
func TestSessions(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		want       []string
		wantErr    bool
	}{
		{"none", `{"run_ids":[]}`, http.StatusOK, []string{}, false},
		{"some", `{"run_ids":["run-1"]}`, http.StatusOK, []string{"run-1"}, false},
		{"another body", `{"status":"ok"}`, http.StatusOK, nil, true},
		{"a release without the route", `404 page not found`, http.StatusNotFound, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/sessions" || r.Header.Get("Authorization") != "Bearer tok-123" {
					t.Errorf("request %s with %q", r.URL.Path, r.Header.Get("Authorization"))
				}
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			got, err := NewClient(logging.NewLoggerWithOutput(io.Discard), staticToken("tok-123")).Sessions(context.Background(), Target{URL: srv.URL})

			if (err != nil) != tt.wantErr || !slices.Equal(got, tt.want) {
				t.Errorf("Sessions = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestRunFolders(t *testing.T) {
	status, body := http.StatusOK, `{"run_ids":["run-1"]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/run-folders" || r.Header.Get("Authorization") != "Bearer tok-123" {
			t.Errorf("request %s with %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := NewClient(logging.NewLoggerWithOutput(io.Discard), staticToken("tok-123"))
	if got, err := c.RunFolders(context.Background(), Target{URL: srv.URL}); err != nil || !slices.Equal(got, []string{"run-1"}) {
		t.Errorf("RunFolders = %v, %v", got, err)
	}
	// An instance of a release without the route.
	status, body = http.StatusNotFound, `404 page not found`
	if got, err := c.RunFolders(context.Background(), Target{URL: srv.URL}); err == nil {
		t.Errorf("RunFolders = %v from an instance without the route", got)
	}
}
