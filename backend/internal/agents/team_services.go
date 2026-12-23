package agents

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/go-containerregistry/pkg/name"

	platformconns "github.com/evoelsewhere/keelgate/backend/internal/platform/connections"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/declarative"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/events"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/quantity"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/sandboximages"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/secretbox"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"
)

// The services of a team's own (docs/adr/2026-12-23-environment-software-and-sizes.md, D10). They are checked against
// their registry and pinned as the sandbox images of the console are, and join the catalog as custom/<name>, so that
// the runtime sees one kind of service.

const (
	// teamServiceKind names the kind in the place its credentials are sealed for.
	teamServiceKind = "SandboxService"
	// teamServiceVersion is the only version of a team's service: a new image replaces the old one.
	teamServiceVersion = "1"

	maxTeamServices    = 50
	maxServiceName     = 40
	maxServicePorts    = 16
	maxServiceArgs     = 64
	maxServiceArgBytes = 4 << 10
	maxServiceFolders  = 8
	minServiceMemory   = 16 << 20
	maxServiceMemory   = 64 << 30
	maxStartSeconds    = 600

	errCodeServiceInUse = "service_in_use"
)

var (
	errServiceNameTaken = errors.New("a service with this name already exists")
	errServiceVersion   = errors.New("the service changed since it was read; reload it and try again")
)

// serviceInUseError refuses to delete a service environments name.
type serviceInUseError struct{ Environments []string }

func (e *serviceInUseError) Error() string {
	return "environments use this service: " + strings.Join(e.Environments, ", ")
}

// TeamServiceSpec is what a person gave of a service of the team's own.
type TeamServiceSpec struct {
	Image       string   `json:"image"`
	Description string   `json:"description"`
	Usage       string   `json:"usage"`
	Port        int      `json:"port"`
	AlsoPorts   []int    `json:"also_ports,omitempty"`
	User        string   `json:"user"`
	Command     []string `json:"command,omitempty"`
	// Env is the environment of the service's container, and Variables are set in the sandbox. A value may hold
	// "{{password}}" and is never a secret.
	Env          map[string]string `json:"env,omitempty"`
	Variables    map[string]string `json:"variables,omitempty"`
	Volumes      []string          `json:"volumes,omitempty"`
	Tmpfs        []string          `json:"tmpfs,omitempty"`
	Memory       string            `json:"memory"`
	StartSeconds int               `json:"start_seconds"`
}

// TeamServiceRecord is a stored service. Digest is what the image reference resolved to.
type TeamServiceRecord struct {
	TenantID  string
	Name      string
	Spec      TeamServiceSpec
	Digest    string
	Version   int64
	CreatedBy string
	UpdatedBy string
	// SealedCredentials are the registry user and password, sealed for the tenant, the name and RegistryHost.
	SealedCredentials string
	RegistryHost      string
	DownloadError     string
	DownloadFailedAt  *time.Time
}

// pinned is the repository of the image at its digest, as the runtime pulls it.
func (r TeamServiceRecord) pinned() string {
	return imageRepository(r.Spec.Image) + "@" + r.Digest
}

// imageRepository is a reference without its tag and digest.
func imageRepository(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if colon := strings.LastIndex(ref, ":"); colon > strings.LastIndex(ref, "/") {
		ref = ref[:colon]
	}
	return ref
}

// entry is the service as an entry of the catalog.
func (r TeamServiceRecord) entry() software.Entry {
	tag, _, _ := strings.Cut(r.Spec.Image, "@")
	s := r.Spec
	return software.Entry{
		Name: software.CustomPrefix + r.Name, Label: r.Name, Group: software.CustomGroup, Description: s.Description,
		Default:  teamServiceVersion,
		Versions: []software.Version{{Version: teamServiceVersion, Tag: tag, Digest: r.Digest}},
		Port:     s.Port, AlsoPorts: s.AlsoPorts, User: s.User, Command: s.Command, Env: s.Env, Volumes: s.Volumes,
		Tmpfs: s.Tmpfs, Memory: s.Memory, StartSeconds: s.StartSeconds, Variables: s.Variables, Usage: s.Usage,
	}
}

var (
	serviceUser = regexp.MustCompile(`^[1-9][0-9]{0,8}:[1-9][0-9]{0,8}$`)
	// A variable of a service's own container may hold dots, as settings of some servers do.
	serviceSetting = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
)

// teamServiceStore is what the services need of the rows.
type teamServiceStore interface {
	GetTeamService(ctx context.Context, tenantID, name string) (*TeamServiceRecord, error)
	ListTeamServices(ctx context.Context, tenantID string) ([]TeamServiceRecord, error)
	InsertTeamService(ctx context.Context, r TeamServiceRecord) error
	UpdateTeamService(ctx context.Context, r TeamServiceRecord, rotated bool) (TeamServiceRecord, error)
	DeleteTeamService(ctx context.Context, tenantID, name string) error
	SetServiceDownload(ctx context.Context, tenantID, name, digest, problem string) error
}

// TeamServices adds, changes, checks and deletes the services of a team, and puts them into the catalog. registry
// reads their registries through a transport that admits only the addresses the console may reach.
type TeamServices struct {
	store    teamServiceStore
	registry sandboximages.Registry
	puller   consolePuller // nil downloads nothing ahead
	box      *secretbox.Box
	tenants  authoringSwitch
	logger   logging.Logger
}

// NewTeamServices returns the service of the team's services.
func NewTeamServices(store teamServiceStore, registry sandboximages.Registry, puller consolePuller, box *secretbox.Box,
	tenants authoringSwitch, logger logging.Logger,
) *TeamServices {
	return &TeamServices{store: store, registry: registry, puller: puller, box: box, tenants: tenants, logger: logger}
}

// Catalog is base with the tenant's services added. A stored service the catalog no longer accepts is left out, so
// that it cannot take the other services with it.
func (s *TeamServices) Catalog(ctx context.Context, tenantID string, base software.Catalog) (software.Catalog, error) {
	recs, err := s.store.ListTeamServices(ctx, tenantID)
	if err != nil {
		return base, fmt.Errorf("list the services of the team: %w", err)
	}
	for _, r := range recs {
		extended, err := base.Extend(r.entry())
		if err != nil {
			s.logger.Warn(ctx, "a service of the team is left out of the catalog",
				logging.Field{Key: "service", Value: r.Name}, logging.Field{Key: "error", Value: err.Error()})
			continue
		}
		base = extended
	}
	return base, nil
}

// TeamServiceRequest is the body of a create, a change and a check of a service. An absent field of a change keeps
// its value.
type TeamServiceRequest struct {
	Name         string             `json:"name"`
	Image        *string            `json:"image"`
	Description  *string            `json:"description"`
	Usage        *string            `json:"usage"`
	Port         *int               `json:"port"`
	AlsoPorts    *[]int             `json:"also_ports"`
	User         *string            `json:"user"`
	Command      *[]string          `json:"command"`
	Env          *map[string]string `json:"env"`
	Variables    *map[string]string `json:"variables"`
	Volumes      *[]string          `json:"volumes"`
	Tmpfs        *[]string          `json:"tmpfs"`
	Memory       *string            `json:"memory"`
	StartSeconds *int               `json:"start_seconds"`
	// Username and Password are the registry credentials. In a change both absent keep the stored ones, and both ""
	// remove them.
	Username *secretbox.Secret `json:"username"`
	Password *secretbox.Secret `json:"password"`
	// Version is the version of the service a change was made on.
	Version int64 `json:"version"`
}

func (req TeamServiceRequest) login() (registryLogin, bool, error) {
	return ImageRequest{Username: req.Username, Password: req.Password}.login()
}

func set[T any](to *T, from *T) {
	if from != nil {
		*to = *from
	}
}

// spec is base with the fields the request names.
func (req TeamServiceRequest) spec(base TeamServiceSpec) TeamServiceSpec {
	set(&base.Image, req.Image)
	set(&base.Description, req.Description)
	set(&base.Usage, req.Usage)
	set(&base.Port, req.Port)
	set(&base.AlsoPorts, req.AlsoPorts)
	set(&base.User, req.User)
	set(&base.Command, req.Command)
	set(&base.Env, req.Env)
	set(&base.Variables, req.Variables)
	set(&base.Volumes, req.Volumes)
	set(&base.Tmpfs, req.Tmpfs)
	set(&base.Memory, req.Memory)
	set(&base.StartSeconds, req.StartSeconds)
	base.Image = strings.TrimSpace(base.Image)
	base.Description = strings.TrimSpace(base.Description)
	base.Usage = strings.TrimSpace(base.Usage)
	base.User = strings.TrimSpace(base.User)
	base.Memory = strings.TrimSpace(base.Memory)
	return base
}

// checkServiceReference refuses a reference that moves without anybody seeing it: a catalog entry names a version.
func checkServiceReference(ref string) (string, error) {
	host, err := checkReference(ref)
	if err != nil {
		return "", err
	}
	if strings.Contains(ref, "@") {
		return host, nil
	}
	tag, err := name.NewTag(ref, name.WithDefaultTag(""))
	if err != nil || tag.TagStr() == "" || tag.TagStr() == "latest" {
		return "", invalidField("image", "name a version tag or a digest, not latest")
	}
	return host, nil
}

// checkServiceSpec holds a service to the rules of a catalog entry, each refusal naming its field.
func checkServiceSpec(spec TeamServiceSpec) error {
	switch {
	case spec.Description == "" || len(spec.Description) > maxImageDescription:
		return invalidField("description", "say what the service is, in at most 1024 characters")
	case spec.Usage == "" || utf8.RuneCountInString(spec.Usage) > software.MaxUsage:
		return invalidField("usage", "say how an agent uses the service, in at most 300 characters")
	case !validServicePort(spec.Port):
		return invalidField("port", "give the port the service listens on")
	case !validServicePorts(spec.Port, spec.AlsoPorts):
		return invalidField("also_ports", "name at most 16 other ports, each once")
	case !serviceUser.MatchString(spec.User):
		return invalidField("user", "give the user as uid:gid, such as 1000:1000. A service never runs as root")
	case spec.StartSeconds < 1 || spec.StartSeconds > maxStartSeconds:
		return invalidField("start_seconds", "give a start time of 1 to 600 seconds")
	}
	return checkServiceContainer(spec)
}

// checkServiceContainer holds what the container of a service is given to the rules.
func checkServiceContainer(spec TeamServiceSpec) error {
	if m, err := quantity.Parse(spec.Memory); err != nil || m < minServiceMemory || m > maxServiceMemory {
		return invalidField("memory", "give a memory limit from 16Mi to 64Gi, such as 512Mi")
	}
	if err := checkServiceCommand(spec.Command); err != nil {
		return err
	}
	seen := map[string]bool{}
	if err := checkServiceFolders("volumes", spec.Volumes, seen); err != nil {
		return err
	}
	if err := checkServiceFolders("tmpfs", spec.Tmpfs, seen); err != nil {
		return err
	}
	if err := checkServiceValues("env", spec.Env, serviceSetting.MatchString); err != nil {
		return err
	}
	return checkServiceValues("variables", spec.Variables, func(n string) bool {
		return variableName.MatchString(n) && platformconns.ValidPlaceholderEnvName(n) &&
			!slices.Contains(platformVariables, strings.ToUpper(n))
	})
}

func validServicePort(p int) bool { return p >= 1 && p <= 65535 }

func validServicePorts(port int, also []int) bool {
	if len(also) > maxServicePorts {
		return false
	}
	seen := map[int]bool{port: true}
	for _, p := range also {
		if !validServicePort(p) || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

func checkServiceCommand(command []string) error {
	bad := func(a string) bool {
		return len(a) > maxServiceArgBytes || !utf8.ValidString(a) || strings.ContainsRune(a, 0)
	}
	if len(command) > maxServiceArgs || slices.ContainsFunc(command, bad) {
		return invalidField("command", "give at most 64 arguments of at most 4096 bytes of text each")
	}
	return nil
}

// checkServiceFolders refuses a folder the service could not be given, and one named twice.
func checkServiceFolders(field string, folders []string, seen map[string]bool) error {
	if len(folders) > maxServiceFolders {
		return invalidField(field, "give at most 8 folders")
	}
	for _, dir := range folders {
		top, _, _ := strings.Cut(strings.TrimPrefix(dir, "/"), "/")
		if !path.IsAbs(dir) || path.Clean(dir) != dir || dir == "/" || len(dir) > 256 ||
			strings.ContainsAny(dir, "\x00\n:") || top == "proc" || top == "sys" || top == "dev" || seen[dir] {
			return invalidField(field, fmt.Sprintf("%q is not a folder the service can write to, or is named twice", dir))
		}
		seen[dir] = true
	}
	return nil
}

// checkServiceValues refuses names that cannot be set and values that look like a key. No error repeats a value.
func checkServiceValues(field string, values map[string]string, valid func(string) bool) error {
	if len(values) > maxVariables {
		return invalidField(field, "give at most 100 variables")
	}
	for _, n := range slices.Sorted(maps.Keys(values)) {
		v := values[n]
		switch {
		case len(n) > 128 || !valid(n):
			return invalidField(field, fmt.Sprintf("%q cannot be set: it is not a variable name, or the platform sets it", n))
		case len(v) > maxServiceArgBytes || !utf8.ValidString(v) || strings.ContainsRune(v, 0):
			return invalidField(field, n+" is not text of at most 4096 bytes")
		case knownKeys.MatchString(v):
			return invalidField(field, n+" looks like a key. A variable is not a secret: use {{password}} or a connection")
		}
	}
	return nil
}

func (s *TeamServices) place(tenantID, serviceName, host string) string {
	return secretbox.ConsoleCredentialPlace(teamServiceKind, tenantID, serviceName, "registry/"+host)
}

func (s *TeamServices) seal(tenantID, serviceName, host string, l registryLogin) (string, error) {
	return sealLogin(s.box, s.place(tenantID, serviceName, host), l)
}

func (s *TeamServices) open(r TeamServiceRecord) (registryLogin, error) {
	return openLogin(s.box, s.place(r.TenantID, r.Name, r.RegistryHost), r.SealedCredentials)
}

func (s *TeamServices) writable(tenantID string) error {
	if !s.tenants.APIAuthoringEnabled(tenantID) {
		return declarative.ErrAPIAuthoringDisabled
	}
	return nil
}

// resolve reads the image and returns what its registry says.
func (s *TeamServices) resolve(ctx context.Context, ref, host string, l registryLogin) (sandboximages.ImageConfig, error) {
	auth, err := l.pullAuth(host)
	if err != nil {
		return sandboximages.ImageConfig{}, err
	}
	cfg, err := sandboximages.Check(ctx, s.registry, ref, auth)
	if err != nil {
		return cfg, registryRefusal(err, l)
	}
	return cfg, nil
}

// TeamServiceCheck is what a check of a reference that is not saved found.
type TeamServiceCheck struct {
	Image  string `json:"image"`
	Digest string `json:"digest"`
	// User is the user the image runs as by itself, "" when it names none.
	User string `json:"user,omitempty"`
	// Ports, Command and Volumes are what the image says, to start the form from. A value the form would refuse is
	// left out.
	Ports   []int    `json:"ports,omitempty"`
	Command []string `json:"command,omitempty"`
	Volumes []string `json:"volumes,omitempty"`
}

// imagePorts are the TCP ports an image exposes, lowest first.
func imagePorts(exposed []string) []int {
	var out []int
	for _, e := range exposed {
		number, protocol, _ := strings.Cut(e, "/")
		p, err := strconv.Atoi(number)
		if err == nil && (protocol == "" || protocol == "tcp") && validServicePort(p) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out[:min(len(out), maxServicePorts)]
}

// imageFolders are the volumes of an image that a service could be given.
func imageFolders(volumes []string) []string {
	var out []string
	for _, dir := range volumes {
		if len(out) < maxServiceFolders && checkServiceFolders("volumes", []string{dir}, map[string]bool{}) == nil {
			out = append(out, dir)
		}
	}
	return out
}

// Check reads a reference that is not saved, so that a form can show the verdict before it asks for the rest.
func (s *TeamServices) Check(ctx context.Context, tenantID string, req TeamServiceRequest) (TeamServiceCheck, error) {
	if err := s.writable(tenantID); err != nil {
		return TeamServiceCheck{}, err
	}
	ref := req.spec(TeamServiceSpec{}).Image
	host, err := checkServiceReference(ref)
	if err != nil {
		return TeamServiceCheck{}, err
	}
	l, _, err := req.login()
	if err != nil {
		return TeamServiceCheck{}, err
	}
	cfg, err := s.resolve(ctx, ref, host, l)
	if err != nil {
		return TeamServiceCheck{}, err
	}
	out := TeamServiceCheck{
		Image: ref, Digest: cfg.Digest, User: cfg.User,
		Ports: imagePorts(cfg.ExposedPorts), Volumes: imageFolders(cfg.Volumes),
	}
	if checkServiceCommand(cfg.Cmd) == nil {
		out.Command = cfg.Cmd
	}
	return out, nil
}

// Create checks, pins and saves a service.
func (s *TeamServices) Create(ctx context.Context, tenantID, principalID string, req TeamServiceRequest) (TeamServiceRecord, error) {
	var none TeamServiceRecord
	if err := s.writable(tenantID); err != nil {
		return none, err
	}
	if !isDNS1123Label(req.Name) || len(req.Name) > maxServiceName {
		return none, invalidField("name", "the name must be at most 40 lower-case letters, digits and hyphens")
	}
	spec := req.spec(TeamServiceSpec{StartSeconds: 60, Memory: "512Mi"})
	host, err := checkServiceReference(spec.Image)
	if err != nil {
		return none, err
	}
	if err = checkServiceSpec(spec); err != nil {
		return none, err
	}
	l, _, err := req.login()
	if err != nil {
		return none, err
	}
	if err = s.roomFor(ctx, tenantID, req.Name); err != nil {
		return none, err
	}
	cfg, err := s.resolve(ctx, spec.Image, host, l)
	if err != nil {
		return none, err
	}
	rec := TeamServiceRecord{
		TenantID: tenantID, Name: req.Name, Spec: spec, Digest: cfg.Digest, Version: 1,
		CreatedBy: principalID, UpdatedBy: principalID, RegistryHost: host,
	}
	// The catalog has the last word, so that what is stored can always be resolved.
	if _, err = software.Default().Extend(rec.entry()); err != nil {
		return none, invalidField("name", err.Error())
	}
	if rec.SealedCredentials, err = s.seal(tenantID, rec.Name, host, l); err != nil {
		return none, err
	}
	if err = s.store.InsertTeamService(ctx, rec); errors.Is(err, errServiceNameTaken) {
		return none, serviceTaken()
	} else if err != nil {
		return none, err
	}
	if l.set() {
		s.download(ctx, rec, l)
	}
	return rec, nil
}

// roomFor refuses a name the tenant holds, and a service over the number it may have.
func (s *TeamServices) roomFor(ctx context.Context, tenantID, serviceName string) error {
	held, err := s.store.ListTeamServices(ctx, tenantID)
	if err != nil {
		return err
	}
	if len(held) >= maxTeamServices {
		return invalidField("name", "an organization has at most 50 services of its own")
	}
	if slices.ContainsFunc(held, func(r TeamServiceRecord) bool { return r.Name == serviceName }) {
		return serviceTaken()
	}
	return nil
}

func serviceTaken() error {
	return unprocessable("resource_exists", errServiceNameTaken.Error(), map[string]any{"field": "name"})
}

// held returns the tenant's service, or the refusal of a write to it.
func (s *TeamServices) held(ctx context.Context, tenantID, serviceName string) (TeamServiceRecord, error) {
	if err := s.writable(tenantID); err != nil {
		return TeamServiceRecord{}, err
	}
	rec, err := s.store.GetTeamService(ctx, tenantID, serviceName)
	switch {
	case err != nil:
		return TeamServiceRecord{}, err
	case rec == nil:
		return TeamServiceRecord{}, ErrNotFound
	}
	return *rec, nil
}

// Update changes a service. A new reference or new credentials are read from the registry first.
func (s *TeamServices) Update(ctx context.Context, tenantID, principalID, serviceName string, req TeamServiceRequest) (TeamServiceRecord, error) {
	var none TeamServiceRecord
	before, err := s.held(ctx, tenantID, serviceName)
	if err != nil {
		return none, err
	}
	if req.Version != before.Version {
		return none, errServiceVersion
	}
	rec := before
	rec.Spec, rec.UpdatedBy = req.spec(before.Spec), principalID
	if rec.RegistryHost, err = checkServiceReference(rec.Spec.Image); err != nil {
		return none, err
	}
	if err = checkServiceSpec(rec.Spec); err != nil {
		return none, err
	}
	l, given, err := req.login()
	if err != nil {
		return none, err
	}
	rotated, err := s.changeLogin(&rec, before, l, given)
	if err != nil {
		return none, err
	}
	reread := rec.Spec.Image != before.Spec.Image || rotated
	if reread {
		if l, err = s.reread(ctx, &rec, before, l, given); err != nil {
			return none, err
		}
	}
	out, err := s.store.UpdateTeamService(ctx, rec, rotated)
	if err != nil {
		return none, err
	}
	if reread && l.set() {
		s.download(ctx, out, l)
	}
	return out, nil
}

// changeLogin seals the credentials a change gives into rec, and reports whether the stored ones change.
func (s *TeamServices) changeLogin(rec *TeamServiceRecord, before TeamServiceRecord, l registryLogin, given bool) (bool, error) {
	// A stored credential is only ever sent to the registry it was entered for.
	if !given && rec.RegistryHost != before.RegistryHost && before.SealedCredentials != "" {
		return false, unprocessable(errCodeCredentialRequired, "Enter the credentials for the new registry.", map[string]any{"field": "password"})
	}
	if !given {
		return false, nil
	}
	sealed, err := s.seal(rec.TenantID, rec.Name, rec.RegistryHost, l)
	if err != nil {
		return false, err
	}
	rec.SealedCredentials = sealed
	return l.set() || before.SealedCredentials != "", nil
}

// reread pins rec to what its registry says now, with the given credentials or the stored ones, and returns them.
func (s *TeamServices) reread(ctx context.Context, rec *TeamServiceRecord, before TeamServiceRecord, l registryLogin, given bool) (registryLogin, error) {
	if !given {
		stored, err := s.open(before)
		if err != nil {
			return l, err
		}
		l = stored
	}
	cfg, err := s.resolve(ctx, rec.Spec.Image, rec.RegistryHost, l)
	if err != nil {
		return l, err
	}
	rec.Digest = cfg.Digest
	return l, nil
}

// Recheck reads the tag again and pins what it now points at. A registry that cannot be read keeps the pinned digest,
// and readProblem says why.
func (s *TeamServices) Recheck(ctx context.Context, tenantID, principalID, serviceName string) (rec TeamServiceRecord, readProblem string, err error) {
	rec, err = s.held(ctx, tenantID, serviceName)
	if err != nil {
		return rec, "", err
	}
	l, err := s.open(rec)
	if err != nil {
		return rec, "", err
	}
	auth, err := l.pullAuth(rec.RegistryHost)
	if err != nil {
		return rec, "", err
	}
	cfg, readErr := sandboximages.Check(ctx, s.registry, rec.Spec.Image, auth)
	if readErr != nil {
		return rec, l.redact(readErr.Error()), nil
	}
	rec.Digest, rec.UpdatedBy = cfg.Digest, principalID
	if rec, err = s.store.UpdateTeamService(ctx, rec, false); err != nil {
		return rec, "", err
	}
	if l.set() {
		s.download(ctx, rec, l)
	}
	return rec, "", nil
}

// Delete deletes a service no environment names.
func (s *TeamServices) Delete(ctx context.Context, tenantID, serviceName string) error {
	if _, err := s.held(ctx, tenantID, serviceName); err != nil {
		return err
	}
	return s.store.DeleteTeamService(ctx, tenantID, serviceName)
}

// download starts the download of the pinned digest and keeps how it ends with the row.
func (s *TeamServices) download(ctx context.Context, rec TeamServiceRecord, l registryLogin) {
	if s.puller == nil {
		return
	}
	ref := rec.pinned()
	var auths []string
	auth, err := l.pullAuth(rec.RegistryHost)
	if err == nil && auth != nil {
		auths, err = sandboximages.EngineAuths(auth, ref)
	}
	if err != nil {
		s.logger.Error(ctx, "cannot encode the pull credentials of a service",
			logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: l.redact(err.Error())})
		return
	}
	s.puller.PrefetchImageThen(ctx, ref, auths, func(ctx context.Context, pullErr error) {
		problem := ""
		if pullErr != nil {
			problem = l.redact(pullErr.Error())
			for _, a := range auths {
				if a != "" {
					problem = strings.ReplaceAll(problem, a, "[redacted]")
				}
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := s.store.SetServiceDownload(ctx, rec.TenantID, rec.Name, rec.Digest, problem); err != nil {
			s.logger.Error(ctx, "cannot record the download of a service",
				logging.Field{Key: "image", Value: ref}, logging.Field{Key: "error", Value: err.Error()})
		}
	})
}

// PullAuths are the registry credentials of the team's services among the resolved ones, as the engine takes them. A
// credential is given only for the image it is stored with, so it reaches no other registry. A service whose
// credential cannot be read gets none: its download fails and the start names it.
func (s *TeamServices) PullAuths(ctx context.Context, tenantID string, resolved software.Resolved) PullAuths {
	out := PullAuths{}
	for _, item := range resolved.Services {
		serviceName, custom := strings.CutPrefix(item.Name, software.CustomPrefix)
		if !custom {
			continue
		}
		auths, err := s.engineAuths(ctx, tenantID, serviceName, serviceImage(item.Chosen))
		if err != nil {
			s.logger.Error(ctx, "cannot read the credentials of a service",
				logging.Field{Key: "service", Value: serviceName}, logging.Field{Key: "error", Value: err.Error()})
			continue
		}
		if len(auths) > 0 {
			out[item.Name] = auths
		}
	}
	return out
}

func (s *TeamServices) engineAuths(ctx context.Context, tenantID, serviceName, ref string) ([]string, error) {
	rec, err := s.store.GetTeamService(ctx, tenantID, serviceName)
	if err != nil {
		return nil, err
	}
	if rec == nil || rec.pinned() != ref {
		return nil, errors.New("the service changed since the environment was read")
	}
	l, err := s.open(*rec)
	if err != nil {
		return nil, err
	}
	auth, err := l.pullAuth(rec.RegistryHost)
	if err != nil || auth == nil {
		return nil, err
	}
	return sandboximages.EngineAuths(auth, ref)
}

// PullAuths are registry credentials by service name. They print and encode as nothing readable.
type PullAuths map[string][]string

const redactedAuths = "[redacted]"

// String hides the credentials from a log that formats them.
func (PullAuths) String() string { return redactedAuths }

// GoString hides them from %#v.
func (PullAuths) GoString() string { return redactedAuths }

// MarshalJSON hides them from a log or an answer that encodes them.
func (PullAuths) MarshalJSON() ([]byte, error) { return []byte(`"` + redactedAuths + `"`), nil }

// newSandboxServicePayload is what an event says about a service. It has no credential and no variable.
func newSandboxServicePayload(r TeamServiceRecord) events.SandboxServicePayload {
	return events.SandboxServicePayload{
		Name: r.Name, Image: r.Spec.Image, Digest: r.Digest, Description: r.Spec.Description, Port: r.Spec.Port,
		User: r.Spec.User, Memory: r.Spec.Memory, HasCredentials: r.SealedCredentials != "",
	}
}

func sandboxServiceEvent(t events.Type, r TeamServiceRecord, changed []string) events.Event {
	return events.Event{Type: t, Tenant: r.TenantID, Subject: "sandbox-services/" + r.Name, Entity: newSandboxServicePayload(r), Changed: changed}
}
