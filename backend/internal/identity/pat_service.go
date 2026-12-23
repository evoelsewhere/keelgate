package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	policyclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/observability"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/policy"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

// patWriteTimeout bounds a revocation or a scope edit, which outlive the request.
const patWriteTimeout = 15 * time.Second

// CreatePAT issues a new Personal Access Token for the authenticated user.
// The requested scopes are validated against the user's current effective scopes.
// A corresponding policy grant is created as part of PAT issuance, but this is
// not atomic with PAT persistence; if a later step fails, cleanup is best-effort.
// The raw JWT is returned exactly once in CreatePATResponse.Token — prefixed
// with "keelgate_" for visual identification. Only the SHA-256 hash is persisted.
func (s *Service) CreatePAT(ctx context.Context, tenantID, userID string, userClaims *PlatformClaims, req CreatePATRequest) (*CreatePATResponse, error) {
	ctx, span := s.tracer.Start(ctx, "identity.CreatePAT",
		trace.WithAttributes(
			observability.PrincipalIDKey.String(userID),
			observability.PATNameKey.String(req.Name),
		),
	)
	defer span.End()

	if err := requirePerson(span, userClaims); err != nil {
		return nil, err
	}

	if len(req.Scopes) == 0 {
		return nil, ErrPATScopesRequired
	}

	if err := s.validateScopesAgainstUser(ctx, userClaims, req.Scopes); err != nil {
		return nil, err
	}

	ttlDays := req.ExpiresInDays
	if ttlDays == 0 {
		ttlDays = s.cfg.Token.PATDefaultTTLDays
	}

	id := uuid.NewString()
	jti := uuid.NewString()
	now := time.Now().UTC()
	ttl := time.Duration(ttlDays) * 24 * time.Hour
	expiresAt := now.Add(ttl)

	principal := &Principal{
		ID:             userID,
		Type:           token.PrincipalTypePAT,
		TenantID:       tenantID,
		IdentitySource: IdentitySourcePlatform,
	}

	rawJWT, err := s.signToken(principal, jti, "", id, now, ttl)
	if err != nil {
		observability.RecordFailure(span, err, ErrPATSigningFailed)
		return nil, fmt.Errorf("sign PAT: %w", err)
	}

	// Create the policy grant for this PAT. The grant ID is stored on the PAT
	// record so it can be deleted on revocation or scope update.
	//
	// Known limitation: grant creation happens before PAT persistence. If the PAT
	// persist fails and the subsequent grant cleanup also fails, the grant becomes
	// orphaned. This is an acceptable trade-off: an orphaned grant (no matching
	// PAT row) is inert — the PAT JWT was never issued to the caller, so no token
	// exists that could exercise the grant. The policy dashboard may show a stale
	// entry until the next cleanup cycle.
	grantID, err := s.policyClient.CreateGrant(ctx, tenantID, string(token.PrincipalTypePAT), id, req.Scopes, nil, false)
	if err != nil {
		observability.RecordFailure(span, err, errSpanGrantCreationFailed)
		return nil, fmt.Errorf("create PAT grant: %w", err)
	}

	pat := &PAT{
		ID:        id,
		TenantID:  tenantID,
		UserID:    userID,
		Name:      req.Name,
		JTI:       jti,
		Scopes:    req.Scopes,
		GrantID:   &grantID,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	if err := s.pats.CreatePAT(ctx, pat, hashToken(rawJWT)); err != nil {
		// Grant was created but PAT persist failed — attempt cleanup.
		if delErr := s.policyClient.DeleteGrant(ctx, grantID); delErr != nil {
			span.RecordError(delErr)
			s.logger.Error(ctx, "PAT persist failed and grant cleanup failed",
				logging.Field{Key: "pat.id", Value: id},
				logging.Field{Key: "grant_id", Value: grantID},
				logging.Field{Key: "error", Value: delErr.Error()},
			)
		}
		observability.RecordFailure(span, err, ErrPATPersistFailed)
		return nil, fmt.Errorf("persist PAT: %w", err)
	}

	span.SetAttributes(
		observability.PATIDKey.String(id),
		observability.TokenJTIKey.String(jti),
		observability.PATTTLDaysKey.Int64(int64(ttlDays)),
	)
	span.SetStatus(codes.Ok, "PAT created")

	s.logger.Info(ctx, "PAT created",
		logging.Field{Key: "pat.id", Value: id},
		logging.Field{Key: "tenant_id", Value: tenantID},
		logging.Field{Key: "user_id", Value: userID},
	)

	return &CreatePATResponse{
		ID:        id,
		Name:      req.Name,
		Token:     token.PATPrefix + rawJWT,
		Scopes:    req.Scopes,
		ExpiresAt: expiresAt.Format(time.RFC3339),
		CreatedAt: now.Format(time.RFC3339),
	}, nil
}

// ListPATs returns all non-expired PATs for the given user, including revoked ones.
func (s *Service) ListPATs(ctx context.Context, tenantID, userID string) (*ListPATsResponse, error) {
	ctx, span := s.tracer.Start(ctx, "identity.ListPATs",
		trace.WithAttributes(
			observability.PrincipalIDKey.String(userID),
		),
	)
	defer span.End()

	pats, err := s.pats.ListByUser(ctx, tenantID, userID)
	if err != nil {
		observability.RecordFailure(span, err, ErrPATListFailed)
		return nil, fmt.Errorf("list PATs: %w", err)
	}

	summaries := make([]PATSummary, 0, len(pats))
	for _, p := range pats {
		scopes := p.Scopes
		if scopes == nil {
			// Defensive: JSONB DEFAULT '[]' prevents NULL in new rows, but rows
			// created before the migration may have a NULL scopes column.
			scopes = []string{}
		}
		var revokedAt *string
		if p.RevokedAt != nil {
			s := p.RevokedAt.Format(time.RFC3339)
			revokedAt = &s
		}
		summaries = append(summaries, PATSummary{
			ID:        p.ID,
			Name:      p.Name,
			Scopes:    scopes,
			ExpiresAt: p.ExpiresAt.Format(time.RFC3339),
			CreatedAt: p.CreatedAt.Format(time.RFC3339),
			RevokedAt: revokedAt,
		})
	}

	span.SetStatus(codes.Ok, "PATs listed")
	return &ListPATsResponse{Tokens: summaries}, nil
}

// requirePerson refuses a PAT write from anyone but a HUMAN principal. A PAT
// minted by an agent or a service would be a long-lived credential it holds.
func requirePerson(span trace.Span, claims *PlatformClaims) error {
	if claims.Keelgate.PrincipalType != token.PrincipalTypeHuman {
		observability.RecordFailure(span, ErrPATPrincipalType, ErrPATPrincipalType)
		return ErrPATPrincipalType
	}
	return nil
}

// UpdatePATScopes replaces the scope set on an existing PAT.
// The new scopes must be a subset of the calling user's current effective scopes.
// The PAT must belong to the calling user — returns ErrPATNotFound otherwise.
func (s *Service) UpdatePATScopes(ctx context.Context, tenantID, userID, patID string, userClaims *PlatformClaims, req UpdatePATScopesRequest) error {
	ctx, span := s.tracer.Start(ctx, "identity.UpdatePATScopes",
		trace.WithAttributes(
			observability.PrincipalIDKey.String(userID),
			observability.PATIDKey.String(patID),
		),
	)
	defer span.End()

	if err := requirePerson(span, userClaims); err != nil {
		return err
	}

	if len(req.Scopes) == 0 {
		return ErrPATScopesRequired
	}

	pat, err := s.pats.GetByID(ctx, tenantID, userID, patID)
	if err != nil {
		observability.RecordFailure(span, err, ErrPATNotFound)
		return fmt.Errorf("get PAT: %w", err)
	}

	err = s.validateScopesAgainstUser(ctx, userClaims, req.Scopes)
	if err != nil {
		return err
	}

	// A client that leaves must not stop the edit halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patWriteTimeout)
	defer cancel()

	if err := s.replacePATGrant(ctx, pat, req.Scopes); err != nil {
		observability.RecordFailure(span, err, ErrPATUpdateFailed)
		return fmt.Errorf("%w: %w", ErrPATUpdateFailed, err)
	}

	span.SetStatus(codes.Ok, "PAT scopes updated")
	s.logger.Info(ctx, "PAT scopes updated",
		logging.Field{Key: "pat.id", Value: patID},
		logging.Field{Key: "tenant_id", Value: tenantID},
		logging.Field{Key: "user_id", Value: userID},
	)
	return nil
}

// replacePATGrant gives pat one grant of scopes. It deletes the earlier grant
// before it creates the new one, so that a failure leaves the token with less
// access, never with more: none, until the edit is repeated.
func (s *Service) replacePATGrant(ctx context.Context, pat *PAT, scopes []string) error {
	if pat.GrantID != nil {
		if err := s.deletePATGrant(ctx, *pat.GrantID); err != nil {
			return err
		}
	}
	grantID, err := s.policyClient.CreateGrant(ctx, pat.TenantID, string(token.PrincipalTypePAT), pat.ID, scopes, nil, false)
	if err != nil {
		return fmt.Errorf("create PAT grant: %w", err)
	}
	replaced, err := s.pats.UpdateScopes(ctx, pat.TenantID, pat.UserID, pat.ID, scopes, grantID)
	if err != nil {
		if delErr := s.deletePATGrant(ctx, grantID); delErr != nil {
			s.logger.Error(ctx, "PAT scope update failed and new grant cleanup failed",
				logging.Field{Key: "pat.id", Value: pat.ID},
				logging.Field{Key: "error", Value: delErr.Error()},
			)
		}
		return fmt.Errorf("update PAT scopes: %w", err)
	}
	// The row held another grant than the one read above: a second edit stored
	// its own in between.
	if replaced != nil && (pat.GrantID == nil || *replaced != *pat.GrantID) {
		return s.deletePATGrant(ctx, *replaced)
	}
	return nil
}

// deletePATGrant deletes a PAT's grant. One that is gone already counts as deleted.
func (s *Service) deletePATGrant(ctx context.Context, grantID string) error {
	err := s.policyClient.DeleteGrant(ctx, grantID)
	if err != nil && !errors.Is(err, policyclient.ErrGrantNotFound) {
		return fmt.Errorf("delete PAT grant %s: %w", grantID, err)
	}
	return nil
}

// closePAT ends the access of pat: it blocks the token and the delegations it
// minted, and deletes its grant. Each step can be repeated.
func (s *Service) closePAT(ctx context.Context, pat *PAT, now time.Time) error {
	if remaining := pat.ExpiresAt.Sub(now); remaining > 0 {
		if err := s.blocklist.BlockJTI(ctx, pat.JTI, remaining); err != nil {
			return fmt.Errorf("block the token: %w", err)
		}
	}
	// A PAT is the person's credential, so revoking it revokes the delegated
	// authority it spawned (delegated-agent-identity ADR, Decision 3). The
	// blocklist rejects tokens already released, for as long as one can live.
	ttl := s.delegationTokenTTL()
	jtis, err := s.delegations.RevokeByPAT(ctx, pat.ID, now, now.Add(-ttl))
	if err != nil {
		return fmt.Errorf("revoke the delegations: %w", err)
	}
	for _, jti := range jtis {
		if err := s.blocklist.BlockJTI(ctx, jti, ttl); err != nil {
			return fmt.Errorf("block a delegation: %w", err)
		}
	}
	if pat.GrantID == nil {
		return nil
	}
	return s.deletePATGrant(ctx, *pat.GrantID)
}

// RevokePAT revokes a PAT by ID, scoped to the owning user.
// Returns ErrPATNotFound if the PAT does not exist or belongs to a different user.
func (s *Service) RevokePAT(ctx context.Context, tenantID, userID, patID string) error {
	return s.revokePAT(ctx, tenantID, userID, patID, func(ctx context.Context) (*PAT, error) {
		return s.pats.GetByID(ctx, tenantID, userID, patID)
	})
}

// RevokeTenantPAT revokes the PAT of any person of the tenant, for an
// administrator. actorID is the administrator; the event's actor comes from the
// claims in ctx. Returns ErrPATNotFound if the tenant has no such unrevoked PAT.
func (s *Service) RevokeTenantPAT(ctx context.Context, tenantID, actorID, patID string) error {
	return s.revokePAT(ctx, tenantID, actorID, patID, func(ctx context.Context) (*PAT, error) {
		return s.pats.GetInTenant(ctx, tenantID, patID)
	})
}

// revokePAT ends the token's access before it marks the row: any failure is
// ErrPATRevokeFailed and leaves a PAT that can be revoked again.
func (s *Service) revokePAT(ctx context.Context, tenantID, actorID, patID string, read func(context.Context) (*PAT, error)) error {
	// A client that leaves must not stop the revocation halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), patWriteTimeout)
	defer cancel()

	ctx, span := s.tracer.Start(ctx, "identity.RevokePAT",
		trace.WithAttributes(
			observability.PrincipalIDKey.String(actorID),
			observability.PATIDKey.String(patID),
		),
	)
	defer span.End()

	pat, err := read(ctx)
	if errors.Is(err, ErrPATNotFound) {
		observability.RecordFailure(span, err, ErrPATNotFound)
		return fmt.Errorf("get PAT for revocation: %w", err)
	}
	now := time.Now().UTC()
	if err == nil {
		err = s.closePAT(ctx, pat, now)
	}
	if err == nil {
		err = s.pats.Revoke(ctx, tenantID, pat.UserID, patID, now)
	}
	if err != nil {
		observability.RecordFailure(span, err, ErrPATRevokeFailed)
		return fmt.Errorf("%w: %w", ErrPATRevokeFailed, err)
	}

	span.SetStatus(codes.Ok, "PAT revoked")
	s.logger.Info(ctx, "PAT revoked",
		logging.Field{Key: "pat.id", Value: patID},
		logging.Field{Key: "tenant_id", Value: tenantID},
		logging.Field{Key: "user_id", Value: pat.UserID},
		logging.Field{Key: "revoked_by", Value: actorID},
	)
	return nil
}

// validateScopesAgainstUser checks that every requested scope is covered by the
// user's current effective scopes (bundle-consistent, not IdP-consistent).
// Coverage uses the same prefix-match semantics as scope_covers in authz.rego:
// a coarse scope like inference:anthropic:use covers the finer
// inference:anthropic:claude-sonnet-4-6:use, so a PAT can always be scoped
// narrower than the holder's grant without being rejected here.
func (s *Service) validateScopesAgainstUser(ctx context.Context, claims *PlatformClaims, requested []string) error {
	input := policy.ScopesInput{Claims: claims}
	forbidden, err := s.scopesNotHeld(ctx, input, requested)
	if err == nil && len(forbidden) > 0 {
		// The grant of a refused scope may be newer than the copy.
		input.Current = true
		forbidden, err = s.scopesNotHeld(ctx, input, requested)
	}
	if err != nil {
		return err
	}
	if len(forbidden) > 0 {
		return &ErrPATScopesForbiddenError{Scopes: forbidden}
	}
	return nil
}

// scopesNotHeld returns the requested scopes that the caller's effective scopes do not cover.
func (s *Service) scopesNotHeld(ctx context.Context, input policy.ScopesInput, requested []string) ([]string, error) {
	effective, err := s.policyEval.Scopes(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("resolve effective scopes: %w", err)
	}
	var missing []string
	for _, sc := range requested {
		if !policy.AnyScopeCovers(effective, sc) {
			missing = append(missing, sc)
		}
	}
	return missing, nil
}
