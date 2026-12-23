package github

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func pkt(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

func testPublicClient(url string) *PublicClient {
	guard := &httpclient.EndpointGuard{Check: func(netip.Addr) error { return nil }}
	return NewPublicClient(PublicConfig{WebBaseURL: url, ArchiveBaseURL: url, APIBaseURL: url}, guard, logging.NewDevelopmentLogger())
}

func TestPublicClient_ListRefs(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/acme/skills.git/info/refs" || r.URL.Query().Get("service") != "git-upload-pack" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, pkt("# service=git-upload-pack\n")+"0000"+
			pkt(a+" HEAD\x00symref=HEAD:refs/heads/main\n")+pkt(a+" refs/heads/main\n")+pkt(b+" refs/tags/v1^{}\n")+"0000")
	}))
	defer srv.Close()
	c := testPublicClient(srv.URL)
	refs, err := c.ListRefs(t.Context(), "", "acme", "skills")
	if err != nil || refs["HEAD"] != a || refs["refs/heads/main"] != a || refs["refs/tags/v1^{}"] != b || len(refs) != 3 {
		t.Errorf("refs = %v %v", refs, err)
	}
	if _, err := c.ListRefs(t.Context(), "", "acme", "private"); !errors.Is(err, ErrNotFound) {
		t.Errorf("private repository: err = %v, want ErrNotFound", err)
	}
}

func TestPublicClient_RefusesRedirectsToOtherHosts(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the other host was called") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/x?token=secret", http.StatusFound)
	}))
	defer srv.Close()
	err := testPublicClient(srv.URL).GetArchive(t.Context(), "", "acme", "skills", strings.Repeat("a", 40), func(io.Reader) error { return nil })
	if !errors.Is(err, httpclient.ErrRedirectRefused) || strings.Contains(err.Error(), "secret") {
		t.Errorf("err = %v, want a refused redirect without the address", err)
	}
}

func TestPublicClient_GuardsTheAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("a refused address was called") }))
	defer srv.Close()
	c := NewPublicClient(PublicConfig{WebBaseURL: srv.URL}, &httpclient.EndpointGuard{}, logging.NewDevelopmentLogger())
	if _, err := c.ListRefs(t.Context(), "", "acme", "skills"); err == nil {
		t.Error("a loopback address was read")
	}
}
