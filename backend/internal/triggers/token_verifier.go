package triggers

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const minKeyFetchInterval = time.Minute

type tokenRefusal string

func (r tokenRefusal) Error() string { return string(r) }

const (
	refusedNoToken    tokenRefusal = "no signed token"
	refusedExpired    tokenRefusal = "the token has expired"
	refusedAudience   tokenRefusal = "the token is for another audience"
	refusedIssuer     tokenRefusal = "the token is from another issuer"
	refusedCaller     tokenRefusal = "the token is from another caller"
	refusedSignature  tokenRefusal = "the token is not signed with a key of the issuer"
	refusedKeysUnread tokenRefusal = "the keys of the issuer could not be read"
)

type tokenVerifier interface {
	Verify(ctx context.Context, trust integrations.TokenTrust, headers http.Header) error
}

type keySource interface {
	Keys(ctx context.Context, address string) (map[string]*rsa.PublicKey, error)
}

// JWTVerifier checks signed tokens. It owns the cached keys, which every source
// that trusts one address shares, so a process has one.
type JWTVerifier struct {
	keys   keySource
	now    func() time.Time
	logger logging.Logger

	mu        sync.Mutex
	addresses map[string]*addressKeys
}

type addressKeys struct {
	fetching  chan struct{}
	attempted time.Time
	failed    bool

	mu   sync.RWMutex
	byID map[string]*rsa.PublicKey
}

// NewJWTVerifier returns a verifier that reads keys from keys.
func NewJWTVerifier(keys keySource, logger logging.Logger) *JWTVerifier {
	return &JWTVerifier{keys: keys, now: time.Now, logger: logger, addresses: map[string]*addressKeys{}}
}

// Verify takes a request whose Authorization header holds a bearer JWT that
// trust's issuer signed with RS256, that has not expired, and whose iss, aud and
// claims are the trusted ones. Any other is refused with a tokenRefusal.
func (v *JWTVerifier) Verify(ctx context.Context, trust integrations.TokenTrust, headers http.Header) error {
	raw, ok := strings.CutPrefix(headers.Get(authorizationHeader), "Bearer ")
	if !ok || raw == "" {
		return refusedNoToken
	}
	signed, err := jose.ParseSignedCompact(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return refusedSignature
	}
	key, err := v.key(ctx, trust.KeysURL, signed.Signatures[0].Header.KeyID)
	if err != nil {
		return err
	}
	payload, err := signed.Verify(key)
	if err != nil {
		return refusedSignature
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return refusedSignature
	}
	return checkClaims(claims, trust, v.now())
}

func checkClaims(claims map[string]any, trust integrations.TokenTrust, now time.Time) error {
	if exp, ok := claims["exp"].(float64); !ok || float64(now.Unix()) >= exp {
		return refusedExpired
	}
	if issuer, _ := claims["iss"].(string); !slices.Contains(trust.Issuers, issuer) {
		return refusedIssuer
	}
	// aud is one audience or a list of them.
	audiences, ok := claims["aud"].([]any)
	if !ok {
		audiences = []any{claims["aud"]}
	}
	if !slices.Contains(audiences, any(trust.Audience)) {
		return refusedAudience
	}
	for name, want := range trust.Claims {
		if !reflect.DeepEqual(claims[name], want) {
			return refusedCaller
		}
	}
	return nil
}

func (v *JWTVerifier) key(ctx context.Context, address, id string) (*rsa.PublicKey, error) {
	if id == "" {
		return nil, refusedSignature
	}
	cache := v.cacheOf(address)
	if key := cache.get(id); key != nil {
		return key, nil
	}
	cache.fetching <- struct{}{}
	defer func() { <-cache.fetching }()
	if key := cache.get(id); key != nil {
		return key, nil
	}
	if now := v.now(); now.Sub(cache.attempted) >= minKeyFetchInterval {
		cache.attempted = now
		v.fetchForEveryWaiter(ctx, address, cache)
		if key := cache.get(id); key != nil {
			return key, nil
		}
	}
	if cache.failed {
		return nil, refusedKeysUnread
	}
	return nil, refusedSignature
}

func (v *JWTVerifier) fetchForEveryWaiter(ctx context.Context, address string, cache *addressKeys) {
	keys, err := v.keys.Keys(context.WithoutCancel(ctx), address)
	cache.failed = err != nil
	if err != nil {
		v.logger.Warn(ctx, "could not read the keys of a token issuer",
			logging.Field{Key: "address", Value: address},
			logging.Field{Key: "error", Value: err.Error()},
		)
		return
	}
	cache.replace(keys)
}

func (v *JWTVerifier) cacheOf(address string) *addressKeys {
	v.mu.Lock()
	defer v.mu.Unlock()
	cache, ok := v.addresses[address]
	if !ok {
		cache = &addressKeys{fetching: make(chan struct{}, 1)}
		v.addresses[address] = cache
	}
	return cache
}

func (c *addressKeys) get(id string) *rsa.PublicKey {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.byID[id]
}

func (c *addressKeys) replace(keys map[string]*rsa.PublicKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byID = keys
}
