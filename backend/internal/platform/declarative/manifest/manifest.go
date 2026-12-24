// Package manifest reads declarative resource files. A file holds one or more
// YAML (or JSON) documents of the shape apiVersion, kind, metadata, spec. The
// loader decodes each against the v1alpha1 types, applies the defaults and the
// validation of each kind, checks the rules that span
// resources (a name held twice, a namespace two tenants name) and resolves the
// tenant each resource belongs to.
package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	v1 "github.com/evoelsewhere/keelgate/backend/internal/platform/declarative/v1alpha1"
	ipv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/inferenceproviders/v1alpha1"
	siv1 "github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages/v1alpha1"
)

// SecretLabel marks the Secrets a TriggerSource, an Integration and an
// MCPServer may read from a manifest. A Secret without it is not offered.
const SecretLabel = "keelgate.evoelsewhere.asia/trigger-source"

// Sentinel errors of the loader.
var (
	// ErrSyntax is a document that is not valid YAML, or not an object.
	ErrSyntax = errors.New("cannot decode the document")
	// ErrUnknownKind is a document whose apiVersion and kind name no resource.
	ErrUnknownKind = errors.New("unknown apiVersion or kind")
	// ErrNamespace is a resource whose namespace belongs to no declared tenant,
	// or that sits in the wrong scope.
	ErrNamespace = errors.New("bad namespace")
	// ErrDuplicate is a name, role or model declared twice.
	ErrDuplicate = errors.New("declared twice")
)

// Resource is one decoded, defaulted and validated manifest.
type Resource struct {
	Kind      string
	Name      string
	Namespace string
	// Tenant is the id of the tenant that owns the resource, v1.SystemNamespace's
	// platform tenant (declarative.PlatformTenant) for platform-wide kinds, or ""
	// for a Secret and a KeelgateTenant.
	Tenant      string
	Annotations map[string]string
	Labels      map[string]string
	// Spec is the defaulted spec in the generic form. Typed is the validated
	// value of the kind's own type, such as *v1alpha1.Agent.
	Spec  map[string]any
	Typed any
	// File names the file and the document that declared the resource.
	File string
	// Owner names the Integration that projects the resource. It is set on the
	// children an Integration derives and on no declared resource.
	Owner string
	// Secret holds the data of a Secret resource.
	Secret map[string][]byte

	// ID is the id of a resource created in the console, or "" for one of a file.
	ID string
	// Secrets holds the credentials of a console resource. A resource that has
	// them reads no other Secret, and no other resource reads them.
	Secrets SecretStore
	// Unreadable is set on a console resource whose credential does not open.
	Unreadable bool
}

// Key identifies a resource in its set.
type Key struct{ Kind, Namespace, Name string }

// Key returns the resource's identity: kind, namespace and name.
func (r *Resource) Key() Key { return Key{r.Kind, r.Namespace, r.Name} }

// Repository is the resource's declarative.AnnotationRepository value.
func (r *Resource) Repository() string { return r.Annotations[declarative.AnnotationRepository] }

// UID is the stable id the resource carries to the services. A file has no
// object id, so it derives one from the kind, the tenant and the name: a
// resource keeps its id for as long as the three stay, and a recreated one
// under the same name is the same item. A console resource has an id of its
// own, and its UID says where it was created.
func (r *Resource) UID() string {
	if r.ID != "" {
		return declarative.ConsoleUID(r.ID)
	}
	sum := sha256.Sum256([]byte(r.Kind + "/" + r.Tenant + "/" + r.Name))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x50 // version 5 layout
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// Generation changes whenever the spec or the repository annotation does, as a
// resource's generation does when its spec changes. Services use it to record a
// failed apply once per change.
func (r *Resource) Generation() int64 {
	spec, _ := json.Marshal(r.Spec) // map keys marshal sorted
	sum := sha256.Sum256(append(spec, r.Repository()...))
	g := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	if g == 0 {
		g = 1
	}
	return g
}

// SpecJSON is the spec as the typed value marshals, which is what the services
// receive.
func (r *Resource) SpecJSON() (json.RawMessage, error) {
	switch t := r.Typed.(type) {
	case *v1.VirtualModel:
		return json.Marshal(t.Spec)
	case *v1.Environment:
		return json.Marshal(t.Spec)
	case *v1.Agent:
		return json.Marshal(t.Spec)
	case *v1.TriggerSource:
		return json.Marshal(t.Spec)
	case *v1.Trigger:
		return json.Marshal(t.Spec)
	case *v1.PolicyRole:
		return json.Marshal(t.Spec)
	case *v1.Grader:
		return json.Marshal(t.Spec)
	case *v1.SkillBundle:
		return json.Marshal(t.Spec)
	case *ipv1.InferenceProvider:
		return json.Marshal(t.Spec)
	case *siv1.SandboxImage:
		return json.Marshal(t.Spec)
	case *v1.KeelgateTenant:
		return json.Marshal(t.Spec)
	}
	return json.Marshal(r.Spec)
}

// Set is every resource a directory declares.
type Set struct {
	// Resources are in file order, files in path order.
	Resources []*Resource
	byKey     map[Key]*Resource
	// namespaces maps a namespace to the id of the tenant that holds it.
	namespaces map[string]string
	// External supplies the Secrets that no manifest declares.
	External SecretStore
}

// SecretStore reads a Secret that no manifest declares, such as a file a
// secret manager mounts.
type SecretStore interface {
	// Secret returns the data of the Secret, or ok false when it has none.
	Secret(namespace, name string) (data map[string][]byte, ok bool)
}

// Get returns the resource with the key, or nil.
func (s *Set) Get(k Key) *Resource { return s.byKey[k] }

// OfKind returns the resources of one kind, in file order.
func (s *Set) OfKind(kind string) []*Resource {
	var out []*Resource
	for _, r := range s.Resources {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// Tenants returns the KeelgateTenant resources in id order.
func (s *Set) Tenants() []*Resource {
	out := s.OfKind(v1.KindKeelgateTenant)
	slices.SortFunc(out, func(a, b *Resource) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// SecretData returns the data of a Secret in the namespace, from a manifest
// first and from the external store second. fromManifest reports where it came
// from, and labeled whether it carries SecretLabel: a Secret from the external
// store is labeled by being there.
func (s *Set) SecretData(namespace, name string) (data map[string][]byte, labeled, ok bool) {
	if r := s.byKey[Key{v1.KindSecret, namespace, name}]; r != nil {
		return r.Secret, r.Labels[SecretLabel] == "true", true
	}
	if s.External != nil {
		if d, found := s.External.Secret(namespace, name); found {
			return d, true, true
		}
	}
	return nil, false, false
}

// SecretDataOf is SecretData for a reference of the resource r.
func (s *Set) SecretDataOf(r *Resource, name string) (data map[string][]byte, labeled, ok bool) {
	if r.Secrets != nil {
		d, found := r.Secrets.Secret(r.Namespace, name)
		return d, found, found
	}
	return s.SecretData(r.Namespace, name)
}

// FileError is a problem in one file.
type FileError struct {
	File string
	Err  error
}

func (e *FileError) Error() string { return e.File + ": " + e.Err.Error() }
func (e *FileError) Unwrap() error { return e.Err }

// LoadDir reads every .yaml, .yml and .json file under dir, in path order. It
// returns the Set and every problem it found, so one bad file does not hide
// another. A non-nil error means the Set must not be applied.
func LoadDir(dir string, external SecretStore) (*Set, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			// A dot directory is not configuration: .git, editor state, the
			// ..data links a mounted volume keeps.
			if path != dir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".yaml", ".yml", ".json":
			if !strings.HasPrefix(name, ".") {
				files = append(files, path)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	slices.Sort(files)

	set := &Set{byKey: map[Key]*Resource{}, namespaces: map[string]string{}, External: external}
	var errs []error
	for _, f := range files {
		rel, relErr := filepath.Rel(dir, f)
		if relErr != nil {
			rel = f
		}
		data, readErr := os.ReadFile(f)
		if readErr != nil {
			errs = append(errs, &FileError{File: rel, Err: readErr})
			continue
		}
		rs, decodeErrs := decodeFile(filepath.ToSlash(rel), data)
		errs = append(errs, decodeErrs...)
		set.Resources = append(set.Resources, rs...)
	}
	errs = append(errs, set.index()...)
	errs = append(errs, set.checkTenants()...)
	errs = append(errs, set.assign()...)
	errs = append(errs, set.checkUnique()...)
	return set, errors.Join(errs...)
}

// LoadBytes decodes one in-memory document stream, named name in errors. The
// tests and the loader share it.
func LoadBytes(name string, data []byte) (*Set, error) {
	set := &Set{byKey: map[Key]*Resource{}, namespaces: map[string]string{}}
	rs, errs := decodeFile(name, data)
	set.Resources = rs
	errs = append(errs, set.index()...)
	errs = append(errs, set.checkTenants()...)
	errs = append(errs, set.assign()...)
	errs = append(errs, set.checkUnique()...)
	return set, errors.Join(errs...)
}

// LoadRepository decodes the files of an import from a repository, by path. Every resource belongs to tenant and is of
// one of the kinds. It returns the Set and every problem it found. A non-nil error means the Set must not be applied.
func LoadRepository(files map[string][]byte, tenant string, kinds ...string) (*Set, error) {
	set := &Set{byKey: map[Key]*Resource{}, namespaces: map[string]string{tenant: tenant}}
	var errs []error
	for _, file := range slices.Sorted(maps.Keys(files)) {
		rs, decodeErrs := decodeFile(file, files[file])
		errs = append(errs, decodeErrs...)
		for _, r := range rs {
			switch {
			case !slices.Contains(kinds, r.Kind):
				errs = append(errs, &FileError{File: r.File, Err: fmt.Errorf("%w: a repository can hold %s, and this is a %s", ErrUnknownKind, strings.Join(kinds, ", "), r.Kind)})
			case r.Namespace != "":
				errs = append(errs, &FileError{File: r.File, Err: fmt.Errorf("%w: leave metadata.namespace out: %s %q goes to the organization that imports it", ErrNamespace, r.Kind, r.Name)})
			default:
				r.Namespace, r.Tenant = tenant, tenant
				set.Resources = append(set.Resources, r)
			}
		}
	}
	errs = append(errs, set.index()...)
	errs = append(errs, set.checkUnique()...)
	return set, errors.Join(errs...)
}

// decodeFile splits a file into documents and decodes each.
func decodeFile(file string, data []byte) ([]*Resource, []error) {
	var out []*Resource
	var errs []error
	for i, doc := range splitDocuments(data) {
		where := fmt.Sprintf("%s (document %d)", file, i+1)
		var raw map[string]any
		if err := yaml.Unmarshal(doc, &raw); err != nil {
			errs = append(errs, &FileError{File: where, Err: fmt.Errorf("%w: %w", ErrSyntax, err)})
			continue
		}
		if len(raw) == 0 {
			continue // a comment-only or empty document
		}
		r, err := decodeResource(where, raw)
		if err != nil {
			errs = append(errs, &FileError{File: where, Err: err})
			continue
		}
		out = append(out, r)
	}
	return out, errs
}

// documentMarker reports whether the line starts or ends a YAML document, and returns what follows the marker. A document
// that is not split off here is dropped without an error, since the decoder reads the first one only.
func documentMarker(line []byte) (rest []byte, ok bool) {
	for _, marker := range []string{"---", "..."} {
		if rest, ok = bytes.CutPrefix(line, []byte(marker)); ok && (len(rest) == 0 || bytes.ContainsRune([]byte(" \t\n"), rune(rest[0]))) {
			// A line cannot start with a tab.
			return bytes.TrimLeft(rest, " \t"), true
		}
	}
	return nil, false
}

// splitDocuments splits a YAML stream on its document separators.
func splitDocuments(data []byte) [][]byte {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	var docs [][]byte
	var cur []byte
	flush := func() {
		if len(bytes.TrimSpace(cur)) > 0 {
			docs = append(docs, cur)
		}
		cur = nil
	}
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		// What follows a marker on its line, such as a comment, belongs to the next document.
		if rest, ok := documentMarker(line); ok {
			flush()
			line = rest
		}
		cur = append(cur, line...)
	}
	flush()
	return docs
}

// decoder maps a kind to the function that decodes and validates its spec.
type kindInfo struct {
	// platform kinds live in the system namespace and belong to no tenant.
	platform bool
	// decode builds the typed value from the strict JSON of the whole document.
	decode func(data []byte) (typed any, validate func() error, err error)
}

func strictDecode[T any](data []byte, v *T) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after the document")
	}
	return nil
}

func entry[T any, P interface {
	*T
	Validate() error
}]() func([]byte) (any, func() error, error) {
	return func(data []byte) (any, func() error, error) {
		var v T
		if err := strictDecode(data, &v); err != nil {
			return nil, nil, err
		}
		p := P(&v)
		return p, p.Validate, nil
	}
}

var kinds = map[string]kindInfo{
	v1.KindVirtualModel:      {platform: true, decode: entry[v1.VirtualModel]()},
	v1.KindEnvironment:       {decode: entry[v1.Environment]()},
	v1.KindAgent:             {decode: entry[v1.Agent]()},
	v1.KindTriggerSource:     {decode: entry[v1.TriggerSource]()},
	v1.KindTrigger:           {decode: entry[v1.Trigger]()},
	v1.KindPolicyRole:        {decode: entry[v1.PolicyRole]()},
	v1.KindGrader:            {decode: entry[v1.Grader]()},
	v1.KindSkillBundle:       {decode: entry[v1.SkillBundle]()},
	v1.KindKeelgateTenant:    {platform: true, decode: entry[v1.KeelgateTenant]()},
	v1.KindInferenceProvider: {platform: true, decode: entry[ipv1.InferenceProvider]()},
	v1.KindSandboxImage:      {decode: entry[siv1.SandboxImage]()},
	v1.KindConnection:        {decode: entry[v1.Connection]()},
	v1.KindMCPServer:         {decode: entry[v1.MCPServer]()},
	v1.KindOAuthClient:       {decode: entry[v1.OAuthClient]()},
	v1.KindSkillMarketplace:  {decode: entry[v1.SkillMarketplace]()},
	v1.KindIntegration:       {decode: entry[v1.Integration]()},
}

// PlatformWide reports whether a kind belongs to the platform and not to a tenant.
func PlatformWide(kind string) bool { return kinds[kind].platform }

// decodeResource decodes one document.
func decodeResource(where string, raw map[string]any) (*Resource, error) {
	apiVersion, _ := raw["apiVersion"].(string)
	kind, _ := raw["kind"].(string)
	meta, _ := raw["metadata"].(map[string]any)
	if kind == v1.KindSecret && apiVersion == "v1" {
		return decodeSecret(raw, meta)
	}
	if apiVersion != v1.APIVersion {
		return nil, fmt.Errorf("%w: apiVersion %q, want %s", ErrUnknownKind, apiVersion, v1.APIVersion)
	}
	info, ok := kinds[kind]
	if !ok {
		return nil, fmt.Errorf("%w: kind %q", ErrUnknownKind, kind)
	}
	if spec, isMap := raw["spec"].(map[string]any); isMap {
		v1.ApplyDefaults(kind, spec)
	} else if raw["spec"] == nil {
		raw["spec"] = map[string]any{}
	}
	body, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSyntax, err)
	}
	typed, validate, err := info.decode(body)
	if err != nil {
		return nil, fmt.Errorf("%s %q: %w", kind, nameOf(meta), err)
	}
	if err := validate(); err != nil {
		return nil, fmt.Errorf("%s %q: %w", kind, nameOf(meta), err)
	}
	r := &Resource{
		Kind: kind, Name: nameOf(meta), Namespace: stringOf(meta["namespace"]),
		Annotations: stringMap(meta["annotations"]), Labels: stringMap(meta["labels"]),
		Typed: typed, File: where,
	}
	r.Spec, _ = raw["spec"].(map[string]any)
	if info.platform {
		r.Tenant = declarative.PlatformTenant
	}
	return r, nil
}

func decodeSecret(raw, meta map[string]any) (*Resource, error) {
	r := &Resource{
		Kind: v1.KindSecret, Name: nameOf(meta), Namespace: stringOf(meta["namespace"]),
		Annotations: stringMap(meta["annotations"]), Labels: stringMap(meta["labels"]),
		Secret: map[string][]byte{},
	}
	if r.Name == "" {
		return nil, errors.New("Secret: metadata.name must not be empty")
	}
	for k, v := range stringMap(raw["data"]) {
		b, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return nil, fmt.Errorf("Secret %q: data.%s is not base64", r.Name, k)
		}
		r.Secret[k] = b
	}
	for k, v := range stringMap(raw["stringData"]) {
		r.Secret[k] = []byte(v)
	}
	return r, nil
}

func nameOf(meta map[string]any) string { return stringOf(meta["name"]) }

func stringOf(v any) string {
	s, _ := v.(string)
	return s
}

func stringMap(v any) map[string]string {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, e := range m {
		if s, isStr := e.(string); isStr {
			out[k] = s
		}
	}
	return out
}

// index records each resource under its key and rejects a second one.
func (s *Set) index() []error {
	var errs []error
	for _, r := range s.Resources {
		if r.Kind == v1.KindKeelgateTenant {
			r.Namespace = "" // a tenant has no namespace of its own
		}
		if prev, dup := s.byKey[r.Key()]; dup {
			errs = append(errs, &FileError{File: r.File, Err: fmt.Errorf("%w: %s %q is also declared in %s", ErrDuplicate, r.Kind, r.Name, prev.File)})
			continue
		}
		s.byKey[r.Key()] = r
	}
	return errs
}

// checkTenants applies the rules between tenants: a namespace is never the
// system namespace and never two tenants'. Files have no creation time, so the
// tenant whose id sorts first keeps a contested namespace or email domain.
func (s *Set) checkTenants() []error {
	var errs []error
	tenants := s.Tenants()
	for _, t := range tenants {
		spec := t.Typed.(*v1.KeelgateTenant).Spec
		ns := spec.NamespaceOf(t.Name)
		if ns == v1.SystemNamespace {
			errs = append(errs, &FileError{File: t.File, Err: fmt.Errorf("%w: tenant %q names the system namespace", ErrNamespace, t.Name)})
			continue
		}
		if owner, taken := s.namespaces[ns]; taken {
			errs = append(errs, &FileError{File: t.File, Err: fmt.Errorf("%w: namespace %q of tenant %q belongs to tenant %q", ErrNamespace, ns, t.Name, owner)})
			continue
		}
		s.namespaces[ns] = t.Name
	}
	for _, t := range tenants {
		if msg := emailDomainConflict(t, tenants); msg != "" {
			errs = append(errs, &FileError{File: t.File, Err: fmt.Errorf("tenant %q: %s", t.Name, msg)})
		}
	}
	return errs
}

// assign gives every resource its namespace and tenant. A resource with no
// namespace takes the namespace of the only tenant the directory declares, or
// the system namespace for a platform-wide kind.
func (s *Set) assign() []error {
	var errs []error
	only := ""
	if t := s.Tenants(); len(t) == 1 {
		only = t[0].TenantSpec().NamespaceOf(t[0].Name)
	}
	for _, r := range s.Resources {
		if r.Kind == v1.KindKeelgateTenant {
			continue
		}
		if err := s.place(r, only); err != nil {
			errs = append(errs, &FileError{File: r.File, Err: err})
			continue
		}
		s.byKey[r.Key()] = r
	}
	return errs
}

// place sets the namespace and tenant of one resource. only is the namespace of the directory's one tenant, or "".
func (s *Set) place(r *Resource, only string) error {
	if r.Namespace == "" {
		if r.Namespace = defaultNamespace(r, only); r.Namespace == "" {
			return fmt.Errorf("%w: %s %q needs metadata.namespace: the directory does not declare exactly one tenant", ErrNamespace, r.Kind, r.Name)
		}
	}
	delete(s.byKey, r.Key()) // re-key under the namespace it now has
	tenant, err := s.tenantOf(r)
	if err != nil {
		return err
	}
	r.Tenant = tenant
	if prev, dup := s.byKey[r.Key()]; dup && prev != r {
		return fmt.Errorf("%w: %s %q is also declared in %s", ErrDuplicate, r.Kind, r.Name, prev.File)
	}
	return nil
}

// defaultNamespace is the namespace of a resource that names none, or "" when it must name one.
func defaultNamespace(r *Resource, only string) string {
	role, isRole := r.Typed.(*v1.PolicyRole)
	// A role that names its tenant is a platform administrator's.
	if kinds[r.Kind].platform && r.Kind != v1.KindSecret || isRole && role.Spec.Tenant != "" {
		return v1.SystemNamespace
	}
	return only
}

// tenantOf returns the tenant of a resource from its kind and namespace.
func (s *Set) tenantOf(r *Resource) (string, error) {
	if r.Namespace == v1.SystemNamespace {
		id, err := systemTenant(r)
		if _, isRole := r.Typed.(*v1.PolicyRole); err == nil && isRole && s.Get(Key{Kind: v1.KindKeelgateTenant, Name: id}) == nil {
			return "", fmt.Errorf("%w: PolicyRole %q names tenant %q, which the directory does not declare", ErrNamespace, r.Name, id)
		}
		return id, err
	}
	if kinds[r.Kind].platform {
		return "", fmt.Errorf("%w: a %s must be in the %s namespace", ErrNamespace, r.Kind, v1.SystemNamespace)
	}
	id, ok := s.namespaces[r.Namespace]
	if !ok {
		return "", fmt.Errorf("%w: namespace %q belongs to no tenant of the directory", ErrNamespace, r.Namespace)
	}
	if role, isRole := r.Typed.(*v1.PolicyRole); isRole && role.Spec.Tenant != "" {
		return "", fmt.Errorf("%w: spec.tenant is allowed only in the %s namespace", ErrNamespace, v1.SystemNamespace)
	}
	return id, nil
}

// systemTenant returns the tenant of a resource in the system namespace.
func systemTenant(r *Resource) (string, error) {
	if role, isRole := r.Typed.(*v1.PolicyRole); isRole {
		if role.Spec.Tenant == "" {
			return "", fmt.Errorf("%w: a PolicyRole in the %s namespace must set spec.tenant", ErrNamespace, v1.SystemNamespace)
		}
		return role.Spec.Tenant, nil
	}
	// A global MCPServer is platform-wide. A Secret there is read by platform kinds.
	if kinds[r.Kind].platform || r.Kind == v1.KindMCPServer || r.Kind == v1.KindSecret {
		return declarative.PlatformTenant, nil
	}
	return "", fmt.Errorf("%w: a %s cannot be in the %s namespace", ErrNamespace, r.Kind, v1.SystemNamespace)
}

// TenantSpec returns the typed spec of a KeelgateTenant resource.
func (r *Resource) TenantSpec() v1.KeelgateTenantSpec { return r.Typed.(*v1.KeelgateTenant).Spec }
