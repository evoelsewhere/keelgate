package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMemoryTools(t *testing.T) {
	for name, tc := range map[string]struct {
		call     string
		status   int
		answer   string
		path     string
		sent     string
		want     string
		wantFail bool
	}{
		"recall": {
			`{"name":"recall","arguments":{"query":"tests"}}`, 200,
			`{"memories":[{"id":"mem-1","text":"Run them\none by one.","reason":"A port","sources":["a.go:1"],"repository":"github.com/acme/shop"}]}`,
			"recall", `{"query":"tests"}`, "\n- [mem-1] Run them one by one. Why: A port (for github.com/acme/shop) Sources: a.go:1", false},
		"recall without arguments": {`{"name":"recall"}`, 200, `{"memories":[]}`, "recall", `{}`, "No note fits.", false},
		"remember": {
			`{"name":"remember","arguments":{"text":"a","reason":"b"}}`, 200, `{"status":"active"}`, "remember", `{"text":"a","reason":"b"}`, "Kept. Later sessions get it.", false},
		"remember, and a person decides": {
			`{"name":"remember","arguments":{"text":"a","reason":"b"}}`, 200, `{"status":"proposed"}`, "remember", `{"text":"a","reason":"b"}`, "only once a person accepts it", false},
		"remember what is known": {`{"name":"remember","arguments":{"text":"a","reason":"b"}}`, 200, `{"status":"known"}`, "remember", `{"text":"a","reason":"b"}`, "there already", false},
		"a refusal is shown to the model": {
			`{"name":"remember","arguments":{"text":"a"}}`, 409, `{"message":"say in reason how you found this out"}`, "remember", `{"text":"a"}`,
			"remember failed: say in reason how you found this out", true},
		"feedback": {`{"name":"memory_feedback","arguments":{"memory":"mem-1","feedback":"helped"}}`, 200, `{"status":"recorded"}`, "feedback", `{"memory":"mem-1","feedback":"helped"}`, "Recorded.", false},
	} {
		t.Run(name, func(t *testing.T) {
			var path, sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				path, sent = r.Method+" "+r.URL.Path, string(b)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.answer)
			}))
			defer srv.Close()
			s := &mcpServer{sessionManagerURL: srv.URL, runID: "run-1", httpClient: srv.Client()}
			resp := s.handleToolsCall(jsonRPCRequest{ID: 1, Params: json.RawMessage(tc.call)})
			if resp.Error != nil {
				t.Fatalf("JSON-RPC error %+v", resp.Error)
			}
			if path != "POST /internal/session/run-1/memories/"+tc.path || sent != tc.sent {
				t.Errorf("sent %s %s", path, sent)
			}
			got, _ := json.Marshal(resp.Result)
			var result struct {
				IsError bool                    `json:"isError"`
				Content []struct{ Text string } `json:"content"`
			}
			if err := json.Unmarshal(got, &result); err != nil {
				t.Fatal(err)
			}
			if result.IsError != tc.wantFail || !strings.Contains(result.Content[0].Text, tc.want) {
				t.Errorf("the model reads %q (error %t), want %q", result.Content[0].Text, result.IsError, tc.want)
			}
		})
	}
}
