package declared

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func newClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	tok := func(context.Context) (string, error) { return "tok", nil }
	return NewClient(srv.URL+"/api/v1", tok, logging.NewLoggerWithOutput(io.Discard))
}

func TestApply(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/internal/declared/triggers" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("request %s %s auth %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		var item declarative.Item
		if err := json.NewDecoder(r.Body).Decode(&item); err != nil || item.Name != "t1" || string(item.Secret) != "s" {
			t.Errorf("item %+v (%v)", item, err)
		}
		_, _ = w.Write([]byte(`{"outcome":"Projected","id":"x","ready":true}`))
	})
	res, err := c.Apply(context.Background(), declarative.KindTriggers, declarative.Item{TenantID: "acme", Name: "t1", UID: "u", Spec: json.RawMessage(`{}`), Secret: []byte("s")})
	if err != nil || res != (declarative.Result{Outcome: declarative.OutcomeProjected, ID: "x", Ready: true}) {
		t.Errorf("Apply = %+v, %v", res, err)
	}
}

func TestDeleteAndList(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "DELETE /api/v1/internal/declared/agents/acme/a1":
			w.WriteHeader(http.StatusNoContent)
		case "GET /api/v1/internal/declared/agents/acme":
			_, _ = w.Write([]byte(`{"items":[{"name":"a1","uid":"u1"}]}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	if err := c.Delete(context.Background(), declarative.KindAgents, "acme", "a1"); err != nil {
		t.Errorf("Delete: %v", err)
	}
	items, err := c.List(context.Background(), declarative.KindAgents, "acme")
	if err != nil || len(items) != 1 || items[0] != (declarative.Declared{Name: "a1", UID: "u1"}) {
		t.Errorf("List = %+v, %v", items, err)
	}
}

func TestErrors(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	if err := c.Delete(context.Background(), declarative.KindAgents, "acme", "a1"); !errors.Is(err, ErrUnexpectedStatus) {
		t.Errorf("err = %v, want ErrUnexpectedStatus", err)
	}

	tokenErr := errors.New("no token")
	c.token = func(context.Context) (string, error) { return "", tokenErr }
	if _, err := c.List(context.Background(), declarative.KindAgents, "acme"); !errors.Is(err, tokenErr) {
		t.Errorf("err = %v, want the token error", err)
	}
}

func TestConsoleResources(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/internal/console-resources" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("request %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.RawQuery {
		case "":
			_, _ = w.Write([]byte(`{"version":"v1","unchanged":false,"resources":[{"id":"i","tenant_id":"acme","kind":"Integration","name":"gh","version":3,"spec":{},"sealed_credentials":{"private-key":"sealed"}}]}`))
		case "version=v1":
			_, _ = w.Write([]byte(`{"version":"v1","unchanged":true,"resources":[]}`))
		default:
			t.Errorf("query %q", r.URL.RawQuery)
		}
	})

	first, err := c.ConsoleResources(context.Background(), "")
	if err != nil || first.Unchanged || len(first.Resources) != 1 || first.Resources[0].SealedCredentials["private-key"] != "sealed" {
		t.Errorf("first = %+v, %v", first, err)
	}
	again, err := c.ConsoleResources(context.Background(), first.Version)
	if err != nil || !again.Unchanged || len(again.Resources) != 0 {
		t.Errorf("again = %+v, %v", again, err)
	}
}

func TestExport(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/internal/declared/triggers/a/id-1/export", "/internal/declared/triggers/a/id-1/export":
			_, _ = io.WriteString(w, `{"name":"nightly","spec":{"kind":"manual"}}`)
		case "/api/v1/internal/declared/triggers/a/id-1/change", "/internal/declared/triggers/a/id-1/change":
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"request":{"name":"x"},"agents":{"at-1":"po"}}`+"\n" && string(body) != `{"request":{"name":"x"},"agents":{"at-1":"po"}}` {
				t.Errorf("sent %s", body)
			}
			_, _ = io.WriteString(w, `{"before":{"name":"nightly"},"after":{"name":"nightly"},"problem":"no"}`)
		case "/api/v1/internal/declared/triggers/a/gone/export", "/internal/declared/triggers/a/gone/export":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}).Kind(declarative.KindTriggers)
	out, err := c.Export(t.Context(), "a", "id-1")
	if err != nil || out.Name != "nightly" || string(out.Spec) != `{"kind":"manual"}` {
		t.Errorf("exported = %+v, %v", out, err)
	}
	changed, err := c.Change(t.Context(), "a", "id-1", declarative.Change{Request: json.RawMessage(`{"name":"x"}`), Agents: map[string]string{"at-1": "po"}})
	if err != nil || changed.Problem != "no" || changed.After.Name != "nightly" {
		t.Errorf("changed = %+v, %v", changed, err)
	}
	if _, err = c.Export(t.Context(), "a", "gone"); !errors.Is(err, declarative.ErrNoItem) {
		t.Errorf("a trigger that is gone = %v", err)
	}
	if _, err = c.Export(t.Context(), "a", "down"); err == nil || errors.Is(err, declarative.ErrNoItem) {
		t.Errorf("a service that is down = %v", err)
	}
}
