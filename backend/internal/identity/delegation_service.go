package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// Delegation issuer.
//
// The identity service persists a delegation ISSUANCE record, never a signed
// token: retrieval re-signs a fresh JWT from the live record, so the JTI stays
// stable across re-signs (it identifies the delegation for revocation) while
// exp is always fresh. A tombstoned issuance yields nothing on retrieval —
// fail closed.

// defaultDelegationTokenTTL applies when the config value is absent or invalid.
const defaultDelegationTokenTTL = time.Hour

// delegationActClaim is the RFC 8693 nested actor claim: the agent acting on
// the delegator's behalf.
type delegationActClaim struct {
	Sub string `json:"sub"`
}

// delegationTokenClaims is the signed shape of a delegation token. It carries
// NO scope claim, ever: keelgate tokens identify; authority lives in grants and
// is evaluated live (ADR Decision 3). The consumer half is
// policy.ParseDelegationToken in internal/platform/policy/delegation.go.
type delegationTokenClaims struct {
	jwt.RegisteredClaims
	Act                    delegationActClaim `json:"act"`
	RunID                  string             `json:"run_id"`
	DelegatorPrincipalType string             `json:"delegator_principal_type"`
	TenantID               string             `json:"tenant_id"`
}

// delegationTokenTTL returns the configured delegation token lifetime.
func (s *Service) delegationTokenTTL() time.Duration {
	if s.cfg.Token.DelegationTokenTTLMinutes > 0 {
		return time.Duration(s.cfg.Token.DelegationTokenTTLMinutes) * time.Minute
	}
	return defaultDelegationTokenTTL
}

// MintDelegation creates and persists a delegation issuance for a run.
//
// Only HUMAN and PAT principals may delegate (PATs count as the person); AGENT,
// SERVICE, and SYSTEM callers are refused with ErrDelegationPrincipalType,
// which structurally blocks a delegated run from starting another delegated
// agent. Tenant and delegator identity come exclusively from the caller's
// verified claims. The response is the record — the token never leaves the
// identity service at mint time.
func (s *Service) MintDelegation(ctx context.Context, claims *PlatformClaims, req CreateDelegationRequest) (*DelegationIssuance, error) {
	ctx, span := s.tracer.Start(observability.WithRun(ctx, req.RunID), "identity.MintDelegation",
		trace.WithAttributes(
			observability.PrincipalTypeKey.String(string(claims.Keelgate.PrincipalType)),
		),
	)
	defer span.End()

	// An AGENT can never mint or courier a delegation, with or without a
	// subject token — this structurally blocks a delegated run from starting
	// another delegated agent.
	if claims.Keelgate.PrincipalType == token.PrincipalTypeAgent {
		observability.RecordFailure(span, ErrDelegationPrincipalType, ErrDelegationPrincipalType)
		return nil, ErrDelegationPrincipalType
	}

	// Resolve the DELEGATOR. Directly authenticated HUMAN/PAT callers delegate
	// as themselves. A platform service brokering a run start (keelgate-agents)
	// authenticates with its own token and carries the runner's token as the
	// RFC 8693 subject_token in the body; the delegator is derived from that
	// token after full verification (signature, expiry, JTI blocklist).
	// Possession of a person's valid platform token already confers that
	// person's full authority, so accepting it here delegates nothing the
	// bearer could not do — escalation stays structurally impossible.
	delegator := claims
	if req.SubjectToken != "" {
		subject, err := s.parseToken(req.SubjectToken)
		if err != nil {
			observability.RecordFailure(span, err, ErrDelegationSubjectToken)
			return nil, ErrDelegationSubjectToken
		}
		// A blocklist backend error fails open, as every other blocklist lookup
		// does, so a Redis outage does not stop delegated runs from starting.
		blocked, blErr := s.blocklist.IsBlocked(ctx, subject.ID)
		if blErr != nil {
			span.RecordError(blErr)
			s.logger.Error(ctx, "subject token blocklist check failed, minting anyway",
				logging.Field{Key: "jti", Value: subject.ID},
				logging.Field{Key: "error", Value: blErr.Error()})
		}
		if blocked {
			observability.RecordFailure(span, ErrDelegationSubjectToken, ErrDelegationSubjectToken)
			return nil, ErrDelegationSubjectToken
		}
		delegator = subject
	}

	switch delegator.Keelgate.PrincipalType {
	case token.PrincipalTypeHuman, token.PrincipalTypePAT:
		// The person, directly or via a PAT acting as the person.
	default:
		observability.RecordFailure(span, ErrDelegationPrincipalType, ErrDelegationPrincipalType)
		return nil, ErrDelegationPrincipalType
	}

	// The DELEGATOR is always the person, never the credential. A PAT's
	// platform claims carry the issuing user's OIDC subject as sub, so the
	// issuance (and every token re-signed from it) records the person:
	// delegator_principal_id = the user's subject, delegator_principal_type =
	// HUMAN. Without this normalisation the rego delegator-grant lookup — which
	// keys HUMAN grants by sub — could never match a PAT-minted delegation
	// (PATs count as the person). PAT lineage is preserved separately in DelegatorPATID for
	// audit and revocation.
	issuance := &DelegationIssuance{
		JTI:                    uuid.NewString(),
		RunID:                  req.RunID,
		TenantID:               delegator.Keelgate.TenantID,
		DelegatorPrincipalID:   delegator.Subject,
		DelegatorPrincipalType: token.PrincipalTypeHuman,
		AgentPrincipalID:       req.AgentPrincipalID,
		CreatedAt:              time.Now().UTC(),
	}
	// PAT lineage: record which PAT minted the delegation so revoking the PAT
	// can tombstone its issuances.
	if delegator.Keelgate.PrincipalType == token.PrincipalTypePAT && delegator.Keelgate.PatID != "" {
		patID := delegator.Keelgate.PatID
		issuance.DelegatorPATID = &patID
	}

	if err := s.delegations.CreateIssuance(ctx, issuance); err != nil {
		if errors.Is(err, ErrDelegationRunActive) {
			observability.RecordFailure(span, err, ErrDelegationRunActive)
			return nil, ErrDelegationRunActive
		}
		observability.RecordFailure(span, err, errSpanDelegationIssuancePersistenceFailed)
		return nil, fmt.Errorf("persist delegation issuance: %w", err)
	}

	span.SetAttributes(observability.TokenJTIKey.String(issuance.JTI))
	span.SetStatus(codes.Ok, "delegation issuance created")
	return issuance, nil
}

// RevokeDelegation tombstones a delegation issuance and blocklists its JTI so
// already-released tokens are rejected at enforcement before they expire.
//
// Allowed callers: the delegator themselves (sub match within the same tenant)
// a SERVICE principal of that tenant, or a SYSTEM principal: keelgate-agents
// revokes on terminal run state (transport phase). Everyone else gets ErrDelegationRevokeForbidden.
// Revocation is idempotent: revoking an already-tombstoned issuance re-asserts
// the JTI blocklist entry and succeeds.
func (s *Service) RevokeDelegation(ctx context.Context, claims *PlatformClaims, jti string) error {
	ctx, span := s.tracer.Start(ctx, "identity.RevokeDelegation",
		trace.WithAttributes(
			observability.TokenJTIKey.String(jti),
			observability.PrincipalTypeKey.String(string(claims.Keelgate.PrincipalType)),
		),
	)
	defer span.End()

	issuance, err := s.delegations.GetByJTI(ctx, jti)
	if err != nil {
		if errors.Is(err, ErrDelegationNotFound) {
			observability.RecordFailure(span, err, ErrDelegationNotFound)
			return ErrDelegationNotFound
		}
		observability.RecordFailure(span, err, errSpanDelegationIssuanceLookupFailed)
		return fmt.Errorf("get delegation issuance: %w", err)
	}

	switch claims.Keelgate.PrincipalType {
	case token.PrincipalTypeSystem:
		// Platform components (keelgate-agents on terminal run state).
	case token.PrincipalTypeService:
		// A service principal belongs to one tenant.
		if claims.Keelgate.TenantID != issuance.TenantID {
			observability.RecordFailure(span, ErrDelegationRevokeForbidden, ErrDelegationRevokeForbidden)
			return ErrDelegationRevokeForbidden
		}
	case token.PrincipalTypeHuman, token.PrincipalTypePAT:
		if claims.Subject != issuance.DelegatorPrincipalID || claims.Keelgate.TenantID != issuance.TenantID {
			observability.RecordFailure(span, ErrDelegationRevokeForbidden, ErrDelegationRevokeForbidden)
			return ErrDelegationRevokeForbidden
		}
	default:
		observability.RecordFailure(span, ErrDelegationRevokeForbidden, ErrDelegationRevokeForbidden)
		return ErrDelegationRevokeForbidden
	}

	if issuance.RevokedAt == nil {
		if err := s.delegations.Revoke(ctx, jti, time.Now().UTC()); err != nil && !errors.Is(err, ErrDelegationNotFound) {
			// ErrDelegationNotFound here means a concurrent revocation won —
			// the tombstone exists, which is the desired end state.
			observability.RecordFailure(span, err, errSpanDelegationIssuanceTombstoneFailed)
			return fmt.Errorf("tombstone delegation issuance: %w", err)
		}
	}

	// Blocklist the JTI for the delegation token TTL — the maximum remaining
	// lifetime of any re-signed token carrying it. The tombstone stops new
	// re-signs; the blocklist kills tokens already released.
	if err := s.blocklist.BlockJTI(ctx, jti, s.delegationTokenTTL()); err != nil {
		observability.RecordFailure(span, err, errSpanJtiBlocklistOperationFailed)
		return fmt.Errorf("blocklist delegation jti: %w", err)
	}

	span.SetStatus(codes.Ok, "delegation revoked")
	return nil
}

// DelegationTokenForRun releases a freshly re-signed delegation token for a
// run to the egress gateway, on behalf of the runtime instance it names.
//
// Authentication is identical to POST /identity/exchange/instance: the
// instance comes from the extractor, and the token is released only when that
// instance resolves to the SAME agent principal the issuance names as act.sub.
// A sandbox instance is bound to one run and is refused another run's token.
// A shared agent instance serves many runs, so any of its runs qualifies. No
// active issuance → ErrDelegationNotFound, which the caller treats as
// "autonomous, none".
func (s *Service) DelegationTokenForRun(ctx context.Context, r *http.Request, runID string) (*DelegationTokenResponse, error) {
	ctx, span := s.tracer.Start(ctx, "identity.DelegationTokenForRun")
	defer span.End()

	principal, err := s.extractor.Extract(r)
	if err != nil {
		observability.RecordFailure(span, err, errSpanPrincipalExtractionFailed)
		return nil, fmt.Errorf("extract principal: %w", err)
	}
	span.SetAttributes(observability.PrincipalIDKey.String(principal.ID))

	issuance, err := s.delegations.GetActiveByRunID(ctx, runID)
	if err != nil {
		if errors.Is(err, ErrDelegationNotFound) {
			span.SetStatus(codes.Ok, "no active delegation for run")
			return nil, ErrDelegationNotFound
		}
		observability.RecordFailure(span, err, errSpanDelegationIssuanceLookupFailed)
		return nil, fmt.Errorf("get delegation issuance for run: %w", err)
	}

	// Release only to the agent the delegation names. A mismatch is a tamper
	// signal (ADR Monitoring): some other workload asserted this run.
	if principal.ID != issuance.AgentPrincipalID || (principal.Claims[token.ClaimRunID] != "" && principal.Claims[token.ClaimRunID] != runID) {
		observability.RecordFailure(span, ErrDelegationAgentMismatch, ErrDelegationAgentMismatch)
		return nil, ErrDelegationAgentMismatch
	}

	now := time.Now().UTC()
	ttl := s.delegationTokenTTL()
	signed, err := s.signDelegationToken(issuance, now, ttl)
	if err != nil {
		observability.RecordFailure(span, err, errSpanDelegationTokenSigningFailed)
		return nil, fmt.Errorf("sign delegation token: %w", err)
	}

	span.SetAttributes(observability.TokenJTIKey.String(issuance.JTI))
	span.SetStatus(codes.Ok, "delegation token released")
	return &DelegationTokenResponse{
		DelegationToken: signed,
		ExpiresIn:       int(ttl.Seconds()),
		RunID:           issuance.RunID,
	}, nil
}

// ListDelegations returns the caller's active delegation issuances — the
// delegator view. PAT callers list the issuances of the person they act as
// (sub carries the user id for both HUMAN and PAT tokens).
func (s *Service) ListDelegations(ctx context.Context, claims *PlatformClaims) ([]DelegationIssuance, error) {
	issuances, err := s.delegations.ListActiveByDelegator(ctx, claims.Keelgate.TenantID, claims.Subject)
	if err != nil {
		return nil, fmt.Errorf("list delegation issuances: %w", err)
	}
	return issuances, nil
}

// delegationVerifier verifies the delegation tokens this service signs, with its
// own public key. Identity holds the key, so it does not fetch its own JWKS.
func (s *Service) delegationVerifier() *token.Verifier {
	return token.NewStaticVerifier(&s.signingKey.PublicKey, token.DefaultIssuer, s.cfg.Token.Audience)
}

// signDelegationToken signs an RS256 delegation JWT from a live issuance
// record. iss/aud/signing key are identical to platform tokens so the existing
// consumer stack (policy.ParseDelegationToken) verifies it.
// The JTI is the issuance's — STABLE across re-signs — while iat/exp are fresh.
func (s *Service) signDelegationToken(d *DelegationIssuance, now time.Time, ttl time.Duration) (string, error) {
	claims := delegationTokenClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        d.JTI,
			Subject:   d.DelegatorPrincipalID,
			Audience:  jwt.ClaimStrings{s.cfg.Token.Audience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			Issuer:    token.DefaultIssuer,
		},
		Act:                    delegationActClaim{Sub: d.AgentPrincipalID},
		RunID:                  d.RunID,
		DelegatorPrincipalType: string(d.DelegatorPrincipalType),
		TenantID:               d.TenantID,
	}
	t := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	t.Header["kid"] = keyID(&s.signingKey.PublicKey)
	return t.SignedString(s.signingKey)
}
