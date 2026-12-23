package identity

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
)

// Postgres integration tests for the tenant switch transaction. They run only
// when KEELGATE_TEST_DB_URL points at a migrated database; otherwise they skip.
// Each test isolates itself under a random principal and cleans up on exit.
//
//	KEELGATE_TEST_DB_URL='postgres://keelgate:keelgate@localhost:5432/keelgate_test?sslmode=disable' \
//	  go test ./internal/identity/ -run Postgres

// testSwitchRepos connects the repositories under a random principal it deletes on cleanup.
func testSwitchRepos(t *testing.T) (*pgxpool.Pool, SessionRepository, RefreshTokenRepository, string) {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run identity Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Skipf("database unreachable: %v", err)
	}
	principal := "test-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM identity_refresh_tokens WHERE session_id IN (SELECT id FROM identity_sessions WHERE principal_id = $1)`, principal)
		_, _ = pool.Exec(ctx, `DELETE FROM identity_sessions WHERE principal_id = $1`, principal)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE envelope->>'keelgateprincipal' = $1`, principal)
		_, _ = pool.Exec(ctx, `DELETE FROM events WHERE principal = $1`, principal)
		pool.Close()
	})
	db := storage.NewPool(pool)
	return pool, NewPostgresSessionRepository(db), NewPostgresRefreshTokenRepository(db), principal
}

func testSessionRows(principal, tenant string) (*Session, *RefreshToken) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	s := &Session{
		ID: uuid.NewString(), JTI: uuid.NewString(), PrincipalID: principal, PrincipalType: PrincipalTypeHuman,
		TenantID: tenant, DisplayName: "Test", IdentitySource: IdentitySourceFederated,
		Claims: map[string]string{"issuer": "https://idp.example.com"}, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	rt := &RefreshToken{ID: uuid.NewString(), SessionID: s.ID, TokenHash: uuid.NewString(), CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour)}
	return s, rt
}

// seedSwitchSession persists a live session with one refresh token.
func seedSwitchSession(t *testing.T, sessions SessionRepository, refresh RefreshTokenRepository, principal, tenant string) (*Session, *RefreshToken) {
	t.Helper()
	s, rt := testSessionRows(principal, tenant)
	if err := sessions.CreateSession(context.Background(), s); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := refresh.CreateRefreshToken(context.Background(), rt); err != nil {
		t.Fatalf("CreateRefreshToken: %v", err)
	}
	return s, rt
}

func liveRows(t *testing.T, pool *pgxpool.Pool, principal string) (sessions, refreshTokens int) {
	t.Helper()
	ctx := context.Background()
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_sessions WHERE principal_id = $1 AND revoked_at IS NULL`, principal).Scan(&sessions); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_refresh_tokens rt JOIN identity_sessions s ON s.id = rt.session_id WHERE s.principal_id = $1 AND rt.revoked_at IS NULL`, principal).Scan(&refreshTokens); err != nil {
		t.Fatalf("count refresh tokens: %v", err)
	}
	return sessions, refreshTokens
}

func TestPostgres_SwitchSession_CommitsTogether(t *testing.T) {
	_, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	replaced, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")
	next, nextRT := testSessionRows(principal, "sre")

	if err := sessions.SwitchSession(ctx, next, nextRT, oldRT, time.Now()); err != nil {
		t.Fatalf("SwitchSession: %v", err)
	}
	if got, _ := sessions.GetSessionByID(ctx, replaced.ID); got.RevokedAt == nil {
		t.Error("replaced session is live")
	}
	if got, _ := refresh.GetRefreshTokenByHash(ctx, oldRT.TokenHash); got.RevokedAt == nil {
		t.Error("replaced refresh token is live")
	}
	if got, err := sessions.GetSessionByID(ctx, next.ID); err != nil || got.TenantID != "sre" || got.RevokedAt != nil {
		t.Errorf("next session = %+v, %v", got, err)
	}
	if got, err := refresh.GetRefreshTokenByHash(ctx, nextRT.TokenHash); err != nil || got.SessionID != next.ID {
		t.Errorf("next refresh token = %+v, %v", got, err)
	}
}

func TestPostgres_SwitchSession_RollsBack(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	replaced, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")

	// Reusing the replaced session's ID makes the insert fail after both revokes ran.
	next, nextRT := testSessionRows(principal, "sre")
	next.ID = replaced.ID
	if err := sessions.SwitchSession(ctx, next, nextRT, oldRT, time.Now()); err == nil {
		t.Fatal("SwitchSession succeeded with a conflicting session ID")
	}
	if s, rt := liveRows(t, pool, principal); s != 1 || rt != 1 {
		t.Errorf("after a failed switch: %d live sessions, %d live refresh tokens, want 1 and 1", s, rt)
	}
}

func TestPostgres_SwitchSession_ConcurrentSwitchesFromOneSession(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	_, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")

	const racers = 5
	errs := make([]error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			next, nextRT := testSessionRows(principal, "sre")
			errs[i] = sessions.SwitchSession(context.Background(), next, nextRT, oldRT, time.Now())
		})
	}
	wg.Wait()

	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrRefreshTokenNotFound) && !errors.Is(err, ErrSessionNotFound):
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d switches committed, want 1", won)
	}
	if s, rt := liveRows(t, pool, principal); s != 1 || rt != 1 {
		t.Errorf("%d live sessions, %d live refresh tokens, want 1 and 1", s, rt)
	}
}

func TestPostgres_SwitchSession_RefusesReplacedNotLive(t *testing.T) {
	tests := []struct {
		name string
		end  func(ctx context.Context, pool *pgxpool.Pool, refresh RefreshTokenRepository, replaced *Session, rt *RefreshToken) error
		want error
	}{
		{"refresh consumed the token", func(ctx context.Context, _ *pgxpool.Pool, refresh RefreshTokenRepository, _ *Session, rt *RefreshToken) error {
			return refresh.RevokeRefreshToken(ctx, rt.ID, time.Now())
		}, ErrRefreshTokenNotFound},
		{"only the session revoked", func(ctx context.Context, pool *pgxpool.Pool, _ RefreshTokenRepository, replaced *Session, _ *RefreshToken) error {
			_, err := pool.Exec(ctx, `UPDATE identity_sessions SET revoked_at = now() WHERE id = $1`, replaced.ID)
			return err
		}, ErrSessionNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			pool, sessions, refresh, principal := testSwitchRepos(t)
			ctx := context.Background()
			replaced, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")
			if err := tc.end(ctx, pool, refresh, replaced, oldRT); err != nil {
				t.Fatalf("end the replaced row: %v", err)
			}
			liveSessions, liveTokens := liveRows(t, pool, principal)

			next, nextRT := testSessionRows(principal, "sre")
			if err := sessions.SwitchSession(ctx, next, nextRT, oldRT, time.Now()); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if _, err := sessions.GetSessionByID(ctx, next.ID); !errors.Is(err, ErrSessionNotFound) {
				t.Errorf("next session was written: %v", err)
			}
			if s, rt := liveRows(t, pool, principal); s != liveSessions || rt != liveTokens {
				t.Errorf("live sessions %d to %d, live refresh tokens %d to %d, want no change", liveSessions, s, liveTokens, rt)
			}
		})
	}
}

func TestPostgres_SwitchSession_RacesRefresh(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	_, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")

	var switchErr, refreshErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		next, nextRT := testSessionRows(principal, "sre")
		switchErr = sessions.SwitchSession(context.Background(), next, nextRT, oldRT, time.Now())
	})
	wg.Go(func() {
		refreshErr = refresh.RevokeRefreshToken(context.Background(), oldRT.ID, time.Now())
	})
	wg.Wait()

	if (switchErr == nil) == (refreshErr == nil) {
		t.Fatalf("switch err = %v, refresh err = %v, want exactly one to succeed", switchErr, refreshErr)
	}
	if switchErr == nil {
		if s, _ := liveRows(t, pool, principal); s != 1 {
			t.Errorf("%d live sessions after the switch won, want 1", s)
		}
	} else if !errors.Is(switchErr, ErrRefreshTokenNotFound) {
		t.Errorf("switch err = %v, want ErrRefreshTokenNotFound", switchErr)
	}
}

func TestPostgres_RenewSession_RollsBack(t *testing.T) {
	_, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	old, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")

	// Reusing the old session's ID makes the insert fail after the token was consumed.
	next, nextRT := testSessionRows(principal, "eng")
	next.ID, nextRT.SessionID = old.ID, old.ID

	if err := sessions.RenewSession(ctx, next, nextRT, oldRT, time.Now()); err == nil {
		t.Fatal("RenewSession with a taken session ID succeeded")
	}
	got, err := refresh.GetRefreshTokenByHash(ctx, oldRT.TokenHash)
	if err != nil || got.RevokedAt != nil {
		t.Errorf("the used token = %+v, %v; want it still live", got, err)
	}
}

func TestPostgres_RenewSession_OneOfTwoAtOnceWins(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	_, oldRT := seedSwitchSession(t, sessions, refresh, principal, "eng")

	errs := make([]error, 2)
	var renewals sync.WaitGroup
	for i := range errs {
		next, nextRT := testSessionRows(principal, "eng")
		renewals.Go(func() { errs[i] = sessions.RenewSession(ctx, next, nextRT, oldRT, time.Now()) })
	}
	renewals.Wait()

	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrRefreshTokenNotFound):
			t.Errorf("RenewSession = %v", err)
		}
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_sessions WHERE principal_id = $1`, principal).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if won != 1 || stored != 2 {
		t.Errorf("renewals that won = %d, sessions stored = %d; want 1 and 2", won, stored)
	}
}

func TestPostgres_RevokeFamily_EndsWhatARenewalAndASwitchMade(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	first, firstRT := seedSwitchSession(t, sessions, refresh, principal, "eng")
	other, _ := seedSwitchSession(t, sessions, refresh, principal, "eng")
	renewed, renewedRT := testSessionRows(principal, "eng")
	if err := sessions.RenewSession(ctx, renewed, renewedRT, firstRT, time.Now()); err != nil {
		t.Fatalf("RenewSession: %v", err)
	}
	switched, switchedRT := testSessionRows(principal, "sre")
	if err := sessions.SwitchSession(ctx, switched, switchedRT, renewedRT, time.Now()); err != nil {
		t.Fatalf("SwitchSession: %v", err)
	}
	got, err := sessions.GetSessionByID(ctx, switched.ID)
	if err != nil || got.FamilyID != first.ID {
		t.Fatalf("family of the switched session = %+v, %v, want %s", got, err, first.ID)
	}

	// The sign-out holds the first session's token.
	ended, err := sessions.RevokeFamily(ctx, first.ID, time.Now())
	if err != nil {
		t.Fatalf("RevokeFamily: %v", err)
	}
	if len(ended) != 3 {
		t.Errorf("ended = %v, want the three sessions of the family", ended)
	}
	if live, tokens := liveRows(t, pool, principal); live != 1 || tokens != 1 {
		t.Errorf("%d live sessions and %d live refresh tokens, want the other sign-in's", live, tokens)
	}
	if s, err := sessions.GetSessionByID(ctx, other.ID); err != nil || s.RevokedAt != nil {
		t.Errorf("the other sign-in = %+v, %v", s, err)
	}
	// Repeated, it names them again so that the blocklist can be written.
	if again, err := sessions.RevokeFamily(ctx, switched.ID, time.Now()); err != nil || len(again) != 3 {
		t.Errorf("repeated RevokeFamily = %v, %v", again, err)
	}
}

func TestPostgres_RevokeFamily_RacesRenewal(t *testing.T) {
	pool, sessions, refresh, principal := testSwitchRepos(t)
	ctx := context.Background()
	for range 20 {
		first, firstRT := seedSwitchSession(t, sessions, refresh, principal, "eng")
		next, nextRT := testSessionRows(principal, "eng")
		var group sync.WaitGroup
		var renewErr, revokeErr error
		group.Go(func() { renewErr = sessions.RenewSession(ctx, next, nextRT, firstRT, time.Now()) })
		group.Go(func() { _, revokeErr = sessions.RevokeFamily(ctx, first.ID, time.Now()) })
		group.Wait()
		if revokeErr != nil || (renewErr != nil && !errors.Is(renewErr, ErrRefreshTokenNotFound)) {
			t.Fatalf("revoke %v, renew %v", revokeErr, renewErr)
		}
		if live, tokens := liveRows(t, pool, principal); live != 0 || tokens != 0 {
			t.Fatalf("%d live sessions and %d live refresh tokens after the sign-out", live, tokens)
		}
	}
}
