package jwks

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-jose/go-jose/v4"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

type answer func(*http.Request) (*http.Response, error)

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) { return a(r) }

func TestKeys(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwk := func(id, use string) string {
		raw, err := json.Marshal(jose.JSONWebKey{Key: &private.PublicKey, KeyID: id, Use: use})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	set := func(keys ...string) string { return `{"keys":[` + strings.Join(keys, ",") + `]}` }

	for _, tc := range []struct {
		name, address string
		status        int
		body          string
		want          []string
	}{
		{"signing keys", "https://issuer.test/certs", 200, set(jwk("a", "sig"), jwk("b", "")), []string{"a", "b"}},
		{"what cannot verify is skipped", "https://issuer.test/certs", 200,
			set(`{"kty":"unknown","kid":"x"}`, jwk("encrypts", "enc"), jwk("", "sig"), `{"kty":"oct","kid":"shared","k":"c2VjcmV0"}`, jwk("a", "sig")), []string{"a"}},
		{"no usable key", "https://issuer.test/certs", 200, set(), nil},
		{"not a key set", "https://issuer.test/certs", 200, `<html>`, nil},
		{"an error answer that holds keys", "https://issuer.test/certs", 500, set(jwk("a", "sig")), nil},
		{"a redirect", "https://issuer.test/certs", 302, set(jwk("a", "sig")), nil},
		{"not https", "http://issuer.test/certs", 200, set(jwk("a", "sig")), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := 0
			client := NewClientWithTransport(logging.NewLoggerWithOutput(io.Discard), answer(func(r *http.Request) (*http.Response, error) {
				asked++
				return &http.Response{
					StatusCode: tc.status,
					Header:     http.Header{"Location": {"https://elsewhere.test/certs"}},
					Body:       io.NopCloser(strings.NewReader(tc.body)),
					Request:    r,
				}, nil
			}))
			keys, err := client.Keys(t.Context(), tc.address)
			if (err == nil) != (tc.want != nil) {
				t.Fatalf("keys = %v, err = %v", keys, err)
			}
			got := make([]string, 0, len(keys))
			for id := range keys {
				got = append(got, id)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("key ids = %v, want %v", got, tc.want)
			}
			if asked > 1 {
				t.Errorf("asked %d times, want no redirect followed", asked)
			}
		})
	}
}
