package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestURLTextMiddleware(t *testing.T) {
	tests := []struct {
		name, target string
		want         int
	}{
		{"NUL in a query value", "/runs?q=a%00b", http.StatusBadRequest},
		{"not UTF-8 in a query value", "/runs?q=%ff", http.StatusBadRequest},
		{"NUL in a query key", "/runs?a%00=1", http.StatusBadRequest},
		{"not UTF-8 in a query key", "/runs?%ff=1", http.StatusBadRequest},
		{"NUL in a later value of a key", "/runs?q=ok&q=%00", http.StatusBadRequest},
		{"NUL in the path", "/runs/a%00b", http.StatusBadRequest},
		{"not UTF-8 in the path", "/runs/%ff", http.StatusBadRequest},
		{"accents and emoji", "/agents/%C3%A9t%C3%A9?q=Ti%E1%BA%BFng+Vi%E1%BB%87t+%F0%9F%90%9B", http.StatusOK},
		{"an escape that is only text", "/runs?q=%2500", http.StatusOK},
		{"a query that cannot be parsed", "/runs?q=%zz&limit=1", http.StatusOK},
		{"no query", "/runs", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reached := false
			h := MiddlewareChain(URLTextMiddleware())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tt.target, nil))

			if w.Code != tt.want || reached != (tt.want == http.StatusOK) {
				t.Errorf("status %d, handler reached %v, want %d; body %s", w.Code, reached, tt.want, w.Body)
			}
		})
	}
}
