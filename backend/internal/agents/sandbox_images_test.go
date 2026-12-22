package agents

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

type fakeWarmImages struct {
	recs []sandboximages.Record
	err  error
}

func (f fakeWarmImages) ListWarm(context.Context) ([]sandboximages.Record, error) {
	return f.recs, f.err
}

type pulledRefs []string

func (p *pulledRefs) PrefetchImage(_ context.Context, ref string, _ []string) { *p = append(*p, ref) }

func TestPullWarmImages(t *testing.T) {
	logger := logging.NewLoggerWithOutput(io.Discard)
	valid := validSandboxImage("go", "r.test/go:1", "sha256:a")
	accepted := sandboximages.Record{Name: valid.Name, Spec: valid.Spec, Status: valid.Status}
	waiting := sandboximages.Record{Name: "new", Spec: si.Spec{Image: "r.test/new:1", Warm: true}}

	var got pulledRefs
	PullWarmImages(t.Context(), fakeWarmImages{recs: []sandboximages.Record{waiting, accepted}}, &got, logger)
	if !slices.Equal(got, pulledRefs{"r.test/go@sha256:a"}) {
		t.Errorf("pulled %v, want only the accepted image by digest", got)
	}
	got = nil
	PullWarmImages(t.Context(), fakeWarmImages{err: errors.New("no database")}, &got, logger)
	if len(got) != 0 {
		t.Errorf("pulled %v without a list", got)
	}
}

type fakeImageHost map[string]error

func (f fakeImageHost) ImageOnHost(_ context.Context, ref string) (bool, error) {
	err, ok := f[ref]
	return ok && err == nil, err
}

func TestListSandboxImagesReportsWhatTheHostHolds(t *testing.T) {
	rt := &mockRuntime{sandboxImages: map[string]*si.SandboxImage{
		"held":    validSandboxImage("held", "r.test/held:1", "sha256:a"),
		"absent":  validSandboxImage("absent", "r.test/absent:1", "sha256:b"),
		"unknown": validSandboxImage("unknown", "r.test/unknown:1", "sha256:c"),
	}}
	rt.sandboxImages["absent"].Spec.Warm = true // asked for, not there yet
	svc := newEnvironmentService(&fakeEnvStore{}, rt)
	svc.SetImageHost(fakeImageHost{"r.test/held@sha256:a": nil, "r.test/unknown@sha256:c": errors.New("engine down")})
	views, err := svc.ListSandboxImages(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, v := range views {
		got[v.Name] = v.Warm
	}
	if len(got) != 3 || !got["held"] || got["absent"] || got["unknown"] {
		t.Errorf("warm = %v, want only the image the host holds", got)
	}
}
