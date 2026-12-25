package dockerruntime

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// A sandbox that starts while its image is pulled waits for the pull, and the pull is not repeated.
func TestProvisionSandboxWaitsForARunningPull(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	host := boundHost(t, d)
	ctx := t.Context()
	req := sandboxRequest(host.ID)

	gate := make(chan struct{})
	eng.mu.Lock()
	eng.imageGate = gate
	eng.mu.Unlock()
	auths := []string{"first", "second"}
	d.PrefetchImage(ctx, req.Image, auths)
	d.PrefetchImage(ctx, req.Image, []string{"ignored"})

	done := make(chan error, 1)
	go func() {
		_, err := d.ProvisionSandbox(ctx, req)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the sandbox started before its image was pulled: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(gate)
	if err := <-done; err != nil {
		t.Fatalf("ProvisionSandbox: %v", err)
	}
	eng.mu.Lock()
	defer eng.mu.Unlock()
	if !slices.Equal(eng.imageAuths, auths) {
		t.Errorf("credentials = %v, want those of the first request", eng.imageAuths)
	}
}

// Pulls run one after the other, and one that a sandbox waits for does not queue behind the rest.
func TestPrefetchImagePullsOneAtATime(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	gate := make(chan struct{})
	eng.imageGate = gate
	ctx := t.Context()
	pulled := func(ref string) bool {
		eng.mu.Lock()
		defer eng.mu.Unlock()
		return slices.Contains(eng.calls, "image-ensure "+ref)
	}
	d.PrefetchImage(ctx, "big", []string{"held by the gate"})
	for len(d.pullSlot) == 0 {
		time.Sleep(time.Millisecond)
	}
	d.PrefetchImage(ctx, "next", nil)
	d.PrefetchImage(ctx, "wanted", nil)
	if err := d.waitPull(ctx, "wanted"); err != nil || !pulled("wanted") {
		t.Fatalf("waitPull = %v, pulled %v; want the image a sandbox waits for", err, pulled("wanted"))
	}
	if pulled("next") {
		t.Error("two background pulls ran at once")
	}
	close(gate)
	d.mu.Lock()
	next := d.pulls["next"]
	d.mu.Unlock()
	if next != nil {
		<-next.done
	}
	if !pulled("big") || !pulled("next") {
		t.Error("the queued pulls did not finish")
	}
}

func TestWaitPullEndsWithItsContext(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	gate := make(chan struct{})
	defer close(gate)
	eng.imageGate = gate
	d.PrefetchImage(t.Context(), "img", []string{"a"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := d.waitPull(ctx, "img"); !errors.Is(err, context.Canceled) {
		t.Errorf("waitPull = %v, want the context's error", err)
	}
}

func TestSandboxDiskLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		quotaErr error
		want     int64
	}{
		{"the engine limits the volume", nil, 5 << 30},
		{"the engine cannot: the sandbox starts without a limit", errors.New("quota size requested but no quota support"), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, eng, _ := newTestDriver(t, nil)
			host := boundHost(t, d)
			eng.quotaErr = tc.quotaErr
			req := sandboxRequest(host.ID)
			req.Disk = 5 << 30
			if _, err := d.ProvisionSandbox(t.Context(), req); err != nil {
				t.Fatalf("ProvisionSandbox: %v", err)
			}
			volume := SandboxVolume(req.RunID)
			if _, ok := eng.volumes[volume]; !ok || eng.volumeSizes[volume] != tc.want {
				t.Errorf("volume exists %v with size %d, want size %d", ok, eng.volumeSizes[volume], tc.want)
			}
			if got := d.noQuota.Load(); got != (tc.quotaErr != nil) {
				t.Errorf("noQuota = %v", got)
			}
		})
	}
}

// slowPullEngine holds the pull of one image until its gate closes.
type slowPullEngine struct {
	*fakeEngine
	ref     string
	gate    chan struct{}
	started chan struct{}
}

func (e *slowPullEngine) EnsureImage(ctx context.Context, ref string, auths ...string) error {
	if ref == e.ref {
		select {
		case e.started <- struct{}{}:
		default:
		}
		<-e.gate
	}
	return e.fakeEngine.EnsureImage(ctx, ref, auths...)
}

// The first use of an image downloads it, which can take many minutes. The other containers of the organization start
// meanwhile.
func TestLaunchDoesNotWaitForTheDownloadOfAnotherImage(t *testing.T) {
	d, eng, _ := newTestDriver(t, nil)
	host := boundHost(t, d)
	req := sandboxRequest(host.ID)
	req.DirsImage = "base"
	slow := &slowPullEngine{fakeEngine: eng, ref: req.Image, gate: make(chan struct{}), started: make(chan struct{}, 1)}
	d.engine = slow
	first := make(chan error, 1)
	go func() {
		_, err := d.ProvisionSandbox(context.Background(), req)
		first <- err
	}()
	<-slow.started

	second := make(chan error, 1)
	go func() {
		_, err := d.launchPoolInstance(context.Background(), "acme")
		second <- err
	}()
	select {
	case err := <-second:
		if err != nil {
			t.Errorf("launch beside the download: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("a container whose image is there waited for the download of another image")
	}
	close(slow.gate)
	if err := <-first; err != nil {
		t.Errorf("ProvisionSandbox: %v", err)
	}
}
