package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

func testKey(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
}

func TestSignAppJWT(t *testing.T) {
	key, keyPEM := testKey(t)
	now := time.Now()
	signed, err := SignAppJWT("42", keyPEM, now)
	if err != nil {
		t.Fatal(err)
	}
	var claims jwt.RegisteredClaims
	if _, err = jwt.ParseWithClaims(signed, &claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }); err != nil {
		t.Fatal(err)
	}
	if claims.Issuer != "42" || claims.IssuedAt.Unix() != now.Add(-appJWTSkew).Unix() || claims.ExpiresAt.Unix() != now.Add(appJWTTTL).Unix() {
		t.Errorf("claims = %+v", claims)
	}
	if _, err = SignAppJWT("42", []byte("not a key"), now); err == nil {
		t.Error("a value that is not a key was signed with")
	}
}

// bodyMarker stands for a credential in an answer body.
const bodyMarker = "MARKER-answer-secret"

func TestConvertManifest(t *testing.T) {
	var path string
	status := http.StatusCreated
	body := `{"id":7,"slug":"keelgate-acme","owner":{"login":"acme","type":"Organization"},"client_id":"Iv1.x","client_secret":"cs","webhook_secret":"ws","pem":"key"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.Method + " " + r.URL.EscapedPath()
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	defer server.Close()
	client := NewClient(server.URL, logging.NewLoggerWithOutput(io.Discard))

	got, err := client.ConvertManifest(context.Background(), "v1_abc-DEF")
	if err != nil {
		t.Fatal(err)
	}
	if path != "POST /app-manifests/v1_abc-DEF/conversions" || got.ID != 7 || got.PEM != "key" || got.Owner.Login != "acme" {
		t.Errorf("path %q, got id %d owner %q", path, got.ID, got.Owner.Login)
	}
	if printed := fmt.Sprintf("%v %+v %#v", got, got, got); strings.Contains(printed, "cs") {
		t.Errorf("printed = %s", printed)
	}

	for _, code := range []string{"", "a/b", "../app", "a b", "a?b=1", strings.Repeat("a", 201)} {
		path = ""
		if _, err = client.ConvertManifest(context.Background(), code); !errors.Is(err, ErrManifestCode) || path != "" {
			t.Errorf("code %q: err %v, called %q", code, err, path)
		}
	}

	body = `{"message":"` + bodyMarker + `"}`
	for code, want := range map[int]error{404: ErrManifestCode, 422: ErrManifestCode, 500: ErrUnavailable, 200: ErrManifestCode} {
		status = code
		_, err = client.ConvertManifest(context.Background(), "secretcode123")
		if !errors.Is(err, want) || strings.Contains(err.Error(), bodyMarker) || strings.Contains(err.Error(), "secretcode123") {
			t.Errorf("status %d: err = %v, want %v without the body or the code", code, err, want)
		}
	}
	server.Close()
	_, err = client.ConvertManifest(context.Background(), "secretcode123")
	if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "secretcode123") {
		t.Errorf("unreachable: err = %v", err)
	}
}

func TestAppReads(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer jwt" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		switch {
		case status != http.StatusOK:
			_, _ = io.WriteString(w, bodyMarker)
		case r.URL.Path == "/app":
			_, _ = io.WriteString(w, `{"id":7,"slug":"s","owner":{"login":"acme"}}`)
		case r.URL.Path == "/app/installations" && r.URL.Query().Get("per_page") == "30":
			_, _ = io.WriteString(w, `[{"id":9,"app_id":7,"account":{"login":"Acme"},"suspended_at":null}]`)
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}))
	defer server.Close()
	client := NewClient(server.URL, logging.NewLoggerWithOutput(io.Discard))

	app, err := client.GetApp(context.Background(), "jwt")
	if err != nil || app.ID != 7 {
		t.Fatalf("GetApp = %+v, %v", app, err)
	}
	list, err := client.ListAppInstallations(context.Background(), "jwt")
	if err != nil || len(list) != 1 || list[0].ID != 9 || list[0].AppID != 7 || list[0].SuspendedAt != nil {
		t.Fatalf("installations = %+v, %v", list, err)
	}
	for code, want := range map[int]error{401: ErrUnauthorized, 502: ErrUnavailable, 404: ErrUnexpectedStatus} {
		status = code
		_, err = client.GetApp(context.Background(), "jwt")
		if !errors.Is(err, want) || strings.Contains(err.Error(), bodyMarker) {
			t.Errorf("status %d: err = %v", code, err)
		}
	}
}
