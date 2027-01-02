package triggers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/jwks"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	mw "github.com/evoelsewhere/keelgate/backend/internal/platform/middleware"
)

const (
	pushAccount  = "push@my-project.iam.gserviceaccount.com"
	pushAudience = "keelgate-orders"
)

var (
	signingKey = newRSAKey()
	otherKey   = newRSAKey()
)

func newRSAKey() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
}

type keyServer struct {
	mu        sync.Mutex
	published map[string]*rsa.PrivateKey
	down      bool
	hold      chan struct{}
	requests  int
	addresses []string
}

func newKeyServer() *keyServer {
	return &keyServer{published: map[string]*rsa.PrivateKey{"key-1": signingKey}}
}

func (k *keyServer) RoundTrip(r *http.Request) (*http.Response, error) {
	k.mu.Lock()
	k.requests++
	k.addresses = append(k.addresses, r.URL.String())
	hold := k.hold
	k.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.down {
		return nil, errors.New("connection refused")
	}
	var set jose.JSONWebKeySet
	for id, key := range k.published {
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: &key.PublicKey, KeyID: id, Use: "sig", Algorithm: "RS256"})
	}
	body, err := json.Marshal(set)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func (k *keyServer) set(change func(k *keyServer)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	change(k)
}

func (k *keyServer) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.requests
}

type tokenHarness struct {
	svc   *Service
	deps  *testDeps
	keys  *keyServer
	clock *fixedClock
}

func newTokenHarness(t *testing.T) *tokenHarness {
	t.Helper()
	svc, deps := newTestService(t)
	h := &tokenHarness{svc: svc, deps: deps, keys: newKeyServer(), clock: &fixedClock{at: time.Unix(1_800_000_000, 0)}}
	verifier := NewJWTVerifier(jwks.NewClientWithTransport(silentLogger(), h.keys), silentLogger())
	verifier.now = h.clock.now
	svc.tokens = verifier
	deps.repo.now = h.clock.now
	return h
}

func (h *tokenHarness) goodClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss": "https://accounts.google.com", "aud": pushAudience, "email": pushAccount, "email_verified": true,
		"exp": h.clock.now().Add(time.Hour).Unix(),
	}
}

func signToken(t *testing.T, method jwt.SigningMethod, key any, keyID string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	if keyID != "" {
		token.Header["kid"] = keyID
	}
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return signed
}

func (h *tokenHarness) token(t *testing.T, change func(jwt.MapClaims)) string {
	t.Helper()
	claims := h.goodClaims()
	if change != nil {
		change(claims)
	}
	return signToken(t, jwt.SigningMethodRS256, signingKey, "key-1", claims)
}

func bearer(token string) http.Header { return http.Header{"Authorization": {"Bearer " + token}} }

func googleConfig(location map[string]any) map[string]any {
	return map[string]any{
		"verification": map[string]any{"method": "google_id_token", "audience": pushAudience, "service_account": pushAccount},
		"event_id":     location,
	}
}

var byMessageID = map[string]any{"path": "message.messageId"}

func createTokenSource(t *testing.T, h *tokenHarness, provider, name string, config map[string]any) *SourceResponse {
	t.Helper()
	src, err := h.deps.sources.CreateSource(context.Background(), testTenant, CreateSourceRequest{Name: name, Provider: provider, Config: config})
	if err != nil {
		t.Fatalf("CreateSource(%s): %v", provider, err)
	}
	return src
}

func pushBody(messageID, title string) []byte {
	return fmt.Appendf(nil, `{"message":{"messageId":%q},"alert":{"status":"firing","key":"k","title":%q}}`, messageID, title)
}

var tokenProviders = []struct{ provider, eventType string }{
	{ProviderGeneric, genericEventTypeDefault},
	{ProviderAlert, eventAlertFiring},
}

func TestGoogleIDToken_CreateMakesNoSecret(t *testing.T) {
	h := newTokenHarness(t)
	for _, p := range tokenProviders {
		src := createTokenSource(t, h, p.provider, p.provider+"-push", googleConfig(byMessageID))
		if src.Secret != "" || src.SigningSecretSet {
			t.Errorf("%s: secret returned %t, signing_secret_set %t, want neither", p.provider, src.Secret != "", src.SigningSecretSet)
		}
		stored, err := h.deps.repo.GetSourceByID(context.Background(), src.ID)
		if err != nil || stored.SecretCiphertext != "" {
			t.Errorf("%s: stored secret %q, %v; want none", p.provider, stored.SecretCiphertext, err)
		}
	}
}

func TestGoogleIDToken_CreateRefusals(t *testing.T) {
	h := newTokenHarness(t)
	with := func(key string, value any) map[string]any {
		config := googleConfig(byMessageID)
		verification := maps.Clone(config["verification"].(map[string]any))
		if value == nil {
			delete(verification, key)
		} else {
			verification[key] = value
		}
		config["verification"] = verification
		return config
	}
	noEventID := googleConfig(byMessageID)
	delete(noEventID, "event_id")
	for name, tc := range map[string]struct {
		config map[string]any
		secret string
		names  string
	}{
		"no audience":        {with("audience", nil), "", "config.verification.audience"},
		"blank audience":     {with("audience", "  "), "", "config.verification.audience"},
		"no service account": {with("service_account", nil), "", "config.verification.service_account"},
		"a person":           {with("service_account", "someone@example.com"), "", "config.verification.service_account"},
		"no event id":        {noEventID, "", "config.event_id"},
		"a signing secret":   {googleConfig(byMessageID), "s3cret", "signing_secret"},
		"header":             {with("header", "X-Token"), "", "config.verification.header"},
		"prefix":             {with("prefix", "Bearer "), "", "config.verification.prefix"},
		"encoding":           {with("encoding", "hex"), "", "config.verification.encoding"},
		"username":           {with("username", "u"), "", "config.verification.username"},
		"timestamp":          {with("timestamp", signedTimestamp("X-T", "{timestamp}{body}")), "", "config.verification.timestamp"},
		"issuer":             {with("issuer", "https://issuer.example.com"), "", `"issuer"`},
	} {
		for _, p := range tokenProviders {
			_, err := h.deps.sources.CreateSource(context.Background(), testTenant, CreateSourceRequest{
				Name: "push", Provider: p.provider, Config: tc.config, SigningSecret: tc.secret,
			})
			if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), tc.names) {
				t.Errorf("%s, %s: err = %v, want a validation error that names %s", p.provider, name, err, tc.names)
			}
		}
	}
}

func TestGenericVerification_SecretMethodsRefuseTokenKeys(t *testing.T) {
	for _, verification := range []map[string]any{
		{"method": genericBearer},
		{"method": genericBasic, "username": "u"},
		{"method": genericHMACSHA256, "header": "X-Signature"},
		{"method": genericStandardWebhooks},
	} {
		for _, key := range []string{"audience", "service_account"} {
			with := maps.Clone(verification)
			with[key] = pushAccount
			err := (&genericAdapter{}).ValidateConfig(map[string]any{"verification": with})
			if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "config.verification."+key) {
				t.Errorf("%s with %s: err = %v, want it refused by name", verification["method"], key, err)
			}
		}
	}
}

func TestIngest_GoogleIDToken_RepeatsGoByTheEventID(t *testing.T) {
	for _, p := range tokenProviders {
		for _, location := range []string{"field", "header"} {
			t.Run(p.provider+" "+location, func(t *testing.T) {
				h := newTokenHarness(t)
				config := googleConfig(byMessageID)
				if location == "header" {
					config = googleConfig(map[string]any{"header": "X-Event-Id"})
				}
				src := createTokenSource(t, h, p.provider, "push", config)
				genericTrigger(t, h.deps, src.ID, "on-push", p.eventType)
				send := func(id, title string, change func(jwt.MapClaims)) IngestOutcome {
					t.Helper()
					headers := bearer(h.token(t, change))
					body := pushBody(id, title)
					if location == "header" {
						headers.Set("X-Event-Id", id)
						body = pushBody("fixed", title)
					}
					out, err := h.svc.Ingest(t.Context(), src.ID, headers, body)
					if err != nil {
						t.Fatalf("Ingest(%s): %v", id, err)
					}
					drainPending(t, h.svc, h.deps.repo)
					return out.Outcome
				}
				expect := func(step string, got, want IngestOutcome, runs int) {
					t.Helper()
					if got != want || h.deps.agents.callCount() != runs {
						t.Errorf("%s: outcome %v with %d runs, want %v with %d", step, got, h.deps.agents.callCount(), want, runs)
					}
				}

				expect("first", send("m1", "Disk full", nil), IngestAccepted, 1)
				h.clock.advance(25 * time.Hour)
				expect("the same again", send("m1", "Disk full", nil), IngestDuplicate, 1)
				expect("the same body under another id", send("m2", "Disk full", nil), IngestAccepted, 2)
				expect("the same id with another body", send("m1", "Disk empty", nil), IngestDuplicate, 2)
				expect("an issuer without its scheme", send("m3", "Disk full", func(c jwt.MapClaims) {
					c["iss"] = "accounts.google.com"
				}), IngestAccepted, 3)
				expect("an audience in a list", send("m4", "Disk full", func(c jwt.MapClaims) {
					c["aud"] = []string{"another", pushAudience}
				}), IngestAccepted, 4)
			})
		}
	}
}

func ingestStatus(t *testing.T, c *Controller, sourceID string, headers http.Header, body []byte) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/"+sourceID, bytes.NewReader(body))
	req.SetPathValue("sourceID", sourceID)
	maps.Copy(req.Header, headers)
	w := httptest.NewRecorder()
	c.handleIngest(w, req)
	return w.Code
}

func TestIngest_GoogleIDToken_Refusals(t *testing.T) {
	set := func(claim string, value any) func(jwt.MapClaims) {
		return func(c jwt.MapClaims) { c[claim] = value }
	}
	drop := func(claim string) func(jwt.MapClaims) {
		return func(c jwt.MapClaims) { delete(c, claim) }
	}
	claims := func(change func(jwt.MapClaims)) func(*testing.T, *tokenHarness) http.Header {
		return func(t *testing.T, h *tokenHarness) http.Header { return bearer(h.token(t, change)) }
	}
	signed := func(method jwt.SigningMethod, key any, keyID string) func(*testing.T, *tokenHarness) http.Header {
		return func(t *testing.T, h *tokenHarness) http.Header {
			return bearer(signToken(t, method, key, keyID, h.goodClaims()))
		}
	}
	cases := map[string]struct {
		headers func(*testing.T, *tokenHarness) http.Header
		reason  string
		down    bool
	}{
		"no bearer token":        {headers: func(*testing.T, *tokenHarness) http.Header { return http.Header{} }, reason: "no signed token"},
		"basic auth":             {headers: func(*testing.T, *tokenHarness) http.Header { return http.Header{"Authorization": {"Basic dTpw"}} }, reason: "no signed token"},
		"exp passed":             {headers: claims(set("exp", time.Unix(1_800_000_000, 0).Unix())), reason: "the token has expired"},
		"exp missing":            {headers: claims(drop("exp")), reason: "the token has expired"},
		"wrong aud":              {headers: claims(set("aud", "another")), reason: "the token is for another audience"},
		"wrong iss":              {headers: claims(set("iss", "https://issuer.example.com")), reason: "the token is from another issuer"},
		"wrong email":            {headers: claims(set("email", "other@my-project.iam.gserviceaccount.com")), reason: "the token is from another caller"},
		"email missing":          {headers: claims(drop("email")), reason: "the token is from another caller"},
		"email not verified":     {headers: claims(set("email_verified", false)), reason: "the token is from another caller"},
		"email_verified missing": {headers: claims(drop("email_verified")), reason: "the token is from another caller"},
		"email_verified as text": {headers: claims(set("email_verified", "true")), reason: "the token is from another caller"},
		"not a JWT":              {headers: func(*testing.T, *tokenHarness) http.Header { return bearer("not-a-token") }, reason: "the token is not signed with a key of the issuer"},
		"alg none":               {headers: signed(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "key-1"), reason: "the token is not signed with a key of the issuer"},
		"alg HS256":              {headers: signed(jwt.SigningMethodHS256, []byte(strings.Repeat("k", 32)), "key-1"), reason: "the token is not signed with a key of the issuer"},
		"unknown key id":         {headers: signed(jwt.SigningMethodRS256, signingKey, "key-9"), reason: "the token is not signed with a key of the issuer"},
		"no key id":              {headers: signed(jwt.SigningMethodRS256, signingKey, ""), reason: "the token is not signed with a key of the issuer"},
		"bad signature":          {headers: signed(jwt.SigningMethodRS256, otherKey, "key-1"), reason: "the token is not signed with a key of the issuer"},
		"after a failed fetch":   {headers: signed(jwt.SigningMethodRS256, signingKey, "key-1"), reason: "the keys of the issuer could not be read", down: true},
	}
	for name, tc := range cases {
		for _, p := range tokenProviders {
			t.Run(p.provider+" "+name, func(t *testing.T) {
				h := newTokenHarness(t)
				h.keys.set(func(k *keyServer) { k.down = tc.down })
				src := createTokenSource(t, h, p.provider, "push", googleConfig(byMessageID))
				genericTrigger(t, h.deps, src.ID, "on-push", p.eventType)
				passthrough := mw.NewMiddleware(func(next http.Handler) http.Handler { return next })
				c := NewController(h.svc, h.deps.sources, h.deps.triggers, passthrough, nil, nil, "/api/v1", silentLogger())

				if code := ingestStatus(t, c, src.ID, tc.headers(t, h), pushBody("m1", "Disk full")); code != http.StatusNotFound {
					t.Errorf("status = %d, want 404", code)
				}
				drainPending(t, h.svc, h.deps.repo)
				if n := len(h.deps.repo.allDeliveries()); n != 0 {
					t.Errorf("deliveries stored = %d, want 0", n)
				}
				if n := h.deps.agents.callCount(); n != 0 {
					t.Errorf("runs started = %d, want 0", n)
				}
				stored, err := h.deps.repo.GetSourceByID(context.Background(), src.ID)
				if err != nil {
					t.Fatal(err)
				}
				if stored.LastRejectionReason != tc.reason || stored.RejectionCount != 1 {
					t.Errorf("rejections %d, reason %q; want 1, %q", stored.RejectionCount, stored.LastRejectionReason, tc.reason)
				}
			})
		}
	}
}

func googleTrust(t *testing.T) integrations.TokenTrust {
	t.Helper()
	a, err := (&genericAdapter{}).ForSource(googleConfig(byMessageID))
	if err != nil {
		t.Fatal(err)
	}
	trust, ok := tokenTrustOf(a)
	if !ok {
		t.Fatal("no trust")
	}
	return trust
}

func TestGoogleIDToken_TrustIsGoogles(t *testing.T) {
	trust := googleTrust(t)
	if trust.KeysURL != "https://www.googleapis.com/oauth2/v3/certs" {
		t.Errorf("keys address = %s", trust.KeysURL)
	}
	if want := []string{"https://accounts.google.com", "accounts.google.com"}; !slices.Equal(trust.Issuers, want) {
		t.Errorf("issuers = %v, want %v", trust.Issuers, want)
	}
}

func TestJWTVerifier_CachedKeysOutliveTheAddress(t *testing.T) {
	h := newTokenHarness(t)
	trust := googleTrust(t)
	verify := func(keyID string) error {
		return h.svc.tokens.Verify(t.Context(), trust, bearer(signToken(t, jwt.SigningMethodRS256, signingKey, keyID, h.goodClaims())))
	}
	if err := verify("key-1"); err != nil {
		t.Fatalf("while the address answers: %v", err)
	}
	h.keys.set(func(k *keyServer) { k.down = true })
	h.clock.advance(2 * time.Minute)
	if err := verify("key-9"); !errors.Is(err, refusedKeysUnread) {
		t.Errorf("unknown key while the address is down = %v, want %v", err, refusedKeysUnread)
	}
	if err := verify("key-1"); err != nil {
		t.Errorf("cached key while the address is down = %v, want accepted", err)
	}
}

func TestJWTVerifier_NoCachedKeyRefusesAll(t *testing.T) {
	h := newTokenHarness(t)
	h.keys.set(func(k *keyServer) { k.down = true })
	for range 3 {
		if err := h.svc.tokens.Verify(t.Context(), googleTrust(t), bearer(h.token(t, nil))); !errors.Is(err, refusedKeysUnread) {
			t.Errorf("err = %v, want %v", err, refusedKeysUnread)
		}
	}
	if n := h.keys.count(); n != 1 {
		t.Errorf("fetches = %d, want 1: a failed one counts", n)
	}
}

func TestIngest_GoogleIDToken_UnknownKeysFetchOnceAMinute(t *testing.T) {
	h := newTokenHarness(t)
	var sources []*SourceResponse
	for _, p := range tokenProviders {
		sources = append(sources, createTokenSource(t, h, p.provider, p.provider+"-push", googleConfig(byMessageID)))
	}
	send := func(src *SourceResponse, keyID string, key *rsa.PrivateKey) error {
		_, err := h.svc.Ingest(t.Context(), src.ID, bearer(signToken(t, jwt.SigningMethodRS256, key, keyID, h.goodClaims())), pushBody("m-"+keyID, "t"))
		return err
	}
	for i := range 20 {
		if err := send(sources[i%2], fmt.Sprintf("guess-%d", i), signingKey); !errors.Is(err, ErrSignatureInvalid) {
			t.Fatalf("unknown key id = %v", err)
		}
	}
	if n := h.keys.count(); n != 1 {
		t.Fatalf("fetches = %d, want 1", n)
	}

	h.keys.set(func(k *keyServer) { k.published["key-2"] = otherKey })
	h.clock.advance(59 * time.Second)
	if err := send(sources[0], "key-2", otherKey); !errors.Is(err, ErrSignatureInvalid) {
		t.Errorf("a new key within the minute = %v, want refused", err)
	}
	h.clock.advance(time.Second)
	if err := send(sources[0], "key-2", otherKey); err != nil {
		t.Errorf("a new key after the minute = %v, want accepted", err)
	}
	if n := h.keys.count(); n != 2 {
		t.Errorf("fetches = %d, want 2", n)
	}
	for _, address := range h.keys.addresses {
		if address != googleKeysURL {
			t.Errorf("fetched %s, want %s", address, googleKeysURL)
		}
	}
}

func TestJWTVerifier_DeliveriesDuringAFetchWaitForIt(t *testing.T) {
	trust := googleTrust(t)
	synctest.Test(t, func(t *testing.T) {
		keys := newKeyServer()
		keys.hold = make(chan struct{})
		verifier := NewJWTVerifier(jwks.NewClientWithTransport(silentLogger(), keys), silentLogger())
		claims := jwt.MapClaims{
			"iss": "https://accounts.google.com", "aud": pushAudience, "email": pushAccount, "email_verified": true,
			"exp": time.Now().Add(time.Hour).Unix(),
		}
		headers := bearer(signToken(t, jwt.SigningMethodRS256, signingKey, "key-1", claims))

		first, hangUp := context.WithCancel(t.Context())
		results := make(chan error, 10)
		go func() { results <- verifier.Verify(first, trust, headers) }()
		synctest.Wait()
		for range 9 {
			go func() { results <- verifier.Verify(t.Context(), trust, headers) }()
		}
		synctest.Wait()
		hangUp()
		close(keys.hold)

		for range 10 {
			if err := <-results; err != nil {
				t.Errorf("a right token during the fetch = %v, want accepted", err)
			}
		}
		if n := keys.count(); n != 1 {
			t.Errorf("fetches = %d, want 1", n)
		}
	})
}

func TestUpdateSource_GoogleIDTokenHasNoSecretToChange(t *testing.T) {
	h := newTokenHarness(t)
	for _, p := range tokenProviders {
		src := createTokenSource(t, h, p.provider, p.provider+"-push", googleConfig(byMessageID))
		for name, req := range map[string]UpdateSourceRequest{
			"rotate":              {RotateSecret: true},
			"a secret":            {SigningSecret: "s3cret"},
			"rotate with a value": {RotateSecret: true, SigningSecret: "s3cret"},
		} {
			_, err := h.deps.sources.UpdateSource(context.Background(), testTenant, src.ID, req)
			if !errors.Is(err, ErrValidation) || !strings.Contains(err.Error(), "signs a token") && !strings.Contains(err.Error(), "signed token") {
				t.Errorf("%s, %s: err = %v, want refused for the signed token", p.provider, name, err)
			}
		}
		enabled := false
		if _, err := h.deps.sources.UpdateSource(context.Background(), testTenant, src.ID, UpdateSourceRequest{Enabled: &enabled}); err != nil {
			t.Errorf("%s: turning it off = %v", p.provider, err)
		}
	}
}

func tokenSourceItem(t *testing.T, config map[string]any, secret string) declarative.Item {
	t.Helper()
	item := genericSourceItem(t, config, secret)
	var spec v1alpha1.TriggerSourceSpec
	if err := json.Unmarshal(item.Spec, &spec); err != nil {
		t.Fatal(err)
	}
	if secret == "" {
		spec.SigningSecretRef, item.Secret = v1alpha1.SecretKeyRef{}, nil
	}
	var err error
	if item.Spec, err = json.Marshal(spec); err != nil {
		t.Fatal(err)
	}
	return item
}

func TestSourceApply_GoogleIDToken(t *testing.T) {
	h := newTokenHarness(t)
	apply := func(config map[string]any, secret string) declarative.Result {
		t.Helper()
		res, err := h.deps.sources.Apply(context.Background(), tokenSourceItem(t, config, secret))
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		return res
	}
	if res := apply(googleConfig(byMessageID), "old-secret"); res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, "signingSecretRef") {
		t.Errorf("with a signingSecretRef = %+v, want refused by name", res)
	}
	if res := apply(byField(bearerVerification, "id"), ""); res.Outcome != declarative.OutcomeInvalid || !strings.Contains(res.Message, "signing_secret is required") {
		t.Errorf("bearer without a secret = %+v, want refused", res)
	}

	first := apply(byField(bearerVerification, "message.messageId"), "old-secret")
	old := http.Header{"Authorization": {"Bearer old-secret"}}
	if _, err := h.svc.Ingest(t.Context(), first.ID, old, pushBody("m1", "t")); err != nil {
		t.Fatalf("the bearer secret before the change: %v", err)
	}
	changed := apply(googleConfig(byMessageID), "")
	if changed.Outcome != declarative.OutcomeProjected || changed.ID != first.ID {
		t.Fatalf("applied without a secret = %+v, want the source projected", changed)
	}
	stored, err := h.deps.repo.GetSourceByID(context.Background(), changed.ID)
	if err != nil || stored.SecretCiphertext != "" {
		t.Errorf("stored secret %q, %v; want none", stored.SecretCiphertext, err)
	}
	if _, err := h.svc.Ingest(t.Context(), changed.ID, old, pushBody("m2", "t")); !errors.Is(err, ErrSignatureInvalid) {
		t.Errorf("the old secret after the change = %v, want refused", err)
	}
	if _, err := h.svc.Ingest(t.Context(), changed.ID, bearer(h.token(t, nil)), pushBody("m2", "t")); err != nil {
		t.Errorf("a token after the change = %v, want accepted", err)
	}
	if again := apply(googleConfig(byMessageID), ""); again.Outcome != declarative.OutcomeProjected {
		t.Errorf("applied again = %+v", again)
	}
}

func TestIngest_GoogleIDToken_TheTokenIsKeptNowhere(t *testing.T) {
	h := newTokenHarness(t)
	var logs bytes.Buffer
	var mu sync.Mutex
	h.svc.logger = logging.NewLoggerWithOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return logs.Write(p)
	}))
	src := createTokenSource(t, h, ProviderGeneric, "push", googleConfig(byMessageID))
	genericTrigger(t, h.deps, src.ID, "on-push", genericEventTypeDefault)

	right := h.token(t, nil)
	wrong := h.token(t, func(c jwt.MapClaims) { c["aud"] = "another" })
	var reasons []string
	for _, token := range []string{wrong, right, right} {
		_, _ = h.svc.Ingest(t.Context(), src.ID, bearer(token), pushBody("m1", "t"))
		stored, err := h.deps.repo.GetSourceByID(context.Background(), src.ID)
		if err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, stored.LastRejectionReason)
	}
	drainPending(t, h.svc, h.deps.repo)

	rows, err := json.Marshal(h.deps.repo.allDeliveries())
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, token := range []string{right, wrong} {
		for _, part := range strings.Split(token, ".") {
			for where, text := range map[string]string{"the log": logs.String(), "a delivery": string(rows), "a reason": strings.Join(reasons, " ")} {
				if strings.Contains(text, part) {
					t.Errorf("%s holds the token", where)
				}
			}
		}
	}
	if len(h.deps.repo.allDeliveries()) != 2 {
		t.Errorf("deliveries = %d, want the accepted one and its repeat", len(h.deps.repo.allDeliveries()))
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
