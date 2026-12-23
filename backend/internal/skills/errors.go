package skills

import (
	"context"
	"errors"
	"fmt"

	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
)

// The write refusals every declarative item shares.
var (
	errDeclaredMarketplace = fmt.Errorf("marketplace: %w", declarative.ErrManagedByResource)
	errAuthoringDisabled   = fmt.Errorf("marketplace: %w", declarative.ErrAPIAuthoringDisabled)
)

// Sentinel errors. The handlers map them to HTTP statuses with errors.Is.
var (
	// ErrMarketplaceNotFound means the tenant declares no Marketplace with
	// this slug (404).
	ErrMarketplaceNotFound = errors.New("marketplace not found")

	// ErrRepositoryNotFound means GitHub has no such repository or ref, or the
	// App cannot see it (404).
	ErrRepositoryNotFound = errors.New("repository or ref not found")

	// ErrSkillNotFound means the Marketplace has no skill at this path (404).
	ErrSkillNotFound = errors.New("skill not found")

	// ErrFileNotFound means the skill lists no file at this path (404).
	ErrFileNotFound = errors.New("skill file not found")

	// ErrCredentialUnavailable means the Marketplace's App key is missing,
	// invalid, or rejected by GitHub (502).
	ErrCredentialUnavailable = errors.New("github app credential unavailable")

	// ErrGitHubFailure means GitHub could not serve the request (502).
	ErrGitHubFailure = errors.New("github failure")

	// ErrMarketplaceTooLarge means the Marketplace's commit would take the
	// tenant past its skill storage budget (507).
	ErrMarketplaceTooLarge = errors.New("marketplace exceeds the tenant's skill storage budget")

	// ErrInvalidPage means offset or limit is not a valid number (400).
	ErrInvalidPage = errors.New("invalid offset or limit")

	// ErrInvalidBundle means a bundle's fields fail validation (400).
	ErrInvalidBundle = errors.New("invalid bundle")

	// ErrUnknownMarketplace means a bundle names a Marketplace the tenant does
	// not have (400).
	ErrUnknownMarketplace = errors.New("the tenant has no marketplace")

	// ErrBundleNotFound means the tenant has no bundle with this slug (404).
	ErrBundleNotFound = errors.New("bundle not found")

	// ErrBundleExists means the tenant already has a bundle with this slug (409).
	ErrBundleExists = errors.New("bundle already exists")

	// ErrInvalidMarketplace means a Marketplace's fields fail validation (400).
	ErrInvalidMarketplace = errors.New("invalid marketplace")

	// ErrMarketplaceExists means the tenant already has a Marketplace with
	// this slug or repository (409).
	ErrMarketplaceExists = errors.New("marketplace already exists")

	// ErrMarketplaceChanged means another write came first (409).
	ErrMarketplaceChanged = errors.New("marketplace changed since it was read")

	// ErrUnknownIntegration means the tenant has no GitHub integration of this
	// name that can back a Marketplace (400).
	ErrUnknownIntegration = errors.New("the tenant has no usable GitHub integration")

	// ErrIntegrationForbidden means the caller may not read repositories
	// through the integration (403).
	ErrIntegrationForbidden = errors.New("the caller may not use the integration")

	// ErrRepositoryUnreadable means the integration's App cannot read the
	// repository at the ref (400).
	ErrRepositoryUnreadable = errors.New("repository or ref cannot be read")

	// ErrVerifyUnavailable means the repository could not be checked for now (502).
	ErrVerifyUnavailable = errors.New("repository could not be checked")
)

// verifyError says why a Marketplace's repository could not be resolved.
func verifyError(err error) error {
	switch {
	case errors.Is(err, ghclient.ErrUnavailable), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", ErrVerifyUnavailable, err)
	default:
		return fmt.Errorf("%w: %w", ErrRepositoryUnreadable, err)
	}
}
