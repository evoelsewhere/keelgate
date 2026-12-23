package egressgw

import (
	"net/http"
	"strings"
)

// forwardableTarget reports whether the path a request is classified and
// decided on is the path its upstream receives. A request-target such as
// "https:https://host/x" parses with an empty Path and is forwarded from
// URL.Opaque, "*" and an authority name no path at all, and a dot segment,
// encoded or not, can be resolved by the upstream to another resource.
func forwardableTarget(r *http.Request) bool {
	u := r.URL
	if r.Method == http.MethodConnect || u == nil || u.Opaque != "" || !strings.HasPrefix(u.Path, "/") {
		return false
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}
