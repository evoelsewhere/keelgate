package identity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/brand"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// Where the value of a setting comes from.
const (
	settingFromDefault = "default"
	settingFromConsole = "console"
	settingFromFile    = "file"
)

var (
	// ErrNotPlatformTenant refuses a tenant that does not manage the platform.
	ErrNotPlatformTenant = errors.New("only the tenant that manages the platform may see and change these settings: " +
		"with several tenants, set spec.managesPlatform: true in the KeelgateTenant file of one and apply it")
	// ErrSettingUnknown is a key that is no setting.
	ErrSettingUnknown = errors.New("there is no such setting")
	// ErrSettingFromFile refuses a change of a value the operator set in a file.
	ErrSettingFromFile = errors.New("the value is set in a configuration file of the install; change it there")
)

// platformSettingStore is what the service calls of the repository.
type platformSettingStore interface {
	Settings(ctx context.Context) (map[string]PlatformSetting, error)
	Write(ctx context.Context, change SettingChange, record func(ctx context.Context, before, after PlatformSetting) error) (PlatformSetting, error)
}

// platformTenants is what the service reads of the tenant registry.
type platformTenants interface {
	TenantIDs() []string
	ManagesPlatform(tenantID string) bool
	APIAuthoringEnabled(tenantID string) bool
}

// SettingView is one setting as the API returns it. Value and Default are a string for the product name and the theme,
// a number for the days events and run records are kept, an object for the environment sizes and a list of names for the software
// settings. The theme's are null without one.
type SettingView struct {
	Key     string `json:"key"`
	Value   any    `json:"value"`
	Default any    `json:"default"`
	Source  string `json:"source"`
	// Hash is the hex SHA-256 of a saved theme.
	Hash      string     `json:"hash,omitempty"`
	Version   int64      `json:"version"`
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// Appearance is what the sign-in page shows: the product name and the theme saved in the console.
type Appearance struct {
	ProductName       string  `json:"product_name"`
	ProductNameSource string  `json:"product_name_source"`
	Theme             *string `json:"theme"`
	ThemeHash         string  `json:"theme_hash,omitempty"`
}

// PlatformSettings reads and changes the settings of the install.
type PlatformSettings struct {
	store   platformSettingStore
	assets  themeAssetStore
	tenants platformTenants
	// operator returns the values set in files, which win.
	operator func() (platformsettings.Values, error)
	publish  func(ctx context.Context, e events.Event) error
}

// NewPlatformSettings returns the service. publish records an event in the transaction of ctx.
func NewPlatformSettings(store platformSettingStore, assets themeAssetStore, tenants platformTenants,
	operator func() (platformsettings.Values, error), publish func(ctx context.Context, e events.Event) error,
) *PlatformSettings {
	return &PlatformSettings{store: store, assets: assets, tenants: tenants, operator: operator, publish: publish}
}

// authorize admits the only active tenant of the install, or the one whose file sets managesPlatform.
func (p *PlatformSettings) authorize(tenantID string) error {
	ids := p.tenants.TenantIDs()
	for _, id := range ids {
		if id == tenantID && (len(ids) == 1 || p.tenants.ManagesPlatform(id)) {
			return nil
		}
	}
	return ErrNotPlatformTenant
}

// List returns every setting.
func (p *PlatformSettings) List(ctx context.Context, tenantID string) ([]SettingView, error) {
	if err := p.authorize(tenantID); err != nil {
		return nil, err
	}
	rows, err := p.store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	file, err := p.operator()
	if err != nil {
		return nil, err
	}
	out := make([]SettingView, 0, len(platformsettings.Keys))
	for _, key := range platformsettings.Keys {
		view, err := settingView(key, rows[key], file)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

// Put saves raw as the value of key for the version the person saw.
func (p *PlatformSettings) Put(ctx context.Context, tenantID, actor, key string, raw json.RawMessage, version int64) (SettingView, error) {
	file, err := p.writable(tenantID, key)
	if err != nil {
		return SettingView{}, err
	}
	value, err := parseSetting(key, raw)
	if err != nil {
		return SettingView{}, err
	}
	stored, err := json.Marshal(value)
	if err != nil {
		return SettingView{}, fmt.Errorf("encode setting %s: %w", key, err)
	}
	return p.write(ctx, tenantID, file, SettingChange{Key: key, Value: stored, Version: &version, Actor: actor})
}

// Reset goes back to the default of key.
func (p *PlatformSettings) Reset(ctx context.Context, tenantID, actor, key string) (SettingView, error) {
	file, err := p.writable(tenantID, key)
	if err != nil {
		return SettingView{}, err
	}
	return p.write(ctx, tenantID, file, SettingChange{Key: key, Actor: actor})
}

// writable returns the values of files when the tenant may change key.
func (p *PlatformSettings) writable(tenantID, key string) (platformsettings.Values, error) {
	var none platformsettings.Values
	if err := p.authorize(tenantID); err != nil {
		return none, err
	}
	if defaultSetting(key) == nil && key != platformsettings.KeyTheme {
		return none, ErrSettingUnknown
	}
	if !p.tenants.APIAuthoringEnabled(tenantID) {
		return none, declarative.ErrAPIAuthoringDisabled
	}
	file, err := p.operator()
	if err != nil {
		return none, err
	}
	if _, set := fileSetting(key, file); set {
		return none, ErrSettingFromFile
	}
	return file, nil
}

func (p *PlatformSettings) write(ctx context.Context, tenantID string, file platformsettings.Values, change SettingChange) (SettingView, error) {
	row, err := p.store.Write(ctx, change, func(ctx context.Context, before, after PlatformSetting) error {
		if change.Key == platformsettings.KeyTheme {
			names, err := themeAssetNames(after.Value)
			if err != nil {
				return err
			}
			if err := p.assets.Use(ctx, names); err != nil {
				return err
			}
		}
		typ := events.PlatformSettingUpdated
		if after.Value == nil {
			typ = events.PlatformSettingReset
		}
		old, err := settingEventValue(change.Key, before.Value)
		if err != nil {
			return err
		}
		saved, err := settingEventValue(change.Key, after.Value)
		if err != nil {
			return err
		}
		return p.publish(ctx, events.Event{
			Type: typ, Tenant: tenantID, Subject: "platform-settings/" + change.Key,
			Entity: events.PlatformSettingPayload{Key: change.Key, Before: old, After: saved},
		})
	})
	if err != nil {
		return SettingView{}, err
	}
	return settingView(change.Key, row, file)
}

// Saved returns the values the console holds for the services, without those a file sets, the theme and the days of run
// records, which keelgate-agents reads from the row as it deletes.
func (p *PlatformSettings) Saved(ctx context.Context) (platformsettings.Values, error) {
	var out platformsettings.Values
	rows, err := p.store.Settings(ctx)
	if err != nil {
		return out, err
	}
	file, err := p.operator()
	if err != nil {
		return out, err
	}
	for key, dest := range map[string]any{
		platformsettings.KeyProductName:        &out.ProductName,
		platformsettings.KeyEventRetentionDays: &out.EventRetentionDays,
		platformsettings.KeyEnvironmentSizes:   &out.EnvironmentSizes,
		platformsettings.KeyDisabledSoftware:   &out.DisabledSoftware,
		platformsettings.KeyAcceptedTerms:      &out.AcceptedTerms,
	} {
		if _, set := fileSetting(key, file); set || rows[key].Value == nil {
			continue
		}
		if err := json.Unmarshal(rows[key].Value, dest); err != nil {
			return platformsettings.Values{}, fmt.Errorf("decode setting %s: %w", key, err)
		}
	}
	return out, nil
}

// Appearance returns the product name in effect and the saved theme. It is for everyone.
func (p *PlatformSettings) Appearance(ctx context.Context) (Appearance, error) {
	rows, err := p.store.Settings(ctx)
	if err != nil {
		return Appearance{}, err
	}
	file, err := p.operator()
	if err != nil {
		return Appearance{}, err
	}
	name, err := settingView(platformsettings.KeyProductName, rows[platformsettings.KeyProductName], file)
	if err != nil {
		return Appearance{}, err
	}
	out := Appearance{ProductName: fmt.Sprint(name.Value), ProductNameSource: name.Source}
	if raw := rows[platformsettings.KeyTheme].Value; raw != nil {
		var theme string
		if err := json.Unmarshal(raw, &theme); err != nil {
			return Appearance{}, fmt.Errorf("decode setting theme: %w", err)
		}
		out.Theme, out.ThemeHash = &theme, themeHash(theme)
	}
	return out, nil
}

func themeHash(theme string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(theme))) }

// defaultSetting returns the default of key, nil for the theme and for a key that is none.
func defaultSetting(key string) any {
	switch key {
	case platformsettings.KeyProductName:
		return brand.DefaultProductName
	case platformsettings.KeyEventRetentionDays:
		return platformsettings.DefaultRetentionDays
	case platformsettings.KeyRunRecordDays:
		return 0
	case platformsettings.KeyEnvironmentSizes:
		return platformsettings.DefaultSizes()
	case platformsettings.KeyDisabledSoftware, platformsettings.KeyAcceptedTerms:
		return []string{}
	}
	return nil
}

// fileSetting returns the value a file sets for key. The theme's file is the frontend's, which it tells itself.
func fileSetting(key string, file platformsettings.Values) (any, bool) {
	switch {
	case key == platformsettings.KeyProductName && file.ProductName != "":
		return file.ProductName, true
	case key == platformsettings.KeyEventRetentionDays && file.EventRetentionDays != 0:
		return file.EventRetentionDays, true
	case key == platformsettings.KeyRunRecordDays && file.RunRecordDays != nil:
		return *file.RunRecordDays, true
	case key == platformsettings.KeyEnvironmentSizes && file.EnvironmentSizes != nil:
		return *file.EnvironmentSizes, true
	}
	return nil, false
}

func settingView(key string, row PlatformSetting, file platformsettings.Values) (SettingView, error) {
	view := SettingView{
		Key: key, Default: defaultSetting(key), Source: settingFromDefault,
		Version: row.Version, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt,
	}
	view.Value = view.Default
	if value, set := fileSetting(key, file); set {
		view.Value, view.Source = value, settingFromFile
		return view, nil
	}
	if row.Value == nil {
		return view, nil
	}
	value, err := parseStored(key, row.Value)
	if err != nil {
		return SettingView{}, err
	}
	view.Value, view.Source = value, settingFromConsole
	if theme, ok := value.(string); ok && key == platformsettings.KeyTheme {
		view.Hash = themeHash(theme)
	}
	return view, nil
}

// parseStored decodes a value of key into its type. It applies no bounds.
func parseStored(key string, raw json.RawMessage) (any, error) {
	var err error
	switch key {
	case platformsettings.KeyProductName, platformsettings.KeyTheme:
		var v string
		err = json.Unmarshal(raw, &v)
		return v, wrapSetting(key, err)
	case platformsettings.KeyEventRetentionDays, platformsettings.KeyRunRecordDays:
		var v int
		err = json.Unmarshal(raw, &v)
		return v, wrapSetting(key, err)
	case platformsettings.KeyEnvironmentSizes:
		var v platformsettings.Sizes
		err = json.Unmarshal(raw, &v)
		return v, wrapSetting(key, err)
	case platformsettings.KeyDisabledSoftware:
		var v []string
		err = json.Unmarshal(raw, &v)
		return disabledSoftware(v), wrapSetting(key, err)
	case platformsettings.KeyAcceptedTerms:
		var v []string
		err = json.Unmarshal(raw, &v)
		return acceptedTerms(v), wrapSetting(key, err)
	}
	return nil, ErrSettingUnknown
}

func wrapSetting(key string, err error) error {
	if err != nil {
		return fmt.Errorf("decode setting %s: %w", key, err)
	}
	return nil
}

// parseSetting decodes a value a person entered and applies the bounds of its setting. A theme is only held to its size
// and to being text: the console checks it with the one validator of the theme rules.
func parseSetting(key string, raw json.RawMessage) (any, error) {
	value, err := parseStored(key, raw)
	if err != nil || string(raw) == "null" {
		return nil, fmt.Errorf("%w: the value has the wrong type", platformsettings.ErrInvalid)
	}
	switch v := value.(type) {
	case string:
		if key == platformsettings.KeyProductName {
			name := strings.TrimSpace(v)
			return name, platformsettings.CheckProductName(name)
		}
		switch {
		case strings.TrimSpace(v) == "":
			return nil, fmt.Errorf("%w: the theme is empty", platformsettings.ErrInvalid)
		case len(v) > platformsettings.MaxThemeBytes:
			return nil, fmt.Errorf("%w: the theme is larger than %d bytes", platformsettings.ErrInvalid, platformsettings.MaxThemeBytes)
		case !utf8.ValidString(v):
			return nil, fmt.Errorf("%w: the theme is not UTF-8 text", platformsettings.ErrInvalid)
		}
		return v, nil
	case int:
		if key == platformsettings.KeyRunRecordDays {
			return v, platformsettings.CheckRunRecordDays(v)
		}
		return v, platformsettings.CheckRetentionDays(v)
	case platformsettings.Sizes:
		return v, v.Check()
	case disabledSoftware:
		return checkSoftwareNames(v, func(software.Entry) bool { return true }, "is not in the software catalog")
	case acceptedTerms:
		return checkSoftwareNames(v, func(e software.Entry) bool { return e.Terms != "" }, "has no terms to accept")
	}
	return value, nil
}

// disabledSoftware and acceptedTerms are the two lists of catalog names, told apart by type.
type (
	disabledSoftware []string
	acceptedTerms    []string
)

// checkSoftwareNames returns the names sorted, each once, when every one names an entry that allowed admits.
func checkSoftwareNames(names []string, allowed func(software.Entry) bool, otherwise string) ([]string, error) {
	catalog := software.Default()
	for _, name := range names {
		if e, ok := catalog.Entry(name); !ok || !allowed(e) {
			return nil, fmt.Errorf("%w: %q %s", platformsettings.ErrInvalid, name, otherwise)
		}
	}
	out := append([]string{}, names...)
	slices.Sort(out)
	return slices.Compact(out), nil
}

// settingEventValue is a value as an event carries it: the default for an unset one, and a theme as its hash only.
func settingEventValue(key string, raw json.RawMessage) (*events.PlatformSettingValue, error) {
	value := defaultSetting(key)
	if raw != nil {
		var err error
		if value, err = parseStored(key, raw); err != nil {
			return nil, err
		}
	}
	switch v := value.(type) {
	case string:
		if key == platformsettings.KeyTheme {
			return &events.PlatformSettingValue{ThemeHash: themeHash(v)}, nil
		}
		return &events.PlatformSettingValue{ProductName: v}, nil
	case int:
		if key == platformsettings.KeyRunRecordDays {
			return &events.PlatformSettingValue{RunRecordDays: &v}, nil
		}
		return &events.PlatformSettingValue{EventRetentionDays: v}, nil
	case platformsettings.Sizes:
		size := func(s platformsettings.Size) *events.EnvironmentSize {
			return &events.EnvironmentSize{CPU: s.CPU, Memory: s.Memory, Disk: s.Disk}
		}
		return &events.PlatformSettingValue{DefaultSize: size(v.Default), MaxSize: size(v.Max)}, nil
	case disabledSoftware:
		return &events.PlatformSettingValue{DisabledSoftware: v}, nil
	case acceptedTerms:
		return &events.PlatformSettingValue{AcceptedTerms: v}, nil
	case []string:
		// The default of either list, which is empty.
		return &events.PlatformSettingValue{}, nil
	}
	return nil, nil
}
