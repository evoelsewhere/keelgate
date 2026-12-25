package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/storage"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/bundle"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/grants"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/roles"
	"github.com/evoelsewhere/keelgate/backend/internal/policyservice/vocabulary"
)

// pauseWindow is how long a test waits for the other side to finish while it must not be able to.
const pauseWindow = 500 * time.Millisecond

// checkedVocab runs afterCheck once, between a write's check of its scope and the write.
type checkedVocab struct {
	vocabulary.Repository
	afterCheck func()
}

func (v *checkedVocab) Exists(ctx context.Context, scope string) (bool, error) {
	ok, err := v.Repository.Exists(ctx, scope)
	if hook := v.afterCheck; hook != nil {
		v.afterCheck = nil
		hook()
	}
	return ok, err
}

type scopeRace struct {
	svc           *Service
	vocab         *checkedVocab
	grants        grants.Repository
	roles         roles.Repository
	tenant, owner string
	scope         string
}

func newScopeRace(t *testing.T) *scopeRace {
	t.Helper()
	dsn := os.Getenv("KEELGATE_TEST_DB_URL")
	if dsn == "" {
		t.Skip("set KEELGATE_TEST_DB_URL to run policy Postgres integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	db := storage.NewPool(pool)
	id := uuid.NewString()
	r := &scopeRace{
		vocab:  &checkedVocab{Repository: vocabulary.NewPostgresRepository(db)},
		grants: grants.NewPostgresRepository(db),
		roles:  roles.NewPostgresRepository(db),
		tenant: "test-" + id,
		owner:  "owner-" + id,
		scope:  "inference:test:" + id + ":use",
	}
	r.svc = NewService(r.grants, r.vocab, r.roles, nil, nil, new(bundle.Server), nil, nil, logging.NewLoggerWithOutput(io.Discard))
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM policy_grants WHERE tenant_id = $1`, r.tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM policy_role_scopes WHERE tenant_id = $1`, r.tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM policy_scope_vocabulary WHERE registered_by = $1`, r.owner)
		_, _ = pool.Exec(ctx, `DELETE FROM event_outbox WHERE tenant_id = $1`, r.tenant)
		pool.Close()
	})
	if _, err := r.vocab.Upsert(ctx, &vocabulary.ScopeEntry{Scope: r.scope, ResourceType: "inference", Action: "use", RegisteredBy: r.owner}); err != nil {
		t.Fatalf("register the scope: %v", err)
	}
	return r
}

// remove prunes the scope, as a registration that no longer declares it does.
func (r *scopeRace) remove() error {
	_, err := r.svc.pruneOwnedScopes(context.Background(), r.owner, nil, nil)
	return err
}

// writers writes the scope in each of the three ways. refused means the scope was unknown to the write.
var writers = []struct {
	name  string
	write func(r *scopeRace) (refused bool, err error)
}{
	{"grant", func(r *scopeRace) (bool, error) {
		_, err := r.svc.CreateGrant(context.Background(), r.tenant, grants.PrincipalTypeAgent, "agent:a", []string{r.scope}, nil, false)
		return unknownScope(err)
	}},
	{"api role", func(r *scopeRace) (bool, error) {
		_, err := r.svc.UpsertRole(context.Background(), r.tenant, "writers", []string{r.scope}, nil)
		return unknownScope(err)
	}},
	{"declared role", func(r *scopeRace) (bool, error) {
		spec, err := json.Marshal(map[string]any{"role": "declared", "scopes": []string{r.scope}})
		if err != nil {
			return false, err
		}
		got, err := NewRoleApplier(r.svc).Apply(context.Background(), declarative.Item{TenantID: r.tenant, Name: "declared", UID: "u1", Spec: spec})
		return got.Outcome == declarative.OutcomePending, err
	}},
}

func unknownScope(err error) (bool, error) {
	var unknown *ScopeVocabularyError
	if errors.As(err, &unknown) {
		return true, nil
	}
	return false, err
}

// holders returns the scopes of every grant and role of the tenant.
func (r *scopeRace) holders(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	stored, _, err := r.grants.List(ctx, r.tenant, "", "", 10, 0)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	entries, err := r.roles.ListByTenant(ctx, r.tenant, nil, 0, 0)
	if err != nil {
		t.Fatalf("list roles: %v", err)
	}
	var scopes []string
	for _, g := range stored {
		scopes = append(scopes, g.Scopes...)
	}
	for _, e := range entries {
		scopes = append(scopes, e.Scopes...)
	}
	return scopes
}

func TestPostgres_ScopeRemovedFirst_TheWriteIsRefused(t *testing.T) {
	for _, w := range writers {
		t.Run(w.name, func(t *testing.T) {
			r := newScopeRace(t)
			type result struct {
				refused bool
				err     error
			}
			done := make(chan result, 1)
			// The write starts while the removal is open: the references are gone, the removal is not committed.
			_, err := r.vocab.DeleteOrphans(context.Background(), r.owner, nil, nil, func(ctx context.Context, scope string) error {
				if err := r.grants.PurgeScopeFromAll(ctx, scope); err != nil {
					return err
				}
				if err := r.roles.PurgeScopeFromAll(ctx, scope); err != nil {
					return err
				}
				go func() {
					refused, err := w.write(r)
					done <- result{refused, err}
				}()
				select {
				case got := <-done:
					done <- got
				case <-time.After(pauseWindow):
				}
				return nil
			})
			if err != nil {
				t.Fatalf("remove the scope: %v", err)
			}

			got := <-done
			if got.err != nil || !got.refused {
				t.Errorf("write refused = %v, %v, want refused as an unknown scope", got.refused, got.err)
			}
			if held := r.holders(t); slices.Contains(held, r.scope) {
				t.Errorf("the removed scope is still held: %v", held)
			}
		})
	}
}

// A removal takes its scope from grants and API roles. A declared role keeps what its resource names, whenever it was
// written, so only the wait is checked for it.
func TestPostgres_ScopeWrittenFirst_TheRemovalWaitsForIt(t *testing.T) {
	for _, w := range writers {
		t.Run(w.name, func(t *testing.T) {
			r := newScopeRace(t)
			removed := make(chan error, 1)
			// The removal starts between the check of the write and the write.
			r.vocab.afterCheck = func() {
				go func() { removed <- r.remove() }()
				select {
				case err := <-removed:
					t.Error("the removal did not wait for the write")
					removed <- err
				case <-time.After(pauseWindow):
				}
			}

			refused, err := w.write(r)
			if err != nil || refused {
				t.Fatalf("write refused = %v, %v, want written", refused, err)
			}
			if err := <-removed; err != nil {
				t.Fatalf("remove the scope: %v", err)
			}
			if held := r.holders(t); w.name != "declared role" && slices.Contains(held, r.scope) {
				t.Errorf("the removed scope is still held: %v", held)
			}
		})
	}
}

func TestPostgres_ScopeWritesDoNotWaitForEachOther(t *testing.T) {
	r := newScopeRace(t)
	second := make(chan error, 1)
	// A second grant is written while the first holds its transaction open.
	r.vocab.afterCheck = func() {
		go func() {
			_, err := writers[0].write(r)
			second <- err
		}()
		select {
		case err := <-second:
			second <- err
		case <-time.After(10 * pauseWindow):
			t.Error("the second write waits for the first")
		}
	}

	if _, err := writers[0].write(r); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second write: %v", err)
	}
	if held := r.holders(t); len(held) != 2 {
		t.Errorf("held = %v, want the scope in both grants", held)
	}
}

// A rename onto a role that is taken changes nothing: the old row, which the write drops first, stays.
func TestPostgres_ARefusedRenameOfADeclaredRoleKeepsTheOldRole(t *testing.T) {
	r := newScopeRace(t)
	ctx := context.Background()
	if _, err := r.svc.UpsertRole(ctx, r.tenant, "taken", []string{r.scope}, nil); err != nil {
		t.Fatalf("UpsertRole: %v", err)
	}
	apply := func(role string) string {
		t.Helper()
		spec, err := json.Marshal(map[string]any{"role": role, "scopes": []string{r.scope}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := NewRoleApplier(r.svc).Apply(ctx, declarative.Item{TenantID: r.tenant, Name: "res", UID: "u1", Spec: spec})
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		return got.Outcome
	}

	if got := apply("first"); got != declarative.OutcomeProjected {
		t.Fatalf("outcome = %v, want projected", got)
	}
	if got := apply("taken"); got != declarative.OutcomeNameConflict {
		t.Fatalf("outcome = %v, want a name conflict", got)
	}
	if _, err := r.roles.GetByRole(ctx, r.tenant, "first"); err != nil {
		t.Errorf("the old role is gone: %v", err)
	}
}
