package github

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestProposeChange(t *testing.T) {
	var calls []string
	pullStatus := http.StatusCreated
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/repos/acme/shop"))
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		wrong := ""
		answer := `{}`
		switch strings.TrimPrefix(r.URL.Path, "/repos/acme/shop") {
		case "/git/commits/base":
			answer = `{"sha":"base","tree":{"sha":"base-tree"}}`
		case "/git/trees":
			tree, _ := body["tree"].([]any)
			first, _ := tree[0].(map[string]any)
			if body["base_tree"] != "base-tree" || len(tree) != 2 || first["path"] != "a.yaml" || first["content"] != "a: 1\n" || first["mode"] != "100644" {
				wrong = string(raw)
			}
			answer = `{"sha":"new-tree"}`
		case "/git/commits":
			if body["tree"] != "new-tree" || body["message"] != "Add it" {
				wrong = string(raw)
			}
			answer = `{"sha":"new-commit"}`
		case "/git/refs":
			if body["ref"] != "refs/heads/keelgate-x" || body["sha"] != "new-commit" {
				wrong = string(raw)
			}
		case "/pulls":
			if body["head"] != "keelgate-x" || body["base"] != "main" || body["body"] != "Why" {
				wrong = string(raw)
			}
			answer = `{"number":7,"html_url":"https://github.com/acme/shop/pull/7","state":"open"}`
			w.WriteHeader(pullStatus)
		case "":
			answer = `{"default_branch":"trunk"}`
		case "/pulls/7":
			answer = `{"number":7,"state":"closed","merged":true}`
		}
		if wrong != "" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("%s %s sent %s", r.Method, r.URL.Path, wrong)
		}
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, logging.NewLoggerWithOutput(io.Discard))
	change := Change{Base: "main", Commit: "base", Branch: "keelgate-x", Title: "Add it", Body: "Why", Files: map[string][]byte{"b.yaml": []byte("b: 1\n"), "a.yaml": []byte("a: 1\n")}}
	pr, err := c.ProposeChange(t.Context(), "tok", "acme", "shop", change)
	if err != nil || pr.Number != 7 || pr.URL != "https://github.com/acme/shop/pull/7" {
		t.Fatalf("pull request = %+v, %v", pr, err)
	}
	if want := []string{"GET /git/commits/base", "POST /git/trees", "POST /git/commits", "POST /git/refs", "POST /pulls"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v", calls)
	}
	if pr, err = c.GetPullRequest(t.Context(), "tok", "acme", "shop", 7); err != nil || !pr.Merged {
		t.Errorf("read = %+v, %v", pr, err)
	}
	if branch, branchErr := c.DefaultBranch(t.Context(), "tok", "acme", "shop"); branchErr != nil || branch != "trunk" {
		t.Errorf("default branch = %q, %v", branch, branchErr)
	}
	// A branch that nobody asked to merge does not stay.
	calls, pullStatus = nil, http.StatusForbidden
	_, err = c.ProposeChange(t.Context(), "tok", "acme", "shop", change)
	if status, ok := errors.AsType[*StatusError](err); !ok || status.Code != http.StatusForbidden || calls[len(calls)-1] != "DELETE /git/refs/heads/keelgate-x" {
		t.Errorf("refused = %v after %v", err, calls)
	}
}

// A refusal says what GitHub says, also when the body is longer than what goes into the error.
func TestStatusErrorHasTheReason(t *testing.T) {
	for body, want := range map[string]string{
		`{"message":"Repository was archived so is read-only."}`:                                                "Repository was archived so is read-only.",
		`{"message":"Validation Failed","errors":[{"resource":"PullRequest","field":"base","code":"invalid"}]}`: "Validation Failed: base invalid",
		`{"message":"Rules","errors":["` + strings.Repeat("x", 600) + `"]}`:                                     "Rules: " + strings.Repeat("x", maxReason-7),
		`{"message":"Rules","errors":[{"message":"No\ntags"}]}`:                                                 "Rules: No tags",
		`<html>`: "",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, body)
		}))
		_, err := NewClient(srv.URL, logging.NewLoggerWithOutput(io.Discard)).GetPullRequest(t.Context(), "tok", "acme", "shop", 7)
		srv.Close()
		if status, ok := errors.AsType[*StatusError](err); !ok || status.Code != http.StatusUnprocessableEntity || status.Message != want {
			t.Errorf("%s = %+v", body, err)
		}
	}
}
