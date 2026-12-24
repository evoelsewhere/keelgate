package registry

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/inferencegw"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	dv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ip "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
)

// conditionLoaded reports whether the gateway loaded the provider.
const conditionLoaded = "Loaded"

// reloadDebounce coalesces a burst of changes into one rebuild.
const reloadDebounce = 200 * time.Millisecond

// discoveryTimeout bounds one model discovery across every provider.
const discoveryTimeout = 2 * time.Minute

// DefaultPollInterval is how often another replica's change, or a changed
// credential file, is looked for.
const DefaultPollInterval = 15 * time.Second

// providerSink receives each provider set and rediscovers its models.
type providerSink interface {
	SetProviders(map[inferencegw.ProviderName]inferencegw.ProviderConnector, []inferencegw.ProviderInfo)
	ListModels(ctx context.Context) ([]inferencegw.ProviderModel, error)
}

// Registry keeps the gateway's providers in step with the providers in the
// Store and the credential files they name.
//
// Credentials are files: <secretsDir>/<secret name>/<key>, the layout a Docker
// secret mount and the config command's provider secrets directory both have.
// The Store holds no credential.
type Registry struct {
	store      Store
	secretsDir string
	logger     logging.Logger
	// maxDecisionTimeout caps the System One timeout a caller may ask a
	// compatible provider for.
	maxDecisionTimeout time.Duration
	poll               time.Duration
	changed            chan struct{}
	// box opens the API keys of console providers, and guard is the transport
	// that checks every address they connect to. See WithConsole.
	box           *secretbox.Box
	guard         http.RoundTripper
	checkRedirect func(*http.Request, []*http.Request) error
	// cloudTransport replaces the transport of the console's cloud
	// connectors. Tests set it.
	cloudTransport http.RoundTripper
	// loaded is the fingerprint of the last load that worked. Load sets it,
	// first at startup and then from Run.
	loaded string
}

// New returns a Registry reading providers from store and credentials from
// secretsDir. maxDecisionTimeout caps the System One timeout a caller may ask a
// compatible provider for.
func New(store Store, secretsDir string, maxDecisionTimeout time.Duration, logger logging.Logger) *Registry {
	return &Registry{
		store: store, secretsDir: secretsDir, logger: logger, maxDecisionTimeout: maxDecisionTimeout,
		poll: DefaultPollInterval, changed: make(chan struct{}, 1),
	}
}

// WithConsole lets the Registry build the providers made in the console: box
// opens their keys, and guard checks the addresses they connect to. Without it
// they are loaded as failing.
func (r *Registry) WithConsole(box *secretbox.Box, guard *httpclient.EndpointGuard) *Registry {
	r.box, r.guard, r.checkRedirect = box, guard.Transport(), guard.CheckRedirect
	return r
}

// Changed asks Run to reload now. The Applier calls it after a write.
func (r *Registry) Changed() {
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

// Load builds a connector for every provider and records each outcome on its
// status. A provider that fails to build is described without a connector. An
// error means the providers could not be read, and the caller keeps what it has.
func (r *Registry) Load(ctx context.Context) (map[inferencegw.ProviderName]inferencegw.ProviderConnector, []inferencegw.ProviderInfo, error) {
	connectors := map[inferencegw.ProviderName]inferencegw.ProviderConnector{}
	var infos []inferencegw.ProviderInfo
	// Taken before the read, so that a change made during it is loaded again.
	version := r.fingerprint(ctx)
	stored, err := r.store.List(ctx)
	if err != nil {
		return connectors, nil, fmt.Errorf("list inference providers: %w", err)
	}
	for i := range stored {
		var (
			conn     inferencegw.ProviderConnector
			info     inferencegw.ProviderInfo
			buildErr error
		)
		if stored[i].fromConsole() {
			conn, info, buildErr = r.buildConsole(&stored[i])
		} else {
			conn, info, buildErr = buildConnector(ctx, &stored[i].Provider, r.secret, r.maxDecisionTimeout, r.logger)
		}
		infos = append(infos, info)
		if conn != nil {
			connectors[info.Name] = conn
		}
		r.writeStatus(ctx, &stored[i], buildErr)
	}
	if version != unreadVersion {
		r.loaded = version
	}
	return connectors, infos, nil
}

// Run reloads the providers into sink when the Applier signals a change, when
// another replica or a credential file changes, until ctx ends. A load that
// fails leaves sink as it was, and the next poll repeats it.
func (r *Registry) Run(ctx context.Context, sink providerSink) error {
	tick := time.NewTicker(r.poll)
	defer tick.Stop()
	cancelDiscovery := func() {}
	defer func() { cancelDiscovery() }()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.changed:
		case <-tick.C:
			if r.fingerprint(ctx) == r.loaded {
				continue
			}
		}
		time.Sleep(reloadDebounce)
		select {
		case <-r.changed:
		default:
		}
		connectors, infos, err := r.Load(ctx)
		if err != nil {
			r.logger.Error(ctx, "inference providers not reloaded", logging.Field{Key: "error", Value: err.Error()})
			continue
		}
		sink.SetProviders(connectors, infos)
		r.logger.Info(ctx, "inference providers loaded", logging.Field{Key: "providers", Value: len(connectors)})
		// A newer set supersedes the previous discovery; the sink also drops
		// results from a replaced set.
		cancelDiscovery()
		discoverCtx, cancel := context.WithTimeout(ctx, discoveryTimeout)
		cancelDiscovery = cancel
		go func() {
			if _, err := sink.ListModels(discoverCtx); err != nil {
				r.logger.Warn(ctx, "provider model discovery failed", logging.Field{Key: "error", Value: err.Error()})
			}
		}()
	}
}

// unreadVersion is the fingerprint of a store that did not answer.
const unreadVersion = "error"

// fingerprint identifies the providers and the credential files: the store's
// version and the names, sizes and modification times of the files.
func (r *Registry) fingerprint(ctx context.Context) string {
	version, err := r.store.Version(ctx)
	if err != nil {
		r.logger.Warn(ctx, "read the inference provider version", logging.Field{Key: "error", Value: err.Error()})
		return unreadVersion
	}
	var b strings.Builder
	b.WriteString(version)
	if r.secretsDir != "" {
		_ = filepath.WalkDir(r.secretsDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, statErr := os.Stat(path); statErr == nil {
				fmt.Fprintf(&b, "|%s:%d:%d", path, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

// secret reads one key of a credential file. It returns a *buildError, which
// names the Secret and the key and never a value, when the file is missing or empty.
func (r *Registry) secret(_ context.Context, name, key string) (string, error) {
	if r.secretsDir == "" || !validSecretPart(name) || !validSecretPart(key) {
		return "", buildErr(reasonSecretNotFound, "Secret %q is not available: no credential directory is configured, or the name is not a file name", name)
	}
	dir := filepath.Join(r.secretsDir, name)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return "", buildErr(reasonSecretNotFound, "Secret %q not found under the credential directory", name)
	}
	raw, err := os.ReadFile(filepath.Join(dir, key))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("read Secret %q: %w", name, err)
	}
	v := bytes.TrimSuffix(bytes.TrimSuffix(raw, []byte("\n")), []byte("\r"))
	if len(v) == 0 {
		return "", buildErr(reasonSecretKeyNotFound, "Secret %q has no key %q", name, key)
	}
	return string(v), nil
}

// validSecretPart reports whether s is one file name: a Secret or key cannot
// reach outside the credential directory.
func validSecretPart(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// writeStatus records the build outcome. It writes only a change. Every
// gateway replica computes the same status and calls it.
func (r *Registry) writeStatus(ctx context.Context, st *Stored, loadErr error) {
	p := &st.Provider
	cond := dv1.Condition{Type: conditionLoaded, Status: dv1.ConditionTrue, Reason: reasonLoaded,
		Message: "loaded by the inference gateway", ObservedGeneration: st.Generation}
	next := ip.Status{Phase: ip.PhaseReady, ProviderName: p.ProviderName(), ObservedGeneration: st.Generation}
	var be *buildError
	if errors.As(loadErr, &be) {
		cond.Status, cond.Reason, cond.Message = dv1.ConditionFalse, be.Reason, be.Message
		next.Phase = ip.PhaseInvalid
	}
	dv1.SetCondition(&next.Conditions, cond)
	if statusEqual(p.Status, next) {
		return
	}
	if err := r.store.SetStatus(ctx, p.Name, next); err != nil {
		r.logger.Warn(ctx, "record the inference provider status",
			logging.Field{Key: "inferenceprovider", Value: p.Name},
			logging.Field{Key: "error", Value: err.Error()})
	}
}

func statusEqual(a, b ip.Status) bool {
	if a.Phase != b.Phase || a.ProviderName != b.ProviderName || a.ObservedGeneration != b.ObservedGeneration {
		return false
	}
	ca, cb := dv1.FindCondition(a.Conditions, conditionLoaded), dv1.FindCondition(b.Conditions, conditionLoaded)
	return ca != nil && cb != nil && ca.Status == cb.Status && ca.Reason == cb.Reason && ca.Message == cb.Message
}
