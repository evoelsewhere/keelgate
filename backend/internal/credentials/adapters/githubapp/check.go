package githubapp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	ghclient "github.com/evoelsewhere/keelgate/backend/internal/platform/clients/github"
	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

const (
	// maxClockOffset is how far the host's clock may be from GitHub's. The JWT of the App is backdated by as much.
	maxClockOffset = time.Minute
	// tokenExpiryWarning is how long before its end a comment token is reported.
	tokenExpiryWarning = 7 * 24 * time.Hour
)

// checkAPI is the part of the GitHub client a check uses.
type checkAPI interface {
	CheckInstallation(ctx context.Context, appJWT string, installationID int64) (ghclient.Installation, ghclient.Answer, error)
	CheckMint(ctx context.Context, appJWT string, installationID int64) (string, ghclient.Answer, error)
	CheckRead(ctx context.Context, installationToken string) (ghclient.Answer, error)
	CheckUserToken(ctx context.Context, token string) (ghclient.Answer, error)
}

var errNoCheckAPI = errors.New("the github client cannot check a connection")

// check is one check of a connection while it runs.
type check struct {
	*connector
	api    checkAPI
	result platformconns.CheckResult
}

// Check uses the connection: it reads the installation as the App, gets a new token that may read metadata, reads once
// with it, and reads once with the comment token. It changes nothing and keeps no token. An error is a fault of this
// service, such as a key that cannot be read from disk.
func (c *connector) Check(ctx context.Context) (platformconns.CheckResult, error) {
	api, ok := c.api.(checkAPI)
	if !ok {
		return platformconns.CheckResult{}, errNoCheckAPI
	}
	k := &check{connector: c, api: api, result: platformconns.CheckResult{Parts: map[platformconns.CheckPart]*platformconns.CheckFault{}}}
	if err := k.app(ctx); err != nil {
		return platformconns.CheckResult{}, err
	}
	switch {
	case c.conn.CommentTokenRef == "":
		// A fault of a token that was removed goes with it.
		k.set(platformconns.CheckCommentToken, nil)
	case !k.result.RateLimited:
		// After a rate limit nothing more is asked: it may hold for the host's address.
		if err := k.commentToken(ctx); err != nil {
			return platformconns.CheckResult{}, err
		}
	}
	return k.result, nil
}

func (k *check) set(part platformconns.CheckPart, fault *platformconns.CheckFault) {
	k.result.Parts[part] = fault
}

// app checks the App, its installation and its rights.
func (k *check) app(ctx context.Context) error {
	a := k.adapter
	pem, err := a.secrets.Resolve(ctx, k.conn.SecretRef)
	if err != nil {
		return fmt.Errorf("resolve github app secret: %w", err)
	}
	before := a.now()
	appJWT, err := ghclient.SignAppJWT(k.cfg.AppID, pem, before)
	if err != nil {
		// The error is not passed on: it is about the key.
		k.set(platformconns.CheckApp, &platformconns.CheckFault{Code: platformconns.FaultKeyRefused})
		return nil
	}
	installation, answer, err := k.api.CheckInstallation(ctx, appJWT, k.cfg.InstallationID)
	clockOff := k.clock(answer, before)
	if err == nil && installation.SuspendedAt != nil {
		k.set(platformconns.CheckApp, &platformconns.CheckFault{Code: platformconns.FaultAppSuspended})
		return nil
	}
	var token string
	if err == nil {
		token, answer, err = k.api.CheckMint(ctx, appJWT, k.cfg.InstallationID)
	}
	if err != nil {
		if fault, known := k.refusal(ctx, answer, err); known && (!clockOff || answer.Status != http.StatusUnauthorized) {
			k.set(platformconns.CheckApp, fault)
		}
		return nil
	}
	if answer, err = k.api.CheckRead(ctx, token); err != nil {
		if !k.noAnswer(ctx, answer, err) {
			k.set(platformconns.CheckApp, &platformconns.CheckFault{Code: platformconns.FaultRefused, Status: answer.Status})
		}
		return nil
	}
	k.set(platformconns.CheckApp, nil)
	if missing := missingPermissions(k.cfg.Permissions, installation.Permissions); len(missing) > 0 {
		k.set(platformconns.CheckApp, &platformconns.CheckFault{Code: platformconns.FaultRightMissing, Permissions: missing})
	}
	return nil
}

// clock compares the host's clock with the Date of the answer, whose request went out at before. It reports whether
// the difference is a fault.
func (k *check) clock(answer ghclient.Answer, before time.Time) bool {
	if answer.Date.IsZero() {
		return false
	}
	// GitHub wrote the date somewhere between the request and now, so the middle is the best guess.
	after := k.adapter.now()
	offset := before.Add(after.Sub(before) / 2).Sub(answer.Date)
	if offset.Abs() <= maxClockOffset {
		k.set(platformconns.CheckClock, nil)
		return false
	}
	k.set(platformconns.CheckClock, &platformconns.CheckFault{Code: platformconns.FaultClockOff, ClockSeconds: int(math.Round(offset.Seconds()))})
	return true
}

// refusal is the fault behind a failed call that carried the App's JWT. known is false when the call says nothing about the connection.
func (k *check) refusal(ctx context.Context, answer ghclient.Answer, err error) (fault *platformconns.CheckFault, known bool) {
	switch {
	case k.noAnswer(ctx, answer, err):
		return nil, false
	case errors.Is(err, ghclient.ErrNotFound):
		return &platformconns.CheckFault{Code: platformconns.FaultAppGone}, true
	case answer.Status == http.StatusUnauthorized:
		return &platformconns.CheckFault{Code: platformconns.FaultKeyRefused}, true
	default:
		return &platformconns.CheckFault{Code: platformconns.FaultRefused, Status: answer.Status}, true
	}
}

// noAnswer reports a call that says nothing about the connection, and keeps what a rate limit asks for.
func (k *check) noAnswer(ctx context.Context, answer ghclient.Answer, err error) bool {
	if refused := answer.Status/100 == 4; refused && !errors.Is(err, ghclient.ErrUnavailable) {
		return false
	}
	if errors.Is(err, ghclient.ErrRateLimited) {
		k.result.RateLimited = true
		if !answer.RetryAt.IsZero() {
			k.result.RetryAt = &answer.RetryAt
		}
	}
	k.adapter.logger.Warn(ctx, "a check of a github connection got no answer",
		logging.Field{Key: "connection", Value: k.conn.Name},
		logging.Field{Key: "tenant_id", Value: k.conn.TenantID},
		logging.Field{Key: "error", Value: err.Error()},
	)
	return true
}

// commentToken checks the token of the account that posts comments.
func (k *check) commentToken(ctx context.Context) error {
	raw, err := k.adapter.secrets.Resolve(ctx, k.conn.CommentTokenRef)
	if err != nil {
		return fmt.Errorf("resolve comment token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return errEmptyCommentToken
	}
	answer, err := k.api.CheckUserToken(ctx, token)
	switch {
	case err == nil:
		k.set(platformconns.CheckCommentToken, k.expiring(answer))
	case k.noAnswer(ctx, answer, err):
	case answer.Status == http.StatusUnauthorized:
		k.set(platformconns.CheckCommentToken, &platformconns.CheckFault{Code: platformconns.FaultTokenRefused})
	default:
		// A 403 is also what GitHub answers for a while after several refused sign-ins.
		k.set(platformconns.CheckCommentToken, &platformconns.CheckFault{Code: platformconns.FaultRefused, Status: answer.Status})
	}
	return nil
}

// expiring is the fault of a token that ends soon, nil for one that does not or whose end GitHub does not say. GitHub's
// clock decides, as it is the one that ends the token.
func (k *check) expiring(answer ghclient.Answer) *platformconns.CheckFault {
	now := answer.Date
	if now.IsZero() {
		now = k.adapter.now()
	}
	if answer.TokenExpiresAt.IsZero() || answer.TokenExpiresAt.Sub(now) > tokenExpiryWarning {
		return nil
	}
	return &platformconns.CheckFault{Code: platformconns.FaultTokenExpiring, ExpiresAt: &answer.TokenExpiresAt}
}

// missingPermissions are the permissions of want that have lacks, such as "contents (write)", by name.
func missingPermissions(want, have map[string]string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(want)) {
		// GitHub grants metadata read to every installation, listed or not.
		implicit := name == catMetadata && want[name] == verbRead
		if !implicit && permissionLevels[have[name]] < permissionLevels[want[name]] {
			out = append(out, fmt.Sprintf("%s (%s)", strings.ReplaceAll(name, "_", " "), want[name]))
		}
	}
	return out
}
