package egressgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
)

func TestCheckConnection(t *testing.T) {
	c := newClient(t, &bytes.Buffer{}, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["tenant_id"] != "example" ||
			r.URL.Path != "/api/v1/internal/connections/github/check" || r.Header.Get("Authorization") != "Bearer self-token" {
			t.Errorf("request %s %v (%v)", r.URL.Path, body, err)
		}
		_, _ = w.Write([]byte(`{"parts":{"app":null,"clock":{"code":"clock_off","clock_seconds":-720}}}`))
	})
	got, err := c.CheckConnection(context.Background(), "example", "github")
	if err != nil {
		t.Fatal(err)
	}
	if fault, known := got.Parts[connections.CheckApp]; !known || fault != nil {
		t.Errorf("app = %v, %v; want known and without a fault", fault, known)
	}
	if fault := got.Parts[connections.CheckClock]; fault == nil || fault.ClockSeconds != -720 {
		t.Errorf("clock = %+v", fault)
	}
	if _, known := got.Parts[connections.CheckCommentToken]; known {
		t.Error("the comment token is known without an answer about it")
	}

	down := newClient(t, &bytes.Buffer{}, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	if got, err := down.CheckConnection(context.Background(), "example", "github"); err == nil || len(got.Parts) != 0 {
		t.Errorf("a 500 = %+v, %v; want an error and nothing known", got, err)
	}
}
