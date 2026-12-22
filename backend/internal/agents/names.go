package agents

import (
	"context"
	"errors"
	"regexp"
	"time"
)

// dns1123Label and dns1035Label are the name forms an agent slug and a SandboxImage name keep: lowercase letters,
// digits and hyphens, at most 63 characters. A DNS-1035 label also starts with a letter.
var (
	dns1123Label = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	dns1035Label = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)
)

const maxDNSLabelLength = 63

// isDNS1123Label reports whether s is a DNS-1123 label.
func isDNS1123Label(s string) bool { return len(s) <= maxDNSLabelLength && dns1123Label.MatchString(s) }

// isDNS1035Label reports whether s is a DNS-1035 label.
func isDNS1035Label(s string) bool { return len(s) <= maxDNSLabelLength && dns1035Label.MatchString(s) }

// errPollTimeout reports a poll that ended before its condition held: the timeout passed or the context ended.
var errPollTimeout = errors.New("timed out waiting for the condition")

// pollUntil calls fn at once and then every interval until it reports done, returns an error, or timeout passes.
func pollUntil(ctx context.Context, interval, timeout time.Duration, fn func(ctx context.Context) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		done, err := fn(ctx)
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		select {
		case <-ctx.Done():
			return errPollTimeout
		case <-tick.C:
		}
	}
}
