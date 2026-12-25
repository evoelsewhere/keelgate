package inferencegw

import (
	"context"
	"fmt"
)

// A connector opens a stream in a goroutine and returns at once, so a provider
// that refuses the call says so as the first item. The stream counts as open
// only after that item.

// awaitFirst waits for a stream's first item. An error there, or a context that
// ends first, is the error of the attempt, so that it is retried and failed over
// like any other call. Otherwise it returns a stream with that item first.
// openErr is what opening the stream returned.
func awaitFirst[T any](ctx context.Context, upstream <-chan T, openErr error, errOf func(T) error) (<-chan T, error) {
	if openErr != nil {
		return nil, openErr
	}
	select {
	case first, ok := <-upstream:
		if !ok {
			// A connector also closes its stream when the client leaves.
			if ctx.Err() != nil {
				return nil, awaitEnded(ctx)
			}
			return upstream, nil
		}
		if err := errOf(first); err != nil {
			go discard(upstream)
			return nil, err
		}
		return relay(ctx, first, upstream), nil
	case <-ctx.Done():
		go discard(upstream)
		return nil, awaitEnded(ctx)
	}
}

func awaitEnded(ctx context.Context) error {
	return fmt.Errorf("await the first event: %w", ctx.Err())
}

// relay is upstream with first put back in front of it.
func relay[T any](ctx context.Context, first T, upstream <-chan T) <-chan T {
	out := make(chan T, 1)
	out <- first
	go func() {
		defer close(out)
		for item := range upstream {
			select {
			case out <- item:
			case <-ctx.Done():
				discard(upstream)
				return
			}
		}
	}()
	return out
}

// discard reads a stream nobody wants to its end, so that its sender can finish.
func discard[T any](upstream <-chan T) {
	for range upstream {
	}
}

// streamRefusal is how a stream that never opened is recorded: the client left
// while it was awaited, or the providers refused it.
func streamRefusal(ctx context.Context, err error) (UsageStatus, string) {
	if ctx.Err() != nil {
		return UsageStatusCanceled, "CLIENT_DISCONNECTED"
	}
	return UsageStatusProviderError, extractErrorCode(err)
}
