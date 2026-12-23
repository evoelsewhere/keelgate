package events

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func TestStream_ReadsRecordsAfterTheCursor(t *testing.T) {
	var gotAfter, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAfter, gotAuth = r.URL.Query().Get("after"), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, ": keepalive\n\n"+
			"id: 8\ndata: {\"seq\":8,\"event\":{\"id\":\"e-8\"}}\n\n"+
			"id: 9\ndata: {\"seq\":9,\"event\":{\"id\":\"e-9\"}}\n\n")
	}))
	defer srv.Close()
	c := NewClient(srv.URL, func(context.Context) (string, error) { return "tok", nil }, logging.NewLoggerWithOutput(io.Discard))

	var seqs []int64
	if err := c.Stream(context.Background(), Query{After: 7}, func(r Record) error {
		seqs = append(seqs, r.Seq)
		return nil
	}); err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if gotAfter != "7" || gotAuth != "Bearer tok" || len(seqs) != 2 || seqs[1] != 9 {
		t.Errorf("after=%q auth=%q seqs=%v", gotAfter, gotAuth, seqs)
	}

	stop := errors.New("stop")
	if err := c.Stream(context.Background(), Query{After: 7}, func(Record) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("Stream = %v, want the handler's error", err)
	}
}

func TestStream_Query(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
	}))
	defer srv.Close()
	c := NewClient(srv.URL, func(context.Context) (string, error) { return "tok", nil }, logging.NewLoggerWithOutput(io.Discard))

	for _, tc := range []struct {
		q    Query
		want url.Values
	}{
		{Query{}, url.Values{"after": {"0"}}},
		{Query{After: 7, Live: true, Tenant: "t1", Categories: []string{"agents.run"}}, url.Values{"tenant": {"t1"}, "category": {"agents.run"}}},
		{Query{After: 7, Tenant: "t1"}, url.Values{"after": {"7"}, "tenant": {"t1"}}},
	} {
		if err := c.Stream(context.Background(), tc.q, func(Record) error { return nil }); err != nil {
			t.Fatalf("Stream(%+v): %v", tc.q, err)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Stream(%+v) sent %v, want %v", tc.q, got, tc.want)
		}
	}
}

func TestStream_RefusedStatus(t *testing.T) {
	for status, want := range map[int]error{http.StatusForbidden: ErrUnexpectedStatus, http.StatusGone: ErrEventRemoved} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		c := NewClient(srv.URL, func(context.Context) (string, error) { return "tok", nil }, logging.NewLoggerWithOutput(io.Discard))
		if err := c.Stream(context.Background(), Query{}, func(Record) error { return nil }); !errors.Is(err, want) {
			t.Errorf("status %d: Stream = %v, want %v", status, err, want)
		}
		srv.Close()
	}
}

// An id without data is the stream's position. The id of an event, and a comment, are not.
func TestStream_ReportsAnIDThatComesWithoutAnEvent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "id: 0\n\n"+": keepalive\n\n"+
			"id: 8\ndata: {\"seq\":8,\"event\":{\"id\":\"e-8\"}}\n\n"+
			"id: 12\n\n"+"id: nonsense\n\n")
	}))
	defer srv.Close()
	c := NewClient(srv.URL, func(context.Context) (string, error) { return "tok", nil }, logging.NewLoggerWithOutput(io.Discard))
	var positions, seqs []int64

	err := c.Stream(context.Background(), Query{Live: true, OnPosition: func(seq int64) { positions = append(positions, seq) }},
		func(rec Record) error { seqs = append(seqs, rec.Seq); return nil })

	if err != nil || !slices.Equal(positions, []int64{0, 12}) || !slices.Equal(seqs, []int64{8}) {
		t.Errorf("positions %v, events %v, err %v, want positions [0 12] and event 8", positions, seqs, err)
	}
}
