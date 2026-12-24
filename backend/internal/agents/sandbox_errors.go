package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

// ErrSandboxOutOfMemory reports a sandbox replaced because sandbox-exec ran out of memory.
var ErrSandboxOutOfMemory = errors.New("the sandbox ran out of memory")

// errSandboxUnusable reports a sandbox container that exists but cannot serve the run. Distinct from no container at
// all, which tells the agent to provision one.
var errSandboxUnusable = errors.New("sandbox container unusable")

// errSandboxSize reports an environment size that is not a quantity.
var errSandboxSize = errors.New("invalid sandbox size")

// errSandboxUnschedulable reports a sandbox the runtime could not place, because the host memory budget has no room.
var errSandboxUnschedulable = errors.New("sandbox unschedulable")

// unschedulableError carries the runtime's reason for a sandbox it could not place.
type unschedulableError struct {
	reason string
	err    error
}

func (e *unschedulableError) Error() string {
	return fmt.Sprintf("%s: %s: %v", errSandboxUnschedulable, e.reason, e.err)
}

func (e *unschedulableError) Is(target error) bool { return target == errSandboxUnschedulable }

func (e *unschedulableError) Unwrap() error { return e.err }

// errSandboxNotReady reports a sandbox that was placed but did not become ready before the wait ended.
var errSandboxNotReady = errors.New("sandbox not ready")

// notReadyError carries the container's state at the end of a ready wait that timed out. The detail holds no IP
// address: anyone who can read the run reads it.
type notReadyError struct {
	detail string
	err    error
}

func (e *notReadyError) Error() string {
	return fmt.Sprintf("%s: %s: %v", errSandboxNotReady, e.detail, e.err)
}

func (e *notReadyError) Is(target error) bool { return target == errSandboxNotReady }

func (e *notReadyError) Unwrap() error { return e.err }

var addressPattern = regexp.MustCompile(
	`(?i)\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b` + // IPv4, optional port
		`|\[[0-9a-f:.]*:[0-9a-f:.]*\](?::\d+)?` + // bracketed IPv6, optional port
		`|\b(?:[0-9a-f]{1,4}:){7}[0-9a-f]{1,4}\b` + // bare IPv6, full form
		`|\b(?:[0-9a-f]{1,4}:){1,7}:(?:[0-9a-f]{1,4}(?::[0-9a-f]{1,4}){0,6})?` + // bare IPv6, compressed
		`|::[0-9a-f]{1,4}(?::[0-9a-f]{1,4}){0,6}`) // bare IPv6, leading ::

// scrubAddresses replaces every IPv4 and IPv6 literal, with an optional port, by <ip>.
func scrubAddresses(s string) string { return addressPattern.ReplaceAllString(s, "<ip>") }

// mapSandboxError turns a driver error into the error the run service and the HTTP layer know.
func mapSandboxError(err error, workspace string) error {
	var (
		oom     *dockerruntime.OutOfMemoryError
		notDone *dockerruntime.NotReadyError
		stopped *dockerruntime.StoppedError
		noImage *dockerruntime.ToolImageError
	)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &oom):
		return fmt.Errorf("%w at its %d MiB limit and was restarted. The sandbox's HOME, caches and installs were lost; "+
			"files under %s are intact. Call replace_environment with a larger environment, or use less memory",
			ErrSandboxOutOfMemory, oom.Limit>>20, workspace)
	case errors.Is(err, dockerruntime.ErrNeverFits):
		// Waiting does not help, so it is not the error the session-manager waits on.
		return &notReadyError{detail: err.Error() + ". Choose a smaller environment", err: err}
	case errors.Is(err, dockerruntime.ErrHostBudget):
		return &unschedulableError{reason: err.Error(), err: err}
	case errors.As(err, &notDone):
		return &notReadyError{detail: scrubAddresses(notDone.Detail()), err: err}
	case errors.As(err, &stopped):
		return &notReadyError{detail: scrubAddresses(stopped.Error()), err: err}
	case errors.As(err, &noImage) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled):
		return &notReadyError{detail: noImage.Detail(), err: err}
	case errors.Is(err, dockerruntime.ErrEnvironmentMismatch):
		return fmt.Errorf("%w", ErrEnvironmentSwitch)
	case errors.Is(err, dockerruntime.ErrSandboxUnusable):
		return fmt.Errorf("%w: %w", errSandboxUnusable, err)
	}
	return err
}

// newSandboxExecToken mints the per-run secret that sandbox-exec requires on every Execute.
// 32 bytes from crypto/rand, hex encoded so it survives an environment variable.
func newSandboxExecToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
