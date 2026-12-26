package agents

import (
	"context"
	"fmt"
	"slices"
)

// The grading grant around a write of a Grader. Files and the console write through these.

// graderGrantStore serializes the grant writes of a tenant and lists the models its Graders ask.
type graderGrantStore interface {
	graderModelScopes(ctx context.Context, tenantID string) ([]string, error)
	// WithGrantLock runs fn in a transaction that holds the lock of key.
	WithGrantLock(ctx context.Context, key string, fn func(ctx context.Context) error) error
}

// graderGrantLockKey names the lock of a tenant's grading grant.
func graderGrantLockKey(tenantID string) string { return "graders/" + tenantID }

// writeWithGraderGrant widens the tenant's grading grant by scope and then runs write, under one lock, so that a
// Grader never exists without the use of its model. The caller narrows the grant afterwards.
func writeWithGraderGrant(ctx context.Context, store graderGrantStore, principal graderGrant, tenantID, scope string,
	write func(ctx context.Context) error,
) error {
	return store.WithGrantLock(ctx, graderGrantLockKey(tenantID), func(ctx context.Context) error {
		scopes, err := store.graderModelScopes(ctx, tenantID)
		if err != nil {
			return err
		}
		if !slices.Contains(scopes, scope) {
			scopes = append(scopes, scope)
		}
		if err := principal.Ensure(ctx, tenantID, scopes); err != nil {
			return fmt.Errorf("widen grading grant: %w", err)
		}
		return write(ctx)
	})
}

// SyncModelGrant sets a tenant's grading grant to the models that the platform calls for it.
func SyncModelGrant(store *PostgresRepository, principal *GraderPrincipal) func(ctx context.Context, tenantID string) error {
	return func(ctx context.Context, tenantID string) error {
		return narrowGraderGrant(ctx, store, principal, tenantID)
	}
}

// narrowGraderGrant sets the grant to the models of the tenant's Graders as they are saved. It takes the lock anew, so
// it reads every write that widened the grant.
func narrowGraderGrant(ctx context.Context, store graderGrantStore, principal graderGrant, tenantID string) error {
	return store.WithGrantLock(ctx, graderGrantLockKey(tenantID), func(ctx context.Context) error {
		scopes, err := store.graderModelScopes(ctx, tenantID)
		if err != nil {
			return err
		}
		if err := principal.Ensure(ctx, tenantID, scopes); err != nil {
			return fmt.Errorf("sync grading grant: %w", err)
		}
		return nil
	})
}
