package middleware

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// URLTextMiddleware answers 400 to a request whose path or query holds a NUL
// character or bytes that are not UTF-8. Postgres takes neither, so such a
// filter or id would fail in the database. It does not belong in a gateway that
// passes a URL on.
func URLTextMiddleware() Middleware {
	return NewMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !validURLText(r) {
				writeError(w, http.StatusBadRequest, "invalid_request", "the URL must be UTF-8 text without NUL characters")
				return
			}
			next.ServeHTTP(w, r)
		})
	})
}

// validURLText checks what a handler can read of the URL. A query pair that does
// not parse is dropped by r.URL.Query, so no handler sees it.
func validURLText(r *http.Request) bool {
	if !storableText(r.URL.Path) {
		return false
	}
	for key, values := range r.URL.Query() {
		if !storableText(key) {
			return false
		}
		for _, v := range values {
			if !storableText(v) {
				return false
			}
		}
	}
	return true
}

func storableText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
