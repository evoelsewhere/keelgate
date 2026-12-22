package agents

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgres_GrantLockMakesASecondCallerWait(t *testing.T) {
	r, _ := testRunRepo(t)
	ctx, id := context.Background(), uuid.NewString()
	// take runs take in the background and closes the channel when it got the lock.
	take := func(lock func(context.Context, string, func(context.Context) error) error) <-chan struct{} {
		got := make(chan struct{})
		go func() {
			if err := lock(ctx, id, func(context.Context) error { close(got); return nil }); err != nil {
				t.Error(err)
			}
		}()
		return got
	}
	held := func(c <-chan struct{}) bool {
		select {
		case <-c:
			return false
		case <-time.After(300 * time.Millisecond):
			return true
		}
	}

	var second <-chan struct{}
	err := r.WithAgentLock(ctx, id, func(context.Context) error {
		if held(take(r.WithGrantLock)) {
			t.Error("the grant lock waited for the agent lock")
		}
		return r.WithGrantLock(ctx, id, func(context.Context) error {
			second = take(r.WithGrantLock)
			if !held(second) {
				t.Error("a second caller got the grant lock while it was held")
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-second:
	case <-time.After(2 * time.Second):
		t.Error("the second caller did not get the lock after it was released")
	}
}
