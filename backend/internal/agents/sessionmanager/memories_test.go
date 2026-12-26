package sessionmanager

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The control plane's refusals reach the agent in their own words, and its failures do not.
func TestHTTPNotifier_Memories(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		answer  string
		refused string
		ok      bool
	}{
		"an answer":            {200, `{"status":"proposed"}`, "", true},
		"a second proposal":    {409, `{"code":"conflict","message":"this run proposed a memory already"}`, "this run proposed a memory already", false},
		"a text too long":      {400, `{"message":"at most 500 characters"}`, "at most 500 characters", false},
		"the database is down": {500, `{"message":"dial tcp 10.0.0.1: refused"}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			var path, body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				path, body = r.URL.Path, string(b)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.answer)
			}))
			defer srv.Close()
			raw, err := NewHTTPNotifier(srv.URL, logging.NewLoggerWithOutput(io.Discard)).Memories(t.Context(), "run-1", "remember", json.RawMessage(`{"text":"a"}`))
			if path != "/internal/runs/run-1/memories/remember" || body != `{"text":"a"}` {
				t.Errorf("sent %s %s", path, body)
			}
			var refused *MemoryRefused
			switch {
			case tc.ok:
				if err != nil || string(raw) != tc.answer {
					t.Errorf("got %s, %v", raw, err)
				}
			case tc.refused != "":
				if !errors.As(err, &refused) || refused.Message != tc.refused {
					t.Errorf("got %v, want the refusal %q", err, tc.refused)
				}
			default:
				if err == nil || errors.As(err, &refused) {
					t.Errorf("a failure came through as %v", err)
				}
			}
		})
	}
}
