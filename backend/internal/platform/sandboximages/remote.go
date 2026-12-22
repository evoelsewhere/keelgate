package sandboximages

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// ErrPullAuth is a pull credential that cannot be read or that the registry refused.
var ErrPullAuth = errors.New("pull credentials")

// RemoteRegistry reads image configs from a registry over HTTP.
type RemoteRegistry struct {
	// Mirrors maps a registry host prefix to the registry that serves it instead,
	// as host or http://host for a plain-HTTP local registry.
	Mirrors map[string]string
}

var _ Registry = RemoteRegistry{}

// dockerConfig is the part of a Docker config.json that holds credentials.
type dockerConfig struct {
	Auths map[string]authn.AuthConfig `json:"auths"`
}

// Read implements Registry. Credentials are tried in order of the config's
// entries for the image's registry. Without one, or without a match, the read
// is anonymous.
func (r RemoteRegistry) Read(ctx context.Context, ref string, pullAuth []byte) (ImageConfig, error) {
	var opts []name.Option
	for from, to := range r.Mirrors {
		if rest, ok := strings.CutPrefix(ref, from+"/"); ok {
			if host, plain := strings.CutPrefix(to, "http://"); plain {
				to = host
				opts = append(opts, name.Insecure)
			}
			ref = strings.TrimPrefix(to, "https://") + "/" + rest
			break
		}
	}
	parsed, err := name.ParseReference(ref, opts...)
	if err != nil {
		return ImageConfig{}, fmt.Errorf("parse image reference: %w", err)
	}
	auths, err := authenticators(pullAuth, parsed.Context().RegistryStr())
	if err != nil {
		return ImageConfig{}, err
	}
	desc, err := getManifest(ctx, parsed, auths)
	if err != nil {
		return ImageConfig{}, fmt.Errorf("read manifest: %w", err)
	}
	img, err := desc.Image()
	if err != nil {
		return ImageConfig{}, fmt.Errorf("resolve image: %w", err)
	}
	cfg, err := img.ConfigFile()
	if err != nil {
		return ImageConfig{}, fmt.Errorf("read image config: %w", err)
	}
	return ImageConfig{Digest: desc.Digest.String(), User: cfg.Config.User, Labels: cfg.Config.Labels}, nil
}

// getManifest reads the manifest of the image of this machine's architecture,
// trying each authenticator until one is not refused.
func getManifest(ctx context.Context, ref name.Reference, auths []authn.Authenticator) (*remote.Descriptor, error) {
	var err error
	for _, a := range auths {
		var desc *remote.Descriptor
		desc, err = remote.Get(ref, remote.WithContext(ctx), remote.WithAuth(a),
			remote.WithPlatform(v1.Platform{OS: "linux", Architecture: runtime.GOARCH}))
		if err == nil {
			return desc, nil
		}
		var terr *transport.Error
		if !errors.As(err, &terr) || (terr.StatusCode != http.StatusUnauthorized && terr.StatusCode != http.StatusForbidden) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: %w", ErrPullAuth, err)
}

// authenticators returns the credentials of the config for registry, then the
// anonymous one.
func authenticators(raw []byte, registry string) ([]authn.Authenticator, error) {
	var out []authn.Authenticator
	if len(raw) > 0 {
		var c dockerConfig
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("%w: parse docker config: %w", ErrPullAuth, err)
		}
		for host, cfg := range c.Auths {
			if registryHost(host) == registry {
				out = append(out, authn.FromConfig(cfg))
			}
		}
	}
	return append(out, authn.Anonymous), nil
}

// engineAuths returns the config's credentials for ref's registry the way the
// Docker Engine API takes them, then "" for an anonymous pull.
func engineAuths(raw []byte, ref string) ([]string, error) {
	parsed, err := name.ParseReference(ref)
	if err != nil {
		return nil, fmt.Errorf("parse image reference: %w", err)
	}
	auths, err := authenticators(raw, parsed.Context().RegistryStr())
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(auths))
	for _, a := range auths {
		if a == authn.Anonymous {
			out = append(out, "")
			continue
		}
		cfg, err := a.Authorization()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrPullAuth, err)
		}
		encoded, err := json.Marshal(engineAuth{ // #nosec G117 -- the engine takes the pull credentials as this JSON
			Username: cfg.Username, Password: cfg.Password, IdentityToken: cfg.IdentityToken,
			RegistryToken: cfg.RegistryToken, ServerAddress: parsed.Context().RegistryStr(),
		})
		if err != nil {
			return nil, fmt.Errorf("encode pull credentials: %w", err)
		}
		out = append(out, base64.URLEncoding.EncodeToString(encoded))
	}
	return out, nil
}

// engineAuth is the X-Registry-Auth header of the Docker Engine API, before its base64url encoding.
type engineAuth struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	IdentityToken string `json:"identitytoken,omitempty"`
	RegistryToken string `json:"registrytoken,omitempty"`
	ServerAddress string `json:"serveraddress,omitempty"`
}

func registryHost(key string) string {
	key = strings.TrimPrefix(strings.TrimPrefix(key, "https://"), "http://")
	host, _, _ := strings.Cut(key, "/")
	if host == "docker.io" || host == "index.docker.io" {
		return name.DefaultRegistry
	}
	return host
}
