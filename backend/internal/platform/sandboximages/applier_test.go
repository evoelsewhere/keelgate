package sandboximages

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	siv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

type memStore map[string]Record

func (m memStore) Get(_ context.Context, tenantID, name string) (*Record, error) {
	if r, ok := m[tenantID+"/"+name]; ok {
		return &r, nil
	}
	return nil, nil
}
func (m memStore) Put(_ context.Context, r Record) error { m[r.TenantID+"/"+r.Name] = r; return nil }
func (m memStore) Delete(_ context.Context, tenantID, name string) error {
	delete(m, tenantID+"/"+name)
	return nil
}
func (m memStore) List(_ context.Context, tenantID string) ([]Record, error) {
	var out []Record
	for _, r := range m {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	return out, nil
}

type fakeRegistry struct {
	cfg  ImageConfig
	err  error
	ref  string
	auth []byte
}

func (f *fakeRegistry) Read(_ context.Context, ref string, auth []byte) (ImageConfig, error) {
	f.ref, f.auth = ref, auth
	return f.cfg, f.err
}

func item(name, image string) declarative.Item {
	spec, _ := json.Marshal(siv1.Spec{Image: image})
	return declarative.Item{TenantID: "acme", Namespace: "keelgate-tenant-acme", Name: name, UID: "u-" + name, Generation: 2, Spec: spec}
}

func goodImage() ImageConfig {
	return ImageConfig{Digest: "sha256:aaa", User: "100:100", Labels: map[string]string{siv1.BaseLabel: "1.4"}}
}

func TestApplyAcceptsAnImageBuiltOnTheBase(t *testing.T) {
	store, reg := memStore{}, &fakeRegistry{cfg: goodImage()}
	a := NewApplier(store, reg, nil)
	it := item("golang", "ghcr.io/acme/go:1")
	it.Secret = []byte(`{"auths":{}}`)
	res, err := a.Apply(t.Context(), it)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != declarative.OutcomeProjected || !res.Ready || res.ID != "ghcr.io/acme/go@sha256:aaa" {
		t.Errorf("result = %+v", res)
	}
	if reg.ref != "ghcr.io/acme/go:1" || string(reg.auth) != `{"auths":{}}` {
		t.Errorf("registry read %q with %q", reg.ref, reg.auth)
	}
	rec := store["acme/golang"]
	if !rec.SandboxImage().Valid() || rec.SandboxImage().PinnedRef() != "ghcr.io/acme/go@sha256:aaa" || rec.Status.ObservedGeneration != 2 {
		t.Errorf("record = %+v", rec)
	}
}

func TestApplyRejectsWhatIsNotBuiltOnTheBase(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cfg    ImageConfig
		reason string
	}{
		{"root", ImageConfig{Digest: "sha256:x", User: "", Labels: map[string]string{siv1.BaseLabel: "1"}}, siv1.ReasonWrongUser},
		{"no label", ImageConfig{Digest: "sha256:x", User: "100"}, siv1.ReasonMissingBaseLabel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := memStore{}
			res, err := NewApplier(store, &fakeRegistry{cfg: tc.cfg}, nil).Apply(t.Context(), item("img", "ghcr.io/acme/x:1"))
			if err != nil || res.Outcome != declarative.OutcomeInvalid || res.Message == "" {
				t.Fatalf("result = %+v, %v", res, err)
			}
			img := store["acme/img"].SandboxImage()
			if !img.Rejected() || img.Valid() || img.Problem() != res.Message {
				t.Errorf("record = %+v", store["acme/img"])
			}
		})
	}
}

func TestRegistryOutage(t *testing.T) {
	store, reg := memStore{}, &fakeRegistry{cfg: goodImage()}
	a := NewApplier(store, reg, nil)
	if _, err := a.Apply(t.Context(), item("img", "ghcr.io/acme/x:1")); err != nil {
		t.Fatal(err)
	}
	// An accepted image stays in service on its pinned digest.
	reg.err = errors.New("registry down")
	res, _ := a.Apply(t.Context(), item("img", "ghcr.io/acme/x:1"))
	if res.Outcome != declarative.OutcomeProjected || !res.Ready || res.ID != "ghcr.io/acme/x@sha256:aaa" {
		t.Errorf("outage on an accepted image = %+v", res)
	}
	// A new reference has not been read: it is pending, and unusable.
	res, _ = a.Apply(t.Context(), item("img", "ghcr.io/acme/x:2"))
	if res.Outcome != declarative.OutcomePending || store["acme/img"].SandboxImage().Valid() {
		t.Errorf("outage on a new reference = %+v, valid %v", res, store["acme/img"].SandboxImage().Valid())
	}
	// A first read that fails is pending with the registry error recorded.
	res, _ = NewApplier(memStore{}, reg, nil).Apply(t.Context(), item("fresh", "ghcr.io/acme/y:1"))
	if res.Outcome != declarative.OutcomePending {
		t.Errorf("first read failed: %+v", res)
	}
	// A rejection survives an outage.
	store2 := memStore{}
	rej := NewApplier(store2, &fakeRegistry{cfg: ImageConfig{User: "0"}}, nil)
	_, _ = rej.Apply(t.Context(), item("img", "ghcr.io/acme/z:1"))
	rej.registry = &fakeRegistry{err: errors.New("down")}
	res, _ = rej.Apply(t.Context(), item("img", "ghcr.io/acme/z:1"))
	if res.Outcome != declarative.OutcomeInvalid {
		t.Errorf("a rejection did not survive an outage: %+v", res)
	}
}

func TestPullAuthFailureIsNamed(t *testing.T) {
	store := memStore{}
	res, _ := NewApplier(store, &fakeRegistry{err: fmt.Errorf("%w: refused", ErrPullAuth)}, nil).Apply(t.Context(), item("img", "ghcr.io/acme/x:1"))
	c := store["acme/img"].Status.Conditions
	if res.Outcome != declarative.OutcomePending || len(c) != 1 || c[0].Reason != ReasonPullSecretError {
		t.Errorf("result = %+v, conditions = %+v", res, c)
	}
}

func TestApplyRefusals(t *testing.T) {
	a := NewApplier(memStore{}, &fakeRegistry{cfg: goodImage()}, nil)
	for _, name := range []string{"keelgate-base", "keelgate-go", "keelgate-python", "keelgate-node"} {
		res, _ := a.Apply(t.Context(), item(name, "ghcr.io/acme/x:1"))
		if res.Outcome != declarative.OutcomeNameConflict {
			t.Errorf("%s: result = %+v, want NameConflict: the platform provides it", name, res)
		}
	}
	bad := item("img", "")
	if res, _ := a.Apply(t.Context(), bad); res.Outcome != declarative.OutcomeInvalid {
		t.Errorf("an image with no reference = %+v", res)
	}
	notJSON := item("img", "x")
	notJSON.Spec = []byte(`[]`)
	if res, _ := a.Apply(t.Context(), notJSON); res.Outcome != declarative.OutcomeInvalid {
		t.Errorf("a spec of the wrong shape = %+v", res)
	}
}

func TestDeleteAndList(t *testing.T) {
	store := memStore{}
	a := NewApplier(store, &fakeRegistry{cfg: goodImage()}, nil)
	for _, n := range []string{"a", "b"} {
		if _, err := a.Apply(t.Context(), item(n, "ghcr.io/acme/"+n+":1")); err != nil {
			t.Fatal(err)
		}
	}
	items, _ := a.List(t.Context(), "acme")
	names := []string{items[0].Name, items[1].Name}
	slices.Sort(names)
	if !slices.Equal(names, []string{"a", "b"}) || items[0].UID == "" {
		t.Errorf("List = %+v", items)
	}
	if other, _ := a.List(t.Context(), "other"); len(other) != 0 {
		t.Errorf("another tenant's list = %+v", other)
	}
	if err := a.Delete(t.Context(), "acme", "a"); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(t.Context(), "acme", "a"); err != nil {
		t.Errorf("deleting a missing image: %v", err)
	}
	if len(store) != 1 {
		t.Errorf("records left = %d", len(store))
	}
}

func TestAuthenticatorsMatchTheRegistry(t *testing.T) {
	cfg := []byte(`{"auths":{"https://ghcr.io":{"username":"u","password":"p"},"docker.io":{"auth":"dTpw"}}}`)
	got, err := authenticators(cfg, "ghcr.io")
	if err != nil || len(got) != 2 {
		t.Fatalf("authenticators = %d, %v: want the ghcr.io credential and the anonymous one", len(got), err)
	}
	if got, _ := authenticators(cfg, "index.docker.io"); len(got) != 2 {
		t.Errorf("the docker.io credential was not matched: %d", len(got))
	}
	if _, err := authenticators([]byte("nope"), "ghcr.io"); !errors.Is(err, ErrPullAuth) {
		t.Errorf("a broken config: %v", err)
	}
	if got, _ := authenticators(nil, "ghcr.io"); len(got) != 1 {
		t.Errorf("no config = %d authenticators, want the anonymous one", len(got))
	}
}

// fakePuller records the background pulls.
type fakePuller map[string][]string

func (f fakePuller) PrefetchImage(_ context.Context, ref string, auths []string) { f[ref] = auths }

func TestApplyPullsWarmAndPrivateImages(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	pinned := "ghcr.io/acme/go@" + digest
	good := goodImage()
	good.Digest = digest
	secret := []byte(`{"auths":{"https://ghcr.io":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("bot:pw")) + `"},"quay.io":{"username":"other","password":"x"}}}`)
	for _, tc := range []struct {
		name   string
		warm   bool
		secret []byte
		cfg    ImageConfig
		want   int // credentials handed to the engine, the anonymous one included; 0 is no pull
	}{
		{"a plain image waits for its first sandbox", false, nil, good, 0},
		{"a warm image", true, nil, good, 1},
		{"a private image", false, secret, good, 2},
		{"a rejected image", true, secret, ImageConfig{Digest: digest, User: "0"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			puller := fakePuller{}
			it := item("golang", "ghcr.io/acme/go:1")
			it.Spec, _ = json.Marshal(siv1.Spec{Image: "ghcr.io/acme/go:1", Warm: tc.warm})
			it.Secret = tc.secret
			if _, err := NewApplier(memStore{}, &fakeRegistry{cfg: tc.cfg}, puller).Apply(t.Context(), it); err != nil {
				t.Fatal(err)
			}
			auths, pulled := puller[pinned]
			if pulled != (tc.want > 0) || len(auths) != tc.want {
				t.Fatalf("pulls = %v, want %d credentials", puller, tc.want)
			}
			if tc.want == 0 {
				return
			}
			if auths[len(auths)-1] != "" {
				t.Errorf("the last try = %q, want the anonymous one", auths[len(auths)-1])
			}
			if tc.secret == nil {
				return
			}
			raw, err := base64.URLEncoding.DecodeString(auths[0])
			if err != nil {
				t.Fatal(err)
			}
			var got engineAuth
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if want := (engineAuth{Username: "bot", Password: "pw", ServerAddress: "ghcr.io"}); got != want {
				t.Errorf("credentials = %+v, want %+v", got, want)
			}
		})
	}
}
