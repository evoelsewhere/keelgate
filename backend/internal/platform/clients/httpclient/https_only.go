package httpclient

import (
	"fmt"
	"net/http"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// HTTPSOnly refuses every request through next that is not https, so that a credential is never sent in the clear.
func HTTPSOnly(next http.RoundTripper) http.RoundTripper { return httpsOnly{next} }

type httpsOnly struct{ next http.RoundTripper }

func (t httpsOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, fmt.Errorf("%w: %s is not https", integrations.ErrAddressRefused, r.URL.Host)
	}
	return t.next.RoundTrip(r)
}
