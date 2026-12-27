package httpclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSilenceLimit(t *testing.T) {
	const limit = time.Second
	write := func(w http.ResponseWriter, text string) {
		_, _ = io.WriteString(w, text)
		_ = http.NewResponseController(w).Flush()
	}
	for name, tc := range map[string]struct {
		limit  time.Duration
		serve  http.HandlerFunc
		read   func(io.Reader) // before the rest is read
		silent bool
	}{
		"no headers":          {limit, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, nil, true},
		"headers and no body": {limit, func(w http.ResponseWriter, r *http.Request) { write(w, ""); <-r.Context().Done() }, nil, true},
		"half an answer":      {limit, func(w http.ResponseWriter, r *http.Request) { write(w, "half"); <-r.Context().Done() }, nil, true},
		"signs of life for longer than the limit": {limit, func(w http.ResponseWriter, _ *http.Request) {
			for range 6 {
				write(w, ": still here\n")
				time.Sleep(limit / 4)
			}
		}, nil, false},
		"a slow reader": {limit, func(w http.ResponseWriter, _ *http.Request) { write(w, "all of it") }, func(body io.Reader) {
			_, _ = io.ReadFull(body, make([]byte, 3))
			time.Sleep(limit * 3 / 2)
		}, false},
		"no limit": {0, func(w http.ResponseWriter, _ *http.Request) { time.Sleep(50 * time.Millisecond); write(w, "late") }, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(tc.serve)
			defer srv.Close()
			ctx, release := WithSilenceLimit(t.Context(), tc.limit)
			defer release()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, http.NoBody)
			if err != nil {
				t.Fatal(err)
			}

			resp, err := NewStreamingHTTPClient(nil).Do(req)
			if err == nil {
				defer resp.Body.Close()
				if tc.read != nil {
					tc.read(resp.Body)
				}
				_, err = io.ReadAll(resp.Body)
			}

			if tc.silent != errors.Is(context.Cause(ctx), ErrSilent) || tc.silent != (err != nil) {
				t.Errorf("err = %v, cause = %v, want silence found: %v", err, context.Cause(ctx), tc.silent)
			}
		})
	}
}
