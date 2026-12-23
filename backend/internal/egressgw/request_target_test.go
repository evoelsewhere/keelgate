package egressgw

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/credentials"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/k8sbearer"
	"github.com/evoelsewhere/keelgate/backend/internal/credentials/adapters/passthrough"
	"github.com/evoelsewhere/keelgate/backend/internal/egressgw/tlsca/testtlsca"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// tunnelRequest opens a tunnel to authority and sends requestLine inside it
// as written, then returns the answer's status.
func tunnelRequest(t *testing.T, gatewayAddr, authority, requestLine string) int {
	t.Helper()
	raw, err := net.Dial("tcp", gatewayAddr)
	if err != nil {
		t.Fatalf("dial gateway: %v", err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := fmt.Fprintf(raw, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", authority, authority); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}
	connResp, err := http.ReadResponse(bufio.NewReader(raw), &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	_ = connResp.Body.Close()
	tlsConn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, ServerName: "k8s.test"})
	if _, err := fmt.Fprintf(tlsConn, "%s\r\nHost: %s\r\n\r\n", requestLine, authority); err != nil {
		t.Fatalf("write inner request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(tlsConn), nil)
	if err != nil {
		t.Fatalf("read inner response: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestConnect_RefusesTargetsClassifiedUnlikeForwarded sends request lines whose
// classified path differs from what the upstream would receive. None reaches
// the upstream, whatever the caller holds.
func TestConnect_RefusesTargetsClassifiedUnlikeForwarded(t *testing.T) {
	var (
		mu   sync.Mutex
		seen []string
	)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, r.RequestURI)
	}))
	defer upstream.Close()
	authority := strings.TrimPrefix(upstream.URL, "https://")

	logger := logging.NewLoggerWithOutput(io.Discard)
	ca, _, err := testtlsca.NewCA("acme")
	if err != nil {
		t.Fatalf("testtlsca.NewCA: %v", err)
	}
	repo := &memConnRepo{items: map[string]*credentials.Connection{}}
	_ = repo.Create(context.Background(), &credentials.Connection{
		TenantID: "acme", Name: "prod", Adapter: credentials.AdapterKubernetesBearer,
		BaseHost: authority, SecretRef: "acme.prod.token",
	})
	registry := NewAdapterRegistry()
	registry.Register(k8sbearer.New(stubSecrets{pem: []byte("sa-token")}, logger))
	broker := NewBroker(&stubEvaluator{allow: true}, repo, registry, passthrough.New(), logger)
	forward := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	claims := claimsFor("acme", "agent:acme/coder", "run-1")
	inner := authInjector(claims, NewProxyHandler(broker, forward, testBrand, nil, logger))
	connect := NewConnectHandler(&fixedCABundle{tenant: "acme", ca: ca}, inner, repo, logger)
	gateway := httptest.NewServer(authInjector(claims, connect))
	defer gateway.Close()
	gatewayAddr := strings.TrimPrefix(gateway.URL, "http://")

	refused := []string{
		"GET https:https://k8s.test/api/v1/namespaces/default/secrets HTTP/1.1",
		"GET http:api/v1/namespaces/default/secrets HTTP/1.1",
		"GET https://k8s.test HTTP/1.1",
		"OPTIONS * HTTP/1.1",
		"CONNECT k8s.test:443 HTTP/1.1",
		"CONNECT /api/v1/namespaces/default/secrets HTTP/1.1",
		"GET /api/v1/namespaces/default/pods/../secrets HTTP/1.1",
		"GET /api/v1/namespaces/default/pods/%2e%2e/secrets HTTP/1.1",
		"GET /api/v1/namespaces/default/secrets%2F..%2Fpods HTTP/1.1",
		"GET /api/v1/./secrets HTTP/1.1",
	}
	for _, line := range refused {
		if got := tunnelRequest(t, gatewayAddr, authority, line); got != http.StatusBadRequest {
			t.Errorf("%q: status = %d, want 400", line, got)
		}
	}
	// An empty segment moves the resource to another position for the API server.
	if got := tunnelRequest(t, gatewayAddr, authority, "GET /api/v1/namespaces//secrets HTTP/1.1"); got != http.StatusForbidden {
		t.Errorf("empty segment: status = %d, want 403", got)
	}
	if len(seen) != 0 {
		t.Fatalf("upstream received %q", seen)
	}

	// A host in the request line is replaced by the CONNECT target.
	if got := tunnelRequest(t, gatewayAddr, authority, "GET https://elsewhere.test/api/v1/pods/ HTTP/1.1"); got != http.StatusOK {
		t.Errorf("absolute form: status = %d, want 200", got)
	}
	if len(seen) != 1 || seen[0] != "/api/v1/pods/" {
		t.Errorf("upstream received %q, want /api/v1/pods/", seen)
	}
}
