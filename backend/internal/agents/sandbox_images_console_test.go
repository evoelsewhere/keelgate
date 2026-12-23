package agents

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	si "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/token"
)

const registryPassword = "s3cret-registry-password"

var (
	digestA = "sha256:" + strings.Repeat("a", 64)
	digestB = "sha256:" + strings.Repeat("b", 64)
)

// memImages keeps image rows as the store does.
type memImages struct {
	rows   map[string]sandboximages.Record
	usedBy map[string][]string
}

func newMemImages() *memImages {
	return &memImages{rows: map[string]sandboximages.Record{}, usedBy: map[string][]string{}}
}

func (m *memImages) Get(_ context.Context, tenantID, name string) (*sandboximages.Record, error) {
	if r, ok := m.rows[tenantID+"/"+name]; ok {
		return &r, nil
	}
	return nil, nil
}

func (m *memImages) Put(_ context.Context, r sandboximages.Record) error {
	if m.rows[r.TenantID+"/"+r.Name].Origin == sandboximages.OriginConsole {
		return sandboximages.ErrNameHeld
	}
	m.rows[r.TenantID+"/"+r.Name] = r
	return nil
}

func (m *memImages) Delete(_ context.Context, tenantID, name string) error {
	if m.rows[tenantID+"/"+name].Origin == "" {
		delete(m.rows, tenantID+"/"+name)
	}
	return nil
}

func (m *memImages) List(_ context.Context, tenantID string) ([]sandboximages.Record, error) {
	var out []sandboximages.Record
	for _, r := range m.rows {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memImages) InsertConsole(_ context.Context, r sandboximages.Record) error {
	if _, ok := m.rows[r.TenantID+"/"+r.Name]; ok {
		return errImageNameTaken
	}
	m.rows[r.TenantID+"/"+r.Name] = r
	return nil
}

func (m *memImages) UpdateConsole(_ context.Context, r sandboximages.Record, _ bool) (sandboximages.Record, error) {
	if m.rows[r.TenantID+"/"+r.Name].Version != r.Version {
		return r, errImageVersion
	}
	r.Version++
	r.DownloadError = ""
	m.rows[r.TenantID+"/"+r.Name] = r
	return r, nil
}

func (m *memImages) DeleteConsole(_ context.Context, tenantID, name string) error {
	if envs := m.usedBy[tenantID+"/"+name]; len(envs) > 0 {
		return &imageInUseError{Environments: envs}
	}
	delete(m.rows, tenantID+"/"+name)
	return nil
}

func (m *memImages) SetDownload(_ context.Context, tenantID, name, _, problem string) error {
	r := m.rows[tenantID+"/"+name]
	r.DownloadError = problem
	m.rows[tenantID+"/"+name] = r
	return nil
}

// consoleRegistryFake answers for every reference, and keeps what it was sent.
type consoleRegistryFake struct {
	cfg   sandboximages.ImageConfig
	err   error
	auths []string
}

func (f *consoleRegistryFake) Read(_ context.Context, _ string, auth []byte) (sandboximages.ImageConfig, error) {
	f.auths = append(f.auths, string(auth))
	return f.cfg, f.err
}

type consolePullerFake struct {
	held  bool
	err   error
	refs  []string
	auths [][]string
}

func (f *consolePullerFake) PrefetchImageThen(ctx context.Context, ref string, auths []string, then func(context.Context, error)) {
	f.refs, f.auths = append(f.refs, ref), append(f.auths, auths)
	then(ctx, f.err)
}

func (f *consolePullerFake) ImageOnHost(context.Context, string) (bool, error) { return f.held, nil }

type authoringOn map[string]bool

func (a authoringOn) APIAuthoringEnabled(tenantID string) bool { return !a[tenantID] }

type imageAPI struct {
	t        *testing.T
	store    *memImages
	registry *consoleRegistryFake
	puller   *consolePullerFake
	service  *ConsoleImages
	locked   authoringOn
	mux      *api.Mux
	logs     *bytes.Buffer
}

func newImageAPI(t *testing.T) *imageAPI {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := &imageAPI{t: t, store: newMemImages(), puller: &consolePullerFake{}, locked: authoringOn{}, logs: &bytes.Buffer{},
		registry: &consoleRegistryFake{cfg: sandboximages.ImageConfig{Digest: digestA, User: "100", Labels: map[string]string{si.BaseLabel: "1.4"}}}}
	logger := logging.NewLoggerWithOutput(a.logs)
	a.service = NewConsoleImages(a.store, a.registry, a.puller, box, a.locked, logger)
	c := &Controller{logger: logger}
	c.SetConsoleImages(a.service)
	a.mux = api.NewMux(t.Context(), logger)
	c.bootImageWrites(a.mux)
	return a
}

func (a *imageAPI) call(tenant, method, path, body string) (int, map[string]any) {
	a.t.Helper()
	ctx := token.WithClaims(a.t.Context(), &token.PlatformClaims{Keelgate: token.KeelgateClaims{TenantID: tenant}})
	claims, _ := token.ClaimsFromContext(ctx)
	claims.Subject = "person-1"
	w := httptest.NewRecorder()
	a.mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	if strings.Contains(w.Body.String(), registryPassword) || strings.Contains(a.logs.String(), registryPassword) {
		a.t.Fatalf("%s %s: the password is in the response or the log: %s %s", method, path, w.Body, a.logs)
	}
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			a.t.Fatalf("decode %s: %v", w.Body, err)
		}
	}
	return w.Code, out
}

const privateImage = `{"name":"go","image":"ghcr.io/acme/go:1","username":"bot","password":"` + registryPassword + `"}`

func TestConsoleImages_CreateStoresSealedCredentialsAndDownloads(t *testing.T) {
	a := newImageAPI(t)
	status, body := a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	if status != http.StatusCreated || body["digest"] != digestA || body["valid"] != true || body["version"] != float64(1) {
		t.Fatalf("create = %d %v", status, body)
	}
	rec := a.store.rows["acme/go"]
	if rec.Origin != "console" || rec.RegistryHost != "ghcr.io" || !secretbox.Sealed([]byte(rec.SealedCredentials)) {
		t.Errorf("row = %+v", rec)
	}
	if !slices.Equal(a.puller.refs, []string{"ghcr.io/acme/go@" + digestA}) || len(a.puller.auths[0]) != 2 {
		t.Errorf("downloads = %v with %d credentials", a.puller.refs, len(a.puller.auths))
	}

	// Another tenant neither reaches it nor is blocked by its name.
	if status, _ := a.call("other", http.MethodDelete, "/api/v1/sandbox-images/go", ""); status != http.StatusNotFound {
		t.Errorf("another tenant's delete = %d", status)
	}
	if status, _ := a.call("other", http.MethodPost, "/api/v1/sandbox-images", privateImage); status != http.StatusCreated {
		t.Errorf("another tenant's create = %d", status)
	}
	status, body = a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	if status != http.StatusConflict || body["code"] != "resource_already_exists" {
		t.Errorf("second create = %d %v", status, body)
	}
}

func TestConsoleImages_RefusalsSaveNothing(t *testing.T) {
	echo := fmt.Errorf("%w: refused Basic %s", sandboximages.ErrPullAuth, base64.StdEncoding.EncodeToString([]byte("bot:"+registryPassword)))
	for _, tc := range []struct {
		name, body, code string
		status           int
		registry         func(*consoleRegistryFake)
	}{
		{"wrong user", privateImage, errCodeRegistryAuth, 422, func(f *consoleRegistryFake) { f.err = echo }},
		{"registry down", privateImage, errCodeRegistryUnreachable, 422, func(f *consoleRegistryFake) { f.err = errors.New("echo " + registryPassword) }},
		{"root image", privateImage, errCodeImageNotUsable, 422, func(f *consoleRegistryFake) { f.cfg.User = "0" }},
		{"builtin name", `{"name":"keelgate-go","image":"ghcr.io/acme/go:1"}`, "resource_already_exists", 409, nil},
		{"bad name", `{"name":"Go","image":"ghcr.io/acme/go:1"}`, "validation_failed", 400, nil},
		{"half a credential", `{"name":"go","image":"ghcr.io/acme/go:1","username":"bot"}`, "validation_failed", 400, nil},
		{"no image", `{"name":"go"}`, "validation_failed", 400, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newImageAPI(t)
			if tc.registry != nil {
				tc.registry(a.registry)
			}
			status, body := a.call("acme", http.MethodPost, "/api/v1/sandbox-images", tc.body)
			if status != tc.status || body["code"] != tc.code || len(a.store.rows) != 0 {
				t.Errorf("= %d %v, %d rows", status, body, len(a.store.rows))
			}
		})
	}
}

func TestConsoleImages_ChangeKeepsCredentialsForTheirRegistryOnly(t *testing.T) {
	a := newImageAPI(t)
	a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	sealed := a.store.rows["acme/go"].SealedCredentials

	status, body := a.call("acme", http.MethodPatch, "/api/v1/sandbox-images/go", `{"version":1,"image":"ghcr.io/acme/go:2"}`)
	if status != http.StatusOK || body["version"] != float64(2) || a.store.rows["acme/go"].SealedCredentials != sealed {
		t.Fatalf("same registry = %d %v", status, body)
	}
	if last := a.registry.auths[len(a.registry.auths)-1]; !strings.Contains(last, registryPassword) {
		t.Errorf("the check of the new reference was sent %q", last)
	}
	reads := len(a.registry.auths)
	status, body = a.call("acme", http.MethodPatch, "/api/v1/sandbox-images/go", `{"version":2,"image":"evil.example.com/acme/go:2"}`)
	if status != http.StatusUnprocessableEntity || body["code"] != errCodeCredentialRequired || len(a.registry.auths) != reads {
		t.Errorf("another registry = %d %v, registry read %d times", status, body, len(a.registry.auths)-reads)
	}
	status, body = a.call("acme", http.MethodPatch, "/api/v1/sandbox-images/go", `{"version":1,"description":"x"}`)
	if status != http.StatusConflict || body["code"] != "conflict" {
		t.Errorf("stale version = %d %v", status, body)
	}
	// Both "" remove them.
	status, _ = a.call("acme", http.MethodPatch, "/api/v1/sandbox-images/go",
		`{"version":2,"image":"quay.io/acme/go:2","username":"","password":""}`)
	if rec := a.store.rows["acme/go"]; status != http.StatusOK || rec.SealedCredentials != "" || rec.RegistryHost != "quay.io" {
		t.Errorf("anonymous = %d %+v", status, rec)
	}
}

func TestConsoleImages_RecheckKeepsThePinnedDigestDuringAnOutage(t *testing.T) {
	a := newImageAPI(t)
	a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	a.registry.err = errors.New("down, " + registryPassword)
	status, body := a.call("acme", http.MethodPost, "/api/v1/sandbox-images/go/check", "")
	if status != http.StatusOK || body["digest"] != digestA || body["valid"] != true || body["read_problem"] != "down, [redacted]" {
		t.Errorf("outage = %d %v", status, body)
	}
	a.registry.err, a.registry.cfg.Digest = nil, digestB
	status, body = a.call("acme", http.MethodPost, "/api/v1/sandbox-images/go/check", "")
	if status != http.StatusOK || body["digest"] != digestB {
		t.Errorf("moved tag = %d %v", status, body)
	}
}

func TestConsoleImages_FilesAndConsoleLeaveEachOtherAlone(t *testing.T) {
	a := newImageAPI(t)
	a.call("acme", http.MethodPost, "/api/v1/sandbox-images", `{"name":"mine","image":"ghcr.io/acme/go:1"}`)
	applier := sandboximages.NewApplier(a.store, a.registry, nil)
	spec, _ := json.Marshal(si.Spec{Image: "ghcr.io/acme/file:1"})
	res, err := applier.Apply(t.Context(), declarative.Item{TenantID: "acme", Name: "mine", UID: "u", Spec: spec})
	if err != nil || res.Outcome != declarative.OutcomeNameConflict {
		t.Errorf("apply over a console image = %+v, %v", res, err)
	}
	// An apply of an empty directory prunes what List returns.
	if listed, err := applier.List(t.Context(), "acme"); err != nil || len(listed) != 0 {
		t.Errorf("List = %v, %v", listed, err)
	}
	if err := applier.Delete(t.Context(), "acme", "mine"); err != nil {
		t.Fatal(err)
	}
	if a.store.rows["acme/mine"].Spec.Image != "ghcr.io/acme/go:1" {
		t.Errorf("row = %+v", a.store.rows["acme/mine"])
	}

	if _, err := applier.Apply(t.Context(), declarative.Item{TenantID: "acme", Name: "declared", UID: "u", Spec: spec}); err != nil {
		t.Fatal(err)
	}
	status, body := a.call("acme", http.MethodPost, "/api/v1/sandbox-images", `{"name":"declared","image":"ghcr.io/acme/go:1"}`)
	if status != http.StatusConflict || body["code"] != "managed_by_resource" {
		t.Errorf("create over a file image = %d %v", status, body)
	}
	for _, req := range [][2]string{{http.MethodPatch, "declared"}, {http.MethodDelete, "declared"}, {http.MethodDelete, "keelgate-base"}} {
		status, body = a.call("acme", req[0], "/api/v1/sandbox-images/"+req[1], `{"version":1}`)
		if status != http.StatusConflict || body["code"] != "managed_by_resource" {
			t.Errorf("%s %s = %d %v", req[0], req[1], status, body)
		}
	}
}

func TestConsoleImages_DeleteAndLockedTenant(t *testing.T) {
	a := newImageAPI(t)
	a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	a.store.usedBy["acme/go"] = []string{"backend"}
	status, body := a.call("acme", http.MethodDelete, "/api/v1/sandbox-images/go", "")
	details, _ := body["details"].(map[string]any)
	if status != http.StatusConflict || body["code"] != errCodeImageInUse || fmt.Sprint(details["environments"]) != "[backend]" {
		t.Errorf("in use = %d %v", status, body)
	}
	a.locked["acme"] = true
	for _, req := range [][2]string{
		{http.MethodPost, ""}, {http.MethodPost, "/check"}, {http.MethodPatch, "/go"}, {http.MethodPost, "/go/check"}, {http.MethodDelete, "/go"},
	} {
		status, body = a.call("acme", req[0], "/api/v1/sandbox-images"+req[1], privateImage)
		if status != http.StatusForbidden || body["code"] != "api_authoring_disabled" {
			t.Errorf("%s %s in a locked tenant = %d %v", req[0], req[1], status, body)
		}
	}
	a.locked["acme"], a.store.usedBy["acme/go"] = false, nil
	if status, _ := a.call("acme", http.MethodDelete, "/api/v1/sandbox-images/go", ""); status != http.StatusNoContent {
		t.Errorf("delete = %d", status)
	}
}

func TestConsoleImages_DownloadAgainBeforeAStart(t *testing.T) {
	a := newImageAPI(t)
	a.puller.err = errors.New("pull failed for " + registryPassword)
	a.call("acme", http.MethodPost, "/api/v1/sandbox-images", privateImage)
	if got := a.store.rows["acme/go"].DownloadError; got != "pull failed for [redacted]" {
		t.Errorf("download error = %q", got)
	}
	a.puller.refs, a.puller.err = nil, nil
	a.puller.held = true
	a.service.Prepare(t.Context(), "acme", "go")
	if len(a.puller.refs) != 0 {
		t.Errorf("downloaded a held image: %v", a.puller.refs)
	}
	a.puller.held = false
	a.service.Prepare(t.Context(), "acme", "go")
	if len(a.puller.refs) != 1 || len(a.puller.auths[len(a.puller.auths)-1]) != 2 || a.store.rows["acme/go"].DownloadError != "" {
		t.Errorf("downloads = %v, error %q", a.puller.refs, a.store.rows["acme/go"].DownloadError)
	}
}

func (f *fakeDriver) PrefetchImageThen(ctx context.Context, ref string, auths []string, _ func(context.Context, error)) {
	f.PrefetchImage(ctx, ref, auths)
}
