package agents

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

type memServices struct {
	rows   map[string]TeamServiceRecord
	usedBy map[string][]string
}

func newMemServices() *memServices {
	return &memServices{rows: map[string]TeamServiceRecord{}, usedBy: map[string][]string{}}
}

func (m *memServices) GetTeamService(_ context.Context, tenantID, name string) (*TeamServiceRecord, error) {
	if r, ok := m.rows[tenantID+"/"+name]; ok {
		return &r, nil
	}
	return nil, nil
}

func (m *memServices) ListTeamServices(_ context.Context, tenantID string) ([]TeamServiceRecord, error) {
	var out []TeamServiceRecord
	for _, r := range m.rows {
		if r.TenantID == tenantID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b TeamServiceRecord) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (m *memServices) InsertTeamService(_ context.Context, r TeamServiceRecord) error {
	if _, ok := m.rows[r.TenantID+"/"+r.Name]; ok {
		return errServiceNameTaken
	}
	m.rows[r.TenantID+"/"+r.Name] = r
	return nil
}

func (m *memServices) UpdateTeamService(_ context.Context, r TeamServiceRecord, _ bool) (TeamServiceRecord, error) {
	if m.rows[r.TenantID+"/"+r.Name].Version != r.Version {
		return r, errServiceVersion
	}
	r.Version++
	m.rows[r.TenantID+"/"+r.Name] = r
	return r, nil
}

func (m *memServices) DeleteTeamService(_ context.Context, tenantID, name string) error {
	if used := m.usedBy[tenantID+"/"+name]; len(used) > 0 {
		return &serviceInUseError{Environments: used}
	}
	delete(m.rows, tenantID+"/"+name)
	return nil
}

func (m *memServices) SetServiceDownload(context.Context, string, string, string, string) error {
	return nil
}

func testTeamServices(t *testing.T, store *memServices, registry sandboximages.Registry) *TeamServices {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return NewTeamServices(store, registry, nil, box, authoringOn{}, logging.NewLoggerWithOutput(io.Discard))
}

func ptr[T any](v T) *T { return &v }

func serviceRequest() TeamServiceRequest {
	return TeamServiceRequest{
		Name: "billing-stub", Image: ptr("registry.example.com/team/billing:2.1"),
		Description: ptr("A stand-in for billing."), Usage: ptr("Call $BILLING_URL."),
		Port: ptr(8099), User: ptr("1000:1000"), Memory: ptr("256Mi"), StartSeconds: ptr(30),
		Env:       &map[string]string{"TOKEN": "{{password}}"},
		Variables: &map[string]string{"BILLING_URL": "http://localhost:8099", "BILLING_TOKEN": "{{password}}"},
		Volumes:   &[]string{"/data"}, Tmpfs: &[]string{"/tmp"},
	}
}

func TestTeamServicesCreateAndResolve(t *testing.T) {
	t.Parallel()
	store := newMemServices()
	s := testTeamServices(t, store, &consoleRegistryFake{cfg: sandboximages.ImageConfig{Digest: digestA, User: "0"}})
	ctx := context.Background()
	rec, err := s.Create(ctx, "t1", "u1", serviceRequest())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Digest != digestA || rec.Version != 1 {
		t.Fatalf("record %+v", rec)
	}
	catalog, err := s.Catalog(ctx, "t1", software.Default())
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := catalog.Resolve([]software.Selection{{Name: "custom/billing-stub"}, {Name: "postgresql"}})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(resolved.Services, func(i software.Item) bool { return i.Name == "custom/billing-stub" })
	item := resolved.Services[i]
	if item.Title() != "billing-stub" || item.Chosen.Tag != "registry.example.com/team/billing:2.1" ||
		item.Chosen.Digest != digestA || item.MemoryBytes != 256<<20 {
		t.Fatalf("item %+v", item)
	}
	if guide := resolved.Guide("pw", nil); !strings.Contains(guide, "BILLING_TOKEN=pw") || !strings.Contains(guide, "Call $BILLING_URL.") {
		t.Errorf("guide %s", guide)
	}
	other, err := s.Catalog(ctx, "t2", software.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.Entry("custom/billing-stub"); ok {
		t.Error("another tenant sees the service")
	}
}

// A port or a variable a catalogue entry uses clashes, as between two catalogue entries.
func TestTeamServicesClash(t *testing.T) {
	t.Parallel()
	s := testTeamServices(t, newMemServices(), &consoleRegistryFake{cfg: sandboximages.ImageConfig{Digest: digestA}})
	req := serviceRequest()
	req.Port = ptr(5432)
	req.Variables = &map[string]string{"REDIS_URL": "x"}
	if _, err := s.Create(context.Background(), "t1", "u1", req); err != nil {
		t.Fatal(err)
	}
	catalog, err := s.Catalog(context.Background(), "t1", software.Default())
	if err != nil {
		t.Fatal(err)
	}
	for other, want := range map[string]error{"postgresql": software.ErrPort, "redis": software.ErrVariable} {
		if _, err := catalog.Resolve([]software.Selection{{Name: "custom/billing-stub"}, {Name: other}}); !errors.Is(err, want) {
			t.Errorf("%s: %v", other, err)
		}
	}
}

func TestTeamServicesRefuse(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*TeamServiceRequest)
		field  string
	}{
		"name":              {func(r *TeamServiceRequest) { r.Name = "Billing Stub" }, "name"},
		"no description":    {func(r *TeamServiceRequest) { r.Description = ptr(" ") }, "description"},
		"no usage":          {func(r *TeamServiceRequest) { r.Usage = nil }, "usage"},
		"long usage":        {func(r *TeamServiceRequest) { r.Usage = ptr(strings.Repeat("é", 301)) }, "usage"},
		"no tag":            {func(r *TeamServiceRequest) { r.Image = ptr("team/billing") }, "image"},
		"latest":            {func(r *TeamServiceRequest) { r.Image = ptr("team/billing:latest") }, "image"},
		"no port":           {func(r *TeamServiceRequest) { r.Port = nil }, "port"},
		"high port":         {func(r *TeamServiceRequest) { r.Port = ptr(70000) }, "port"},
		"port twice":        {func(r *TeamServiceRequest) { r.AlsoPorts = &[]int{8099} }, "also_ports"},
		"no user":           {func(r *TeamServiceRequest) { r.User = nil }, "user"},
		"root":              {func(r *TeamServiceRequest) { r.User = ptr("0:0") }, "user"},
		"root group":        {func(r *TeamServiceRequest) { r.User = ptr("1000:0") }, "user"},
		"user by name":      {func(r *TeamServiceRequest) { r.User = ptr("postgres") }, "user"},
		"little memory":     {func(r *TeamServiceRequest) { r.Memory = ptr("1Mi") }, "memory"},
		"no memory":         {func(r *TeamServiceRequest) { r.Memory = ptr("much") }, "memory"},
		"slow start":        {func(r *TeamServiceRequest) { r.StartSeconds = ptr(3600) }, "start_seconds"},
		"root volume":       {func(r *TeamServiceRequest) { r.Volumes = &[]string{"/"} }, "volumes"},
		"proc volume":       {func(r *TeamServiceRequest) { r.Volumes = &[]string{"/proc/sys"} }, "volumes"},
		"relative tmpfs":    {func(r *TeamServiceRequest) { r.Tmpfs = &[]string{"tmp"} }, "tmpfs"},
		"dots":              {func(r *TeamServiceRequest) { r.Tmpfs = &[]string{"/tmp/../etc"} }, "tmpfs"},
		"folder twice":      {func(r *TeamServiceRequest) { r.Tmpfs = &[]string{"/data"} }, "tmpfs"},
		"key in env":        {func(r *TeamServiceRequest) { r.Env = &map[string]string{"K": "AKIAABCDEFGHIJKLMNOP"} }, "env"},
		"env name":          {func(r *TeamServiceRequest) { r.Env = &map[string]string{"A B": "x"} }, "env"},
		"key in variable":   {func(r *TeamServiceRequest) { r.Variables = &map[string]string{"K": "ghp_" + strings.Repeat("a", 36)} }, "variables"},
		"platform variable": {func(r *TeamServiceRequest) { r.Variables = &map[string]string{"HTTPS_PROXY": "x"} }, "variables"},
		"loader variable":   {func(r *TeamServiceRequest) { r.Variables = &map[string]string{"LD_PRELOAD": "x"} }, "variables"},
		"nul in command":    {func(r *TeamServiceRequest) { r.Command = &[]string{"a\x00"} }, "command"},
		"reference":         {func(r *TeamServiceRequest) { r.Image = ptr("not an image") }, "image"},
		"half a credential": {func(r *TeamServiceRequest) { r.Username = ptr(secretbox.Secret("u")) }, "password"},
	} {
		s := testTeamServices(t, newMemServices(), &consoleRegistryFake{cfg: sandboximages.ImageConfig{Digest: digestA}})
		req := serviceRequest()
		tc.change(&req)
		_, err := s.Create(context.Background(), "t1", "u1", req)
		var apiErr *api.APIError
		if !errors.As(err, &apiErr) || apiErr.Details["field"] != tc.field {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTeamServicesCredentialsAndDelete(t *testing.T) {
	t.Parallel()
	store := newMemServices()
	registry := &consoleRegistryFake{cfg: sandboximages.ImageConfig{Digest: digestA}}
	s := testTeamServices(t, store, registry)
	ctx := context.Background()
	req := serviceRequest()
	req.Username, req.Password = ptr(secretbox.Secret("robot")), ptr(secretbox.Secret(registryPassword))
	rec, err := s.Create(ctx, "t1", "u1", req)
	if err != nil {
		t.Fatal(err)
	}
	if rec.SealedCredentials == "" || strings.Contains(rec.SealedCredentials, registryPassword) {
		t.Fatal("credentials are not sealed")
	}
	// A stored credential is only sent to the registry it was entered for.
	_, err = s.Update(ctx, "t1", "u2", "billing-stub", TeamServiceRequest{Image: ptr("other.example.com/x:1"), Version: 1})
	var apiErr *api.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != errCodeCredentialRequired {
		t.Fatal(err)
	}
	updated, err := s.Update(ctx, "t1", "u2", "billing-stub", TeamServiceRequest{Memory: ptr("512Mi"), Version: 1})
	if err != nil || updated.Spec.Memory != "512Mi" || updated.Spec.Port != 8099 || updated.Version != 2 {
		t.Fatalf("update %+v %v", updated, err)
	}
	if _, err = s.Update(ctx, "t1", "u2", "billing-stub", TeamServiceRequest{Version: 1}); !errors.Is(err, errServiceVersion) {
		t.Error("stale version", err)
	}
	if err = s.Delete(ctx, "t2", "billing-stub"); !errors.Is(err, ErrNotFound) {
		t.Error("another tenant deletes", err)
	}
	store.usedBy["t1/billing-stub"] = []string{"shop"}
	var inUse *serviceInUseError
	if err = s.Delete(ctx, "t1", "billing-stub"); !errors.As(err, &inUse) {
		t.Error(err)
	}
}
