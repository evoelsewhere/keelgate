package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// ─── Session repository interface ─────────────────────────────────────────────

// SessionRepository defines the PostgreSQL-backed session storage contract.
// It covers the full lifecycle of a platform session: creation, lookup,
// revocation, and expiry-aware queries.
type SessionRepository interface {
	// CreateSession persists a new session record.
	CreateSession(ctx context.Context, s *Session) error

	// StartSession persists the session a sign-in created,
	// with its refresh token when rt is non-nil, and records
	// identity.session.created.v1 in the same transaction.
	StartSession(ctx context.Context, s *Session, rt *RefreshToken) error

	// GetSessionByID retrieves a session by its primary ID.
	GetSessionByID(ctx context.Context, id string) (*Session, error)

	// GetSessionByJTI retrieves a session by its JWT ID claim.
	// Used during refresh and revocation to tie a token back to a session.
	GetSessionByJTI(ctx context.Context, jti string) (*Session, error)

	// RevokeFamily revokes, in one transaction, every session renewed or
	// switched from the same sign-in as the session with this id, and their
	// refresh tokens. It returns those whose access token has not expired at
	// that time, revoked before or not, for the blocklist.
	RevokeFamily(ctx context.Context, sessionID string, at time.Time) ([]EndedSession, error)

	// RenewSession commits a refresh in one transaction: it consumes the used
	// refresh token and inserts the next session and refresh token. A token
	// already consumed is ErrRefreshTokenNotFound and writes nothing. It records
	// no event.
	RenewSession(ctx context.Context, next *Session, nextRefresh, used *RefreshToken, at time.Time) error

	// SwitchSession commits a tenant switch in one transaction: it consumes the
	// replaced refresh token, revokes its session and that session's other
	// refresh tokens, and inserts the next session and refresh token. A replaced
	// token already consumed is ErrRefreshTokenNotFound, a session already
	// revoked is ErrSessionNotFound, and either writes nothing.
	SwitchSession(ctx context.Context, next *Session, nextRefresh *RefreshToken, replaced *RefreshToken, at time.Time) error
}

// EndedSession is a revoked session whose access token may still be in use.
type EndedSession struct {
	JTI       string
	ExpiresAt time.Time
}

// ─── PostgreSQL implementation ────────────────────────────────────────────────

type postgresSessionRepository struct {
	pool *storage.Pool
}

// NewPostgresSessionRepository creates a SessionRepository backed by PostgreSQL.
func NewPostgresSessionRepository(pool *storage.Pool) SessionRepository {
	return &postgresSessionRepository{pool: pool}
}

func (r *postgresSessionRepository) CreateSession(ctx context.Context, s *Session) error {
	return insertSession(ctx, r.pool, s)
}

func (r *postgresSessionRepository) StartSession(ctx context.Context, s *Session, rt *RefreshToken) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := insertSession(ctx, tx, s); err != nil {
			return err
		}
		if rt != nil {
			if err := insertRefreshToken(ctx, tx, rt); err != nil {
				return err
			}
		}
		// A platform component's session belongs to no tenant, and v1 records no tenantless event.
		if s.TenantID == "" {
			return nil
		}
		return events.Publish(actingAs(ctx, s), r.pool, events.Event{
			Type: events.SessionCreated, Tenant: s.TenantID, Subject: "sessions/" + s.ID, Entity: newSessionEntity(s),
		})
	})
}

func (r *postgresSessionRepository) RenewSession(ctx context.Context, next *Session, nextRefresh, used *RefreshToken, at time.Time) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		family, err := lockFamily(ctx, tx, used.SessionID)
		if err != nil {
			return err
		}
		next.FamilyID = family
		if err := revokeRefreshToken(ctx, tx, used.ID, at); err != nil {
			return err
		}
		if err := insertSession(ctx, tx, next); err != nil {
			return err
		}
		return insertRefreshToken(ctx, tx, nextRefresh)
	})
}

func (r *postgresSessionRepository) SwitchSession(ctx context.Context, next *Session, nextRefresh *RefreshToken, replaced *RefreshToken, at time.Time) error {
	return storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		family, err := lockFamily(ctx, tx, replaced.SessionID)
		if err != nil {
			return err
		}
		next.FamilyID = family
		if err := revokeRefreshToken(ctx, tx, replaced.ID, at); err != nil {
			return err
		}
		if err := revokeSession(ctx, tx, replaced.SessionID, at); err != nil {
			return err
		}
		if err := revokeAllForSession(ctx, tx, replaced.SessionID, at); err != nil {
			return err
		}
		if err := insertSession(ctx, tx, next); err != nil {
			return err
		}
		if err := insertRefreshToken(ctx, tx, nextRefresh); err != nil {
			return err
		}
		var from string
		if err := tx.QueryRow(ctx, `SELECT tenant_id FROM identity_sessions WHERE id = $1`, replaced.SessionID).Scan(&from); err != nil {
			return fmt.Errorf("read replaced session tenant: %w", err)
		}
		if err := events.Publish(attributedTo(ctx, next.PrincipalID, next.PrincipalType, from, next.DisplayName), r.pool, events.Event{
			Type: events.TenantSwitched, Tenant: from, Subject: "sessions/" + replaced.SessionID,
			Entity: events.TenantSwitchPayload{SessionID: replaced.SessionID, PrincipalID: next.PrincipalID, Direction: "out"},
		}); err != nil {
			return err
		}
		return events.Publish(actingAs(ctx, next), r.pool, events.Event{
			Type: events.TenantSwitched, Tenant: next.TenantID, Subject: "sessions/" + next.ID,
			Entity: events.TenantSwitchPayload{SessionID: next.ID, PrincipalID: next.PrincipalID, Direction: "in"},
		})
	})
}

func (r *postgresSessionRepository) GetSessionByID(ctx context.Context, id string) (*Session, error) {
	return r.scanSession(ctx, `
		SELECT id, jti, principal_id, principal_type, tenant_id, display_name,
		       identity_source, claims, created_at, expires_at, revoked_at,
		       COALESCE(family_id, '')
		FROM   identity_sessions
		WHERE  id = $1
	`, id)
}

func (r *postgresSessionRepository) GetSessionByJTI(ctx context.Context, jti string) (*Session, error) {
	return r.scanSession(ctx, `
		SELECT id, jti, principal_id, principal_type, tenant_id, display_name,
		       identity_source, claims, created_at, expires_at, revoked_at,
		       COALESCE(family_id, '')
		FROM   identity_sessions
		WHERE  jti = $1
	`, jti)
}

func (r *postgresSessionRepository) RevokeFamily(ctx context.Context, sessionID string, at time.Time) ([]EndedSession, error) {
	var ended []EndedSession
	err := storage.WithTransaction(ctx, r.pool, func(ctx context.Context, tx pgx.Tx) error {
		family, err := lockFamily(ctx, tx, sessionID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE identity_refresh_tokens
			SET    revoked_at = $1
			WHERE  revoked_at IS NULL
			  AND  session_id IN (SELECT id FROM identity_sessions WHERE id = $2 OR family_id = $2)
		`, at, family); err != nil {
			return fmt.Errorf("revoke refresh tokens of the family: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE identity_sessions
			SET    revoked_at = $1
			WHERE  revoked_at IS NULL
			  AND  (id = $2 OR family_id = $2)
		`, at, family); err != nil {
			return fmt.Errorf("revoke the family: %w", err)
		}
		rows, err := tx.Query(ctx, `
			SELECT jti, expires_at
			FROM   identity_sessions
			WHERE  (id = $2 OR family_id = $2)
			  AND  expires_at > $1
		`, at, family)
		if err != nil {
			return fmt.Errorf("list the family: %w", err)
		}
		ended, err = pgx.CollectRows(rows, pgx.RowToStructByPos[EndedSession])
		if err != nil {
			return fmt.Errorf("scan the family: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ended, nil
}

// lockFamily returns the family of a session and holds its lock until the
// transaction ends, so that a renewal cannot add a session while a sign-out
// revokes the family.
func lockFamily(ctx context.Context, tx pgx.Tx, sessionID string) (string, error) {
	var family string
	err := tx.QueryRow(ctx, `SELECT COALESCE(family_id, id) FROM identity_sessions WHERE id = $1`, sessionID).Scan(&family)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSessionNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read session family: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('identity_session_family:' || $1, 0))`, family); err != nil {
		return "", fmt.Errorf("lock session family: %w", err)
	}
	return family, nil
}

// scanSession executes query with a single string argument and hydrates a Session.
func (r *postgresSessionRepository) scanSession(ctx context.Context, query, arg string) (*Session, error) {
	row := r.pool.QueryRow(ctx, query, arg)

	var s Session
	var principalType, identitySource string
	var claimsRaw []byte

	err := row.Scan(
		&s.ID,
		&s.JTI,
		&s.PrincipalID,
		&principalType,
		&s.TenantID,
		&s.DisplayName,
		&identitySource,
		&claimsRaw,
		&s.CreatedAt,
		&s.ExpiresAt,
		&s.RevokedAt,
		&s.FamilyID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSessionNotFound
		}
		return nil, fmt.Errorf("scan session: %w", err)
	}

	s.PrincipalType = PrincipalType(principalType)
	s.IdentitySource = IdentitySource(identitySource)

	if err := json.Unmarshal(claimsRaw, &s.Claims); err != nil {
		return nil, fmt.Errorf("unmarshal session claims: %w", err)
	}

	return &s, nil
}

// ─── Statements shared with the switch transaction ───────────────────────────

// execer runs one statement on a pool or inside a transaction.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func insertSession(ctx context.Context, db execer, s *Session) error {
	claimsJSON, err := json.Marshal(s.Claims)
	if err != nil {
		return fmt.Errorf("marshal claims: %w", err)
	}

	_, err = db.Exec(ctx, `
		INSERT INTO identity_sessions
			(id, jti, principal_id, principal_type, tenant_id, display_name,
			 identity_source, claims, created_at, expires_at, family_id)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''))
	`,
		s.ID,
		s.JTI,
		s.PrincipalID,
		string(s.PrincipalType),
		s.TenantID,
		s.DisplayName,
		string(s.IdentitySource),
		claimsJSON,
		s.CreatedAt,
		s.ExpiresAt,
		s.FamilyID,
	)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func revokeSession(ctx context.Context, db execer, id string, revokedAt time.Time) error {
	tag, err := db.Exec(ctx, `
		UPDATE identity_sessions
		SET    revoked_at = $1
		WHERE  id = $2
		  AND  revoked_at IS NULL
	`, revokedAt, id)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
}
