package egressgw

import (
	"net/http"
	"net/netip"
	"strings"
)

// decisionInput builds the input the authz bundle decides a request on
// (docs/adr/2026-12-15-docker-runtime.md, Decision 2): the HTTP attributes of the
// call, with lowercase header names and the pseudo-headers. The policy reads
// attributes.request.http.{method, path, host, headers}.
//
// headers are the request's headers as the upstream will see them, so the
// authorization header is the platform token the proxy injected and the
// delegation header is the one it attached, never what the agent sent. For
// CONNECT the host and the path are both the target authority.
func decisionInput(r *http.Request, headers http.Header, source netip.Addr) map[string]any {
	path := r.URL.RequestURI()
	if r.Method == http.MethodConnect {
		path = r.Host
	}
	flat := make(map[string]string, len(headers)+4)
	for name, values := range headers {
		flat[strings.ToLower(name)] = strings.Join(values, ",")
	}
	flat[":authority"] = r.Host
	flat[":method"] = r.Method
	flat[":path"] = path
	flat[":scheme"] = "http"

	return map[string]any{
		"attributes": map[string]any{
			"source": map[string]any{
				"address": map[string]any{
					"socketAddress": map[string]any{"address": source.String()},
				},
			},
			"request": map[string]any{
				"http": map[string]any{
					"method":   r.Method,
					"path":     path,
					"host":     r.Host,
					"scheme":   "http",
					"protocol": r.Proto,
					"headers":  flat,
				},
			},
		},
	}
}
