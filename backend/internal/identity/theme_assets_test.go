package identity

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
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

const goodSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><path d="M0 0h8v8H0z"/></svg>`

func testFont(size int) []byte {
	font := make([]byte, size)
	copy(font, "wOF2")
	binary.BigEndian.PutUint32(font[8:12], uint32(size))
	return font
}

func svg(inner string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` + inner + `</svg>`
}

// multiplying is 40 shapes of which each draws the next one twice.
func multiplying(shape string) string {
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, shape, i, i+1)
	}
	return b.String()
}

func TestCheckSVG(t *testing.T) {
	for name, tc := range map[string]struct {
		svg string
		// refused is a part of the message, empty for a file that passes.
		refused string
	}{
		"plain":              {goodSVG, ""},
		"byte order mark":    {"\ufeff" + goodSVG, ""},
		"xml declaration":    {`<?xml version="1.0" encoding="UTF-8"?>` + goodSVG, ""},
		"W3C document type":  {`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + goodSVG, ""},
		"gradient by id":     {svg(`<defs><linearGradient id="a"/></defs><rect fill="url(#a)" style="stroke:url('#a')"/>`), ""},
		"style and class":    {svg(`<style>.a{fill:#123456}</style><g class="a"><use xlink:href="#b"/><path id="b"/></g>`), ""},
		"embedded PNG":       {svg(`<image href="data:image/png;base64,AAAA"/>`), ""},
		"Inkscape notes":     {svg(`<sodipodi:namedview xmlns:sodipodi="http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd" pagecolor="#ffffff"/>`), ""},
		"script":             {svg(`<script>alert(1)</script>`), "<script>"},
		"script of XHTML":    {svg(`<script xmlns="http://www.w3.org/1999/xhtml">alert(1)</script>`), "not part of SVG"},
		"script by prefix":   {`<s:svg xmlns:s="http://www.w3.org/2000/svg"><s:script/></s:svg>`, "<script>"},
		"event attribute":    {svg(`<path onload="alert(1)"/>`), "onload"},
		"event on the root":  {`<svg xmlns="http://www.w3.org/2000/svg" ONLOAD="alert(1)"/>`, "ONLOAD"},
		"foreignObject":      {svg(`<foreignObject/>`), "<foreignObject>"},
		"link":               {svg(`<a href="#x"/>`), "<a>"},
		"animation of href":  {svg(`<set attributeName="href" to="javascript:alert(1)"/>`), "<set>"},
		"outside picture":    {svg(`<image href="https://evil.test/a.png"/>`), "outside the file"},
		"outside use":        {svg(`<use xlink:href="other.svg#a"/>`), "outside the file"},
		"SVG in the SVG":     {svg(`<image href="data:image/svg+xml;base64,AAAA"/>`), "outside the file"},
		"outside fill":       {svg(`<path fill="url(https://evil.test/a.svg#a)"/>`), "outside the file"},
		"outside style":      {svg(`<path style="fill:URL( 'https://evil.test/a')"/>`), "outside the file"},
		"import":             {svg(`<style>@import "https://evil.test/a.css";</style>`), "@import"},
		"style in CDATA":     {svg(`<style><![CDATA[@import "https://evil.test/a.css";]]></style>`), "@import"},
		"escaped url":        {svg(`<path style="fill:u\72l(https://evil.test/a)"/>`), "backslash"},
		"character entity":   {svg(`<image href="&#104;ttps://evil.test/a.png"/>`), "outside the file"},
		"image-set":          {svg(`<path style="mask:image-set('a.png' 1x)"/>`), "image-set"},
		"base address":       {svg(`<g xml:base="https://evil.test/"/>`), "xml:base"},
		"entities":           {`<!DOCTYPE svg [<!ENTITY a "b">]>` + goodSVG, "entities"},
		"entities after W3C": {`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "x" [<!ENTITY a "b">]>` + goodSVG, "entities"},
		"outside DTD":        {`<!DOCTYPE svg SYSTEM "https://evil.test/a.dtd">` + goodSVG, "document type"},
		"unknown entity":     {svg(`<text>&a;</text>`), "cannot be read"},
		"style sheet":        {`<?xml-stylesheet href="https://evil.test/a.css"?>` + goodSVG, "xml-stylesheet"},
		"import in pieces":   {svg(`<style>@im<!-- -->port "https://evil.test/a.css";</style>`), "@import"},
		"url in pieces":      {svg(`<style>.a{fill:u<![CDATA[rl(https://evil.test/a)]]>}</style>`), "outside the file"},
		"use of a use":       {svg(`<g id="a"><use href="#b"/><use href="#b"/></g><use href="#a"/><path id="b"/>`), ""},
		"use of itself":      {svg(`<g id="a"><use href="#b"/></g><g id="b"><use href="#%61"/></g>`), "refers to itself"},
		"uses that multiply": {svg(multiplying(`<g id="g%d"><use href="#g%[2]d"/><use href="#g%[2]d"/></g>`)), "draws more than"},
		"masks that multiply": {
			svg(multiplying(`<mask id="g%d"><g mask="url('#g%[2]d')"/><g mask="url(#g%[2]d)"/></mask>`)), "draws more than",
		},
		"many copies": {
			svg(`<g id="a">` + strings.Repeat("<path/>", 2000) + `</g>` + strings.Repeat(`<use href="#a"/>`, 2000)), "draws more than",
		},
		"too deep":        {svg(strings.Repeat("<g>", 5000) + strings.Repeat("</g>", 5000)), "inside each other"},
		"hidden encoding": {`<?xml version="1.0" encoding = "shift_jis"?>` + goodSVG, "UTF-8"},
		"older encoding":  {`<?xml version="1.0" encoding="iso-8859-1"?>` + goodSVG, "UTF-8"},
		"other encoding":  {`<?xml version="1.0" encoding="UTF-16"?>` + goodSVG, "cannot be read"},
		"cut short":       {goodSVG[:40], "cannot be read"},
		"no namespace":    {`<svg><path/></svg>`, "must start with"},
		"HTML":            {`<html><body/></html>`, "must start with"},
		"a picture":       {"\x89PNG\r\n", "cannot be read"},
		"empty":           {"", "no <svg>"},
	} {
		t.Run(name, func(t *testing.T) {
			err := CheckSVG([]byte(tc.svg))
			if tc.refused == "" {
				if err != nil {
					t.Fatalf("CheckSVG() = %v, want it to pass", err)
				}
				return
			}
			if !errors.Is(err, platformsettings.ErrInvalid) || !strings.Contains(err.Error(), tc.refused) {
				t.Errorf("CheckSVG() = %v, want a refusal with %q", err, tc.refused)
			}
		})
	}
}

func TestNewThemeAsset(t *testing.T) {
	cut := testFont(100)[:60]
	for name, tc := range map[string]struct {
		data []byte
		ext  string
	}{
		"SVG":                     {[]byte(goodSVG), ".svg"},
		"font":                    {testFont(100), ".woff2"},
		"font of the full size":   {testFont(MaxThemeFontBytes), ".woff2"},
		"font over the limit":     {testFont(MaxThemeFontBytes + 1), ""},
		"font that was cut":       {cut, ""},
		"SVG over the limit":      {[]byte(svg(`<!--` + strings.Repeat("a", MaxThemeSVGBytes) + `-->`)), ""},
		"font of an older format": {[]byte("wOFF" + strings.Repeat("\x00", 60)), ""},
	} {
		asset, err := newThemeAsset(tc.data)
		if tc.ext == "" {
			if !errors.Is(err, platformsettings.ErrInvalid) {
				t.Errorf("%s: %v, want ErrInvalid", name, err)
			}
			continue
		}
		if err != nil || !themeAssetNamePattern.MatchString(asset.Name) || !strings.HasSuffix(asset.Name, tc.ext) {
			t.Errorf("%s: %q, %v", name, asset.Name, err)
		}
	}
}

// An upload has the rules of a change of the theme, records one event, and a saved theme says which files it uses.
func TestUploadThemeAsset(t *testing.T) {
	ctx := context.Background()
	svc, published := testPlatformSettings(fakePlatformTenants{ids: []string{"a", "b"}, managing: "a"}, platformsettings.Values{})
	if _, err := svc.UploadThemeAsset(ctx, "b", "u", []byte(goodSVG)); !errors.Is(err, ErrNotPlatformTenant) {
		t.Errorf("another tenant: %v", err)
	}
	locked, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"a"}, locked: true}, platformsettings.Values{})
	if _, err := locked.UploadThemeAsset(ctx, "a", "u", []byte(goodSVG)); !errors.Is(err, declarative.ErrAPIAuthoringDisabled) {
		t.Errorf("a tenant managed by files: %v", err)
	}
	first, err := svc.UploadThemeAsset(ctx, "a", "u", []byte(goodSVG))
	if err != nil {
		t.Fatal(err)
	}
	if again, err := svc.UploadThemeAsset(ctx, "a", "u", []byte(goodSVG)); err != nil || again != first {
		t.Errorf("the same file again = %+v, %v, want %+v", again, err, first)
	}
	if len(*published) != 1 || (*published)[0].Type != events.ThemeAssetUploaded || (*published)[0].Subject != "theme-assets/"+first.Name {
		t.Errorf("events = %+v, want one upload", *published)
	}

	theme, err := json.Marshal("slots:\n  logo:\n    dark: https://console.test/theme-assets/" + first.Name + "\n")
	if err != nil {
		t.Fatal(err)
	}
	assets := svc.assets.(*memoryAssets)
	if _, err := svc.Put(ctx, "a", "u", "theme", theme, 0); err != nil || !slices.Equal(assets.used, []string{first.Name}) {
		t.Errorf("after the theme was saved: %v, used %v", err, assets.used)
	}
	if _, err := svc.Reset(ctx, "a", "u", "theme"); err != nil || len(assets.used) != 0 {
		t.Errorf("after the default was restored: %v, used %v", err, assets.used)
	}
}

func TestThemeAssetRoutes(t *testing.T) {
	authService, _, _, _, _ := newFullTestService(t)
	logger := logging.NewLoggerWithOutput(io.Discard)
	settings, _ := testPlatformSettings(fakePlatformTenants{ids: []string{"t1"}}, platformsettings.Values{})
	routes := []routescopes.RouteScope{
		{PathPrefix: "/api/v1/identity/platform-settings/theme-assets", Method: "POST", RequiredScope: PlatformSettingsWriteScope},
	}
	call := func(allow, signedIn bool, method, path string, body []byte) *httptest.ResponseRecorder {
		base := NewController(authService, &scopeGate{allow: allow}, routes, "/api/v1", logger)
		mux := api.NewMux(context.Background(), logger)
		mux.SetBasePath("/identity")
		NewPlatformSettingsController(base, settings, nil).Boot(mux)
		req := httptest.NewRequestWithContext(t.Context(), method, "/identity"+path, bytes.NewReader(body))
		if signedIn {
			raw, err := authService.signToken(&Principal{ID: "user-1", Type: PrincipalTypeHuman, TenantID: "t1"}, "jti", "", "", time.Now(), time.Hour)
			if err != nil {
				t.Fatalf("sign token: %v", err)
			}
			req.Header.Set("Authorization", "Bearer "+raw)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	const upload = "/platform-settings/theme-assets"
	for name, tc := range map[string]struct {
		allow, signedIn bool
		body            []byte
		status          int
	}{
		"without a token":     {true, false, []byte(goodSVG), 401},
		"without the scope":   {false, true, []byte(goodSVG), 403},
		"a script":            {true, true, []byte(svg("<script/>")), 400},
		"more than 2 MB":      {true, true, testFont(MaxThemeFontBytes + 1), 413},
		"a font of all bytes": {true, true, testFont(MaxThemeFontBytes), 201},
	} {
		if w := call(tc.allow, tc.signedIn, "POST", upload, tc.body); w.Code != tc.status {
			t.Errorf("%s: %d %s, want %d", name, w.Code, w.Body, tc.status)
		}
	}

	w := call(true, true, "POST", upload, []byte(goodSVG))
	var view ThemeAssetView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != 201 || view.Size != len(goodSVG) {
		t.Fatalf("upload = %d %s, %v", w.Code, w.Body, err)
	}
	w = call(false, false, "GET", "/theme-assets/"+view.Name, nil)
	if w.Code != 200 || w.Body.String() != goodSVG {
		t.Errorf("without sign-in = %d %s", w.Code, w.Body)
	}
	for header, want := range map[string]string{
		"Content-Type":                "image/svg+xml",
		"X-Content-Type-Options":      "nosniff",
		"Cache-Control":               "public, max-age=31536000, immutable",
		"Content-Security-Policy":     "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox",
		"Access-Control-Allow-Origin": "*",
	} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	// The console asks this way whether the files of a theme are still there.
	if w := call(false, false, "HEAD", "/theme-assets/"+view.Name, nil); w.Code != 200 {
		t.Errorf("HEAD of a stored file = %d", w.Code)
	}
	if w := call(false, false, "HEAD", "/theme-assets/"+strings.Repeat("0", 64)+".svg", nil); w.Code != 404 {
		t.Errorf("HEAD of no file = %d", w.Code)
	}
	for _, name := range []string{strings.Repeat("0", 64) + ".svg", "..%2Fappearance", "logo.svg"} {
		if w := call(false, false, "GET", "/theme-assets/"+name, nil); w.Code != 404 || w.Header().Get("Cache-Control") != "" {
			t.Errorf("%s = %d, cached %q", name, w.Code, w.Header().Get("Cache-Control"))
		}
	}
}
