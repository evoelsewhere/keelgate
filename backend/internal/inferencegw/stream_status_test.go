package inferencegw

import (
	"context"
	"errors"
	"testing"
)

// The client is told of a provider's error and leaves, which ends its request
// before the call is recorded.
func TestDrain_AProvidersErrorIsNotTheClientLeaving(t *testing.T) {
	broken := errors.New("connection reset")
	for name, tc := range map[string]struct {
		leftBefore bool
		want       UsageStatus
	}{
		"the provider breaks off": {false, UsageStatusProviderError},
		"the client left first":   {true, UsageStatusCanceled},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			if tc.leftBefore {
				leave()
			}
			for api, drain := range map[string]func() error{
				"chat": func() error {
					in, out := make(chan OpenAIStreamResult, 1), make(chan OpenAIStreamResult, 1)
					in <- OpenAIStreamResult{Err: broken}
					_, _, _, _, _, err := drainOpenAIStream(ctx, in, out)
					return err
				},
				"responses": func() error {
					in, out := make(chan ResponsesStreamResult, 1), make(chan ResponsesStreamResult, 1)
					in <- ResponsesStreamResult{Err: broken}
					_, _, _, _, err := drainResponsesStream(ctx, in, out)
					return err
				},
				"messages": func() error {
					in, out := make(chan AnthropicStreamEvent, 1), make(chan AnthropicStreamEvent, 1)
					in <- AnthropicStreamEvent{Err: broken}
					_, err := drainAnthropicStream(ctx, in, out)
					return err
				},
			} {
				err := drain()
				ended, end := context.WithCancel(ctx)
				end()
				if got := streamStatus(ended, &streamTally{}, err); got != tc.want {
					t.Errorf("%s: status = %s, want %s", api, got, tc.want)
				}
			}
		})
	}
}
