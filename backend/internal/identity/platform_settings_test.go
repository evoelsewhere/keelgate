package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/api"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/routescopes"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

type memorySettings struct{ rows map[string]PlatformSetting }

func (m *memorySettings) Settings(context.Context) (map[string]PlatformSetting, error) {
	return m.rows, nil
}

func (m *memorySettings) Write(ctx context.Context, change SettingChange, record func(context.Context, PlatformSetting, PlatformSetting) error) (PlatformSetting, error) {
	before := m.rows[change.Key]
	before.Key = change.Key
	if change.Version != nil && *change.Version != before.Version {
		return PlatformSetting{}, ErrSettingVersion
	}
	if sameJSON(before.Value, change.Value) {
		return before, nil
	}
	after := before
	after.Value, after.Version, after.UpdatedBy = change.Value, before.Version+1, change.Actor
	m.rows[change.Key] = after
	return after, record(ctx, before, after)
}

// memoryAssets keeps the stored files and the names of the last theme.
type memoryAssets struct {
	stored map[string]ThemeAsset
	used   []string
}

func (m *memoryAssets) Save(ctx context.Context, asset ThemeAsset, _ string, record func(context.Context) error) error {
	if _, ok := m.stored[asset.Name]; ok {
		return nil
	}
	m.stored[asset.Name] = asset
	return record(ctx)
}

func (m *memoryAssets) Use(_ context.Context, names []string) error {
	m.used = names
	return nil
}

func (m *memoryAssets) Asset(_ context.Context, name string) (ThemeAsset, error) {
	asset, ok := m.stored[name]
	if !ok {
		return ThemeAsset{}, ErrThemeAssetUnknown
	}
	return asset, nil
}

type fakePlatformTenants struct {
	ids      []string
	managing string
	locked   bool
}

func (f fakePlatformTenants) TenantIDs() []string             { return f.ids }
func (f fakePlatformTenants) ManagesPlatform(id string) bool  { return id == f.managing }
func (f fakePlatformTenants) APIAuthoringEnabled(string) bool { return !f.locked }

func testPlatformSettings(tenants fakePlatformTenants, file platformsettings.Values) (*PlatformSettings, *[]events.Event) {
	var published []events.Event
	return NewPlatformSettings(&memorySettings{rows: map[string]PlatformSetting{}}, &memoryAssets{stored: map[string]ThemeAsset{}}, tenants,
		func() (platformsettings.Values, error) { return file, nil },
		func(_ context.Context, e events.Event) error {
			published = append(published, e)
			return nil
		}), &published
}

// The only tenant manages the platform, and with several the one whose file says so.
func TestPlatformSettingsTenantRule(t *testing.T) {
	for name, tc := range map[string]struct {
		tenants fakePlatformTenants
		tenant  string
		allowed bool
	}{
		"only tenant":             {fakePlatformTenants{ids: []string{"a"}}, "a", true},
		"not in the registry":     {fakePlatformTenants{ids: []string{"a"}}, "b", false},
		"several, none marked":    {fakePlatformTenants{ids: []string{"a", "b"}}, "a", false},
		"several, the marked one": {fakePlatformTenants{ids: []string{"a", "b"}, managing: "b"}, "b", true},
		"several, another one":    {fakePlatformTenants{ids: []string{"a", "b"}, managing: "b"}, "a", false},
		"no tenants":              {fakePlatformTenants{}, "a", false},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := testPlatformSettings(tc.tenants, platformsettings.Values{})
			ctx := context.Background()
			_, listErr := svc.List(ctx, tc.tenant)
			_, putErr := svc.Put(ctx, tc.tenant, "u", platformsettings.KeyEventRetentionDays, json.RawMessage("5"), 0)
			_, resetErr := svc.Reset(ctx, tc.tenant, "u", platformsettings.KeyEventRetentionDays)
			for _, err := range []error{listErr, putErr, resetErr} {
				if errors.Is(err, ErrNotPlatformTenant) == tc.allowed {
					t.Errorf("error = %v, want allowed = %v", err, tc.allowed)
				}
			}
		})
	}
}

func TestPlatformSettingsBounds(t *testing.T) {
	size := func(def, largest string) string {
		return `{"default":{"cpu":"1","memory":"` + def + `","disk":"1Gi"},"max":{"cpu":"2","memory":"` + largest + `","disk":"1Gi"}}`
	}
	for _, tc := range []struct {
		key, value string
		ok         bool
	}{
		{"product_name", `"Acme & Co.'s Agents"`, true},
		{"product_name", `""`, false},
		{"product_name", `"<b>"`, false},
		{"product_name", `"` + strings.Repeat("a", 41) + `"`, false},
		{"product_name", `7`, false},
		{"product_name", `null`, false},
		{"event_retention_days", `1`, true},
		{"event_retention_days", `3650`, true},
		{"event_retention_days", `0`, false},
		{"event_retention_days", `3651`, false},
		{"event_retention_days", `1.5`, false},
		{"run_record_days", `0`, true},
		{"run_record_days", `7`, true},
		{"run_record_days", `3650`, true},
		{"run_record_days", `6`, false},
		{"run_record_days", `-1`, false},
		{"run_record_days", `3651`, false},
		{"run_record_days", `7.5`, false},
		{"run_record_days", `null`, false},
		{"environment_sizes", size("1Gi", "2Gi"), true},
		{"environment_sizes", size("3Gi", "2Gi"), false},
		{"environment_sizes", size("", "2Gi"), false},
		{"environment_sizes", size("lots", "2Gi"), false},
		{"theme", `"productName: Acme"`, true},
		{"theme", `""`, false},
		{"theme", `"` + strings.Repeat("a", platformsettings.MaxThemeBytes+1) + `"`, false},
	} {
		svc, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}}, platformsettings.Values{})
		_, err := svc.Put(context.Background(), "a", "u", tc.key, json.RawMessage(tc.value), 0)
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, platformsettings.ErrInvalid)) {
			t.Errorf("Put(%s, %.60s) = %v, want ok = %v", tc.key, tc.value, err, tc.ok)
		}
	}
}

// A value in a file is shown, refused on both writes and left out of what the services get.
func TestPlatformSettingsFileWins(t *testing.T) {
	svc, published := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}}, platformsettings.Values{})
	ctx := context.Background()
	for key, value := range map[string]string{"product_name": `"Console"`, "event_retention_days": `7`} {
		if _, err := svc.Put(ctx, "a", "u", key, json.RawMessage(value), 0); err != nil {
			t.Fatal(err)
		}
	}
	svc.operator = func() (platformsettings.Values, error) {
		return platformsettings.Values{ProductName: "From File"}, nil
	}

	views, err := svc.List(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if views[0].Value != "From File" || views[0].Source != "file" || views[2].Value != 7 || views[2].Source != "console" ||
		views[3].Source != "default" || views[1].Value != nil {
		t.Errorf("views = %+v", views)
	}
	_, putErr := svc.Put(ctx, "a", "u", "product_name", json.RawMessage(`"Other"`), 1)
	_, resetErr := svc.Reset(ctx, "a", "u", "product_name")
	if !errors.Is(putErr, ErrSettingFromFile) || !errors.Is(resetErr, ErrSettingFromFile) {
		t.Errorf("writes of a file value = %v, %v", putErr, resetErr)
	}
	saved, err := svc.Saved(ctx)
	if err != nil || !reflect.DeepEqual(saved, platformsettings.Values{EventRetentionDays: 7}) {
		t.Errorf("Saved() = %+v, %v, want the days only", saved, err)
	}
	appearance, err := svc.Appearance(ctx)
	if err != nil || appearance.ProductName != "From File" || appearance.ProductNameSource != "file" || appearance.Theme != nil {
		t.Errorf("Appearance() = %+v, %v", appearance, err)
	}
	if len(*published) != 2 {
		t.Errorf("%d events, want the two writes before the file", len(*published))
	}
}

// Each change records an event with the old and new value. A theme is in it as its hash only.
func TestPlatformSettingsEvents(t *testing.T) {
	svc, published := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}}, platformsettings.Values{})
	ctx := context.Background()
	const theme = "productName: Secretive"
	if _, err := svc.Put(ctx, "a", "u", "theme", json.RawMessage(`"`+theme+`"`), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reset(ctx, "a", "u", "theme"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reset(ctx, "a", "u", "theme"); err != nil {
		t.Fatal(err)
	}
	var types []events.Type
	for _, e := range *published {
		types = append(types, e.Type)
		body, err := json.Marshal(e.Entity)
		if err != nil || strings.Contains(string(body), "Secretive") || !strings.Contains(string(body), themeHash(theme)) {
			t.Errorf("entity = %s, %v, want the hash and not the theme", body, err)
		}
	}
	if !slices.Equal(types, []events.Type{events.PlatformSettingUpdated, events.PlatformSettingReset}) {
		t.Errorf("events = %v", types)
	}
	if _, err := svc.Put(ctx, "a", "u", "theme", json.RawMessage(`"x"`), 0); !errors.Is(err, ErrSettingVersion) {
		t.Errorf("a stale write = %v", err)
	}
	if _, err := svc.Put(ctx, "a", "u", "colour", json.RawMessage(`"x"`), 0); !errors.Is(err, ErrSettingUnknown) {
		t.Errorf("an unknown key = %v", err)
	}
}

// The days of run records are off by default. Turning the deletion on, off and back to the default records both numbers,
// 0 included.
func TestPlatformSettingsRunRecordDays(t *testing.T) {
	svc, published := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}}, platformsettings.Values{})
	ctx := context.Background()
	find := func() SettingView {
		views, err := svc.List(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(views, func(v SettingView) bool { return v.Key == "run_record_days" })
		if i < 0 {
			t.Fatal("run_record_days is not listed")
		}
		return views[i]
	}
	if v := find(); v.Value != 0 || v.Default != 0 || v.Source != "default" {
		t.Errorf("before a change = %+v, want 0 from the default", v)
	}
	if _, err := svc.Put(ctx, "a", "u", "run_record_days", json.RawMessage(`90`), 0); err != nil {
		t.Fatal(err)
	}
	if v := find(); v.Value != 90 || v.Source != "console" {
		t.Errorf("after a change = %+v, want 90 from the console", v)
	}
	if _, err := svc.Reset(ctx, "a", "u", "run_record_days"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range *published {
		body, err := json.Marshal(e.Entity)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(e.Type)+" "+string(body))
	}
	want := []string{
		`platform.setting.updated.v1 {"key":"run_record_days","before":{"run_record_days":0},"after":{"run_record_days":90}}`,
		`platform.setting.reset.v1 {"key":"run_record_days","before":{"run_record_days":90},"after":{"run_record_days":0}}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}

	svc.operator = func() (platformsettings.Values, error) {
		return platformsettings.Values{RunRecordDays: new(0)}, nil
	}
	if v := find(); v.Value != 0 || v.Source != "file" {
		t.Errorf("with 0 in a file = %+v, want off from the file", v)
	}
}

func TestPlatformSettingsLockedTenant(t *testing.T) {
	svc, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}, locked: true}, platformsettings.Values{})
	ctx := context.Background()
	if _, err := svc.List(ctx, "a"); err != nil {
		t.Errorf("List() = %v, want a locked tenant to read", err)
	}
	if _, err := svc.Reset(ctx, "a", "u", "theme"); !errors.Is(err, declarative.ErrAPIAuthoringDisabled) {
		t.Errorf("Reset() = %v, want ErrAPIAuthoringDisabled", err)
	}
}

// The routes through their chains: the sign-in page needs no token, the settings need the scope, and the saved values
// are config-sync's alone.
func TestPlatformSettingsRoutes(t *testing.T) {
	authService, _, _, _, _ := newFullTestService(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	settings, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"t1", "t2"}, managing: "t1"}, platformsettings.Values{})
	routes := []routescopes.RouteScope{
		{PathPrefix: "/api/v1/identity/platform-settings", Method: "*", RequiredScope: PlatformSettingsReadScope},
	}
	call := func(allow bool, principal *Principal, method, path, body string) (int, string) {
		base := NewController(authService, &scopeGate{allow: allow}, routes, "/api/v1", logger)
		mux := api.NewMux(context.Background(), logger)
		mux.SetBasePath("/identity")
		NewPlatformSettingsController(base, settings, nil).Boot(mux)
		req := httptest.NewRequestWithContext(t.Context(), method, "/identity"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if principal != nil {
			raw, err := authService.signToken(principal, "jti", "", "", time.Now(), time.Hour)
			if err != nil {
				t.Fatalf("sign token: %v", err)
			}
			req.Header.Set("Authorization", "Bearer "+raw)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	admin := &Principal{ID: "user-1", Type: PrincipalTypeHuman, TenantID: "t1"}
	other := &Principal{ID: "user-2", Type: PrincipalTypeHuman, TenantID: "t2"}
	config := &Principal{ID: "system:" + declarative.ConfigComponent, Type: PrincipalTypeSystem, DisplayName: declarative.ConfigComponent}

	for _, tc := range []struct {
		name      string
		allow     bool
		principal *Principal
		method    string
		path      string
		body      string
		status    int
		contains  string
	}{
		{"appearance without sign-in", false, nil, "GET", "/appearance", "", 200, `"product_name":"Keelgate"`},
		{"list without a token", true, nil, "GET", "/platform-settings", "", 401, ""},
		{"list without the scope", false, admin, "GET", "/platform-settings", "", 403, ""},
		{"list from another tenant", true, other, "GET", "/platform-settings", "", 403, "not_platform_tenant"},
		{"put from another tenant", true, other, "PUT", "/platform-settings/theme", `{"value":"a","version":0}`, 403, "not_platform_tenant"},
		{"list", true, admin, "GET", "/platform-settings", "", 200, `"key":"environment_sizes"`},
		{"put without a version", true, admin, "PUT", "/platform-settings/theme", `{"value":"a"}`, 400, "missing_required_field"},
		{"put bytes that are no UTF-8", true, admin, "PUT", "/platform-settings/theme", "{\"value\":\"\xff\",\"version\":0}", 400, "UTF-8"},
		{"put", true, admin, "PUT", "/platform-settings/theme", `{"value":"a","version":0}`, 200, `"source":"console"`},
		{"stale put", true, admin, "PUT", "/platform-settings/theme", `{"value":"b","version":0}`, 409, `"conflict"`},
		{"out of bounds", true, admin, "PUT", "/platform-settings/event_retention_days", `{"value":0,"version":0}`, 400, "invalid_field"},
		{"unknown key", true, admin, "DELETE", "/platform-settings/colour", "", 404, "resource_not_found"},
		{"reset", true, admin, "DELETE", "/platform-settings/theme", "", 200, `"source":"default"`},
		{"saved as config-sync", false, config, "GET", "/internal/platform-settings", "", 200, "{}"},
		{"saved as a person", true, admin, "GET", "/internal/platform-settings", "", 403, ""},
	} {
		status, body := call(tc.allow, tc.principal, tc.method, tc.path, tc.body)
		if status != tc.status || !strings.Contains(body, tc.contains) {
			t.Errorf("%s: %d %s, want %d with %q", tc.name, status, body, tc.status, tc.contains)
		}
	}
}

func TestPlatformSettings_Software(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		ok         bool
	}{
		{"disabled_software", `["redis","postgresql","redis"]`, true},
		{"disabled_software", `[]`, true},
		{"disabled_software", `["oracle"]`, false},
		{"disabled_software", `"redis"`, false},
		{"accepted_terms", `[]`, true},
		{"accepted_terms", `["redis"]`, false},
		{"environment_sizes", `{"default":{"cpu":"2","memory":"4Gi","disk":"10Gi"},"max":{"cpu":"","memory":"","disk":""}}`, true},
	} {
		value, err := parseSetting(tc.key, []byte(tc.value))
		if (err == nil) != tc.ok {
			t.Errorf("%s %s: error = %v, want ok %v", tc.key, tc.value, err, tc.ok)
		}
		if tc.value == `["redis","postgresql","redis"]` {
			if got, _ := json.Marshal(value); string(got) != `["postgresql","redis"]` {
				t.Errorf("stored names = %s, want each once, sorted", got)
			}
		}
	}
}
