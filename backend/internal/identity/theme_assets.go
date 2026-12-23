package identity

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/platformsettings"
)

// Limits of the files of a theme.
const (
	MaxThemeSVGBytes  = 200 * 1024
	MaxThemeFontBytes = 2 * 1024 * 1024
	// maxUnusedThemeAssets is how many files that no saved theme names are kept.
	maxUnusedThemeAssets = 40
)

const (
	contentTypeSVG   = "image/svg+xml"
	contentTypeWOFF2 = "font/woff2"
)

var (
	// ErrThemeAssetUnknown is a name no stored file has.
	ErrThemeAssetUnknown = errors.New("there is no such file")
	// ErrThemeAssetsFull refuses an upload while too many files wait for a theme to name them.
	ErrThemeAssetsFull = errors.New("too many uploaded files are not in use; save the theme, or try again in a day, when they are removed")
)

// themeAssetName is a stored file's name: the SHA-256 of its bytes and the extension.
const themeAssetName = `[0-9a-f]{64}\.(?:svg|woff2)`

var (
	themeAssetNamePattern = regexp.MustCompile(`^` + themeAssetName + `$`)
	// themeAssetInText finds the files a theme names, whatever host their address has.
	themeAssetInText = regexp.MustCompile(`/theme-assets/(` + themeAssetName + `)`)
)

// ThemeAsset is a logo, favicon or font a person uploaded for the theme.
type ThemeAsset struct {
	Name        string
	ContentType string
	Content     []byte
}

// ThemeAssetView is an uploaded file as the API returns it.
type ThemeAssetView struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int    `json:"size"`
}

// themeAssetStore is what the service calls of the repository.
type themeAssetStore interface {
	// Save stores a file and calls record in the same transaction, unless the file is stored already.
	Save(ctx context.Context, asset ThemeAsset, actor string, record func(ctx context.Context) error) error
	// Use marks the files the saved theme names, and removes those unused for long. It joins the transaction of ctx.
	Use(ctx context.Context, names []string) error
	Asset(ctx context.Context, name string) (ThemeAsset, error)
}

// newThemeAsset checks an uploaded file and names it by its bytes.
func newThemeAsset(data []byte) (ThemeAsset, error) {
	asset := ThemeAsset{Content: data, ContentType: contentTypeSVG}
	extension := "svg"
	if len(data) >= 4 && string(data[:4]) == "wOF2" {
		asset.ContentType, extension = contentTypeWOFF2, "woff2"
		// The header holds the length of the file.
		if len(data) < 48 || uint64(binary.BigEndian.Uint32(data[8:12])) != uint64(len(data)) {
			return ThemeAsset{}, fmt.Errorf("%w: the font is damaged or cut short", platformsettings.ErrInvalid)
		}
		if len(data) > MaxThemeFontBytes {
			return ThemeAsset{}, fmt.Errorf("%w: the font is larger than 2 MB", platformsettings.ErrInvalid)
		}
	} else {
		if len(data) > MaxThemeSVGBytes {
			return ThemeAsset{}, fmt.Errorf("%w: the file is no .woff2 font, and it is larger than the 200 KB an SVG may have", platformsettings.ErrInvalid)
		}
		if err := CheckSVG(data); err != nil {
			return ThemeAsset{}, err
		}
	}
	asset.Name = fmt.Sprintf("%x.%s", sha256.Sum256(data), extension)
	return asset, nil
}

// UploadThemeAsset stores a file for the theme. Its rules are those of a change of the theme.
func (p *PlatformSettings) UploadThemeAsset(ctx context.Context, tenantID, actor string, data []byte) (ThemeAssetView, error) {
	if _, err := p.writable(tenantID, platformsettings.KeyTheme); err != nil {
		return ThemeAssetView{}, err
	}
	asset, err := newThemeAsset(data)
	if err != nil {
		return ThemeAssetView{}, err
	}
	view := ThemeAssetView{Name: asset.Name, ContentType: asset.ContentType, Size: len(data)}
	err = p.assets.Save(ctx, asset, actor, func(ctx context.Context) error {
		return p.publish(ctx, events.Event{
			Type: events.ThemeAssetUploaded, Tenant: tenantID, Subject: "theme-assets/" + asset.Name,
			Entity: events.ThemeAssetPayload{Name: view.Name, ContentType: view.ContentType, Size: view.Size},
		})
	})
	if err != nil {
		return ThemeAssetView{}, err
	}
	return view, nil
}

// ThemeAsset returns a stored file. It is for everyone, as the sign-in page shows it.
func (p *PlatformSettings) ThemeAsset(ctx context.Context, name string) (ThemeAsset, error) {
	if !themeAssetNamePattern.MatchString(name) {
		return ThemeAsset{}, ErrThemeAssetUnknown
	}
	return p.assets.Asset(ctx, name)
}

// themeAssetNames returns the stored files a saved theme names, none for the default theme.
func themeAssetNames(raw json.RawMessage) ([]string, error) {
	names := []string{}
	if raw == nil {
		return names, nil
	}
	var theme string
	if err := json.Unmarshal(raw, &theme); err != nil {
		return nil, fmt.Errorf("decode setting theme: %w", err)
	}
	for _, m := range themeAssetInText.FindAllStringSubmatch(theme, -1) {
		names = append(names, m[1])
	}
	return names, nil
}
