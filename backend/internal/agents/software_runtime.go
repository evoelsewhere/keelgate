package agents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/software"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/dockerruntime"
)

// The tools, services and variables of an environment as the Docker driver takes them
// (docs/adr/2026-12-23-environment-software-and-sizes.md, D1 to D5 and D11).

// softwarePasswordEnv holds the password made up for a sandbox, which its services share.
const softwarePasswordEnv = "KEELGATE_SOFTWARE_PASSWORD"

// noProxyHosts are reached directly: the services of a sandbox are on its loopback.
const noProxyHosts = "localhost,127.0.0.1,::1"

var errNoSoftwareImages = errors.New("no images of the software tools are configured")

// addSoftware adds the environment's software and variables to the sandbox request. A spec without any leaves the
// request as it is.
func (p *RuntimeProvisioner) addSoftware(req *dockerruntime.SandboxRequest, spec SandboxSpec) error {
	resolved := spec.Software
	var password string
	if !resolved.Empty() {
		var err error
		if password, err = newSoftwarePassword(); err != nil {
			return err
		}
		record, err := softwareRecord(resolved)
		if err != nil {
			return err
		}
		req.Software, req.PasswordEnv = record, softwarePasswordEnv
		setEnv(req, softwarePasswordEnv, password)
	}
	if path := resolved.Path(); path != "" {
		setEnv(req, software.PathVariable, path)
	}
	for _, v := range resolved.Variables(password) {
		setEnv(req, v.Name, v.Value)
	}
	if len(resolved.Services) > 0 && p.cfg.EgressProxyURL != "" {
		setEnv(req, "NO_PROXY", noProxyHosts)
		setEnv(req, "no_proxy", noProxyHosts)
	}
	for _, v := range spec.Variables {
		setEnv(req, v.Name, v.Value)
	}
	for _, s := range resolved.Services {
		service := serviceSpec(s)
		service.Auths = spec.ServiceAuths[s.Name]
		req.Services = append(req.Services, service)
	}
	for _, t := range resolved.Tools {
		if p.cfg.SoftwareImagePrefix == "" || p.cfg.SoftwareImageTag == "" {
			return fmt.Errorf("%s: %w", t.Title(), errNoSoftwareImages)
		}
		req.Tools = append(req.Tools, dockerruntime.ToolSpec{
			Name: t.Name, Version: t.Chosen.Version, Image: p.toolImage(t.Name, t.Chosen.Version), Target: t.Folder(),
		})
	}
	return nil
}

// setEnv adds a variable unless the sandbox has it already: what the platform sets is not replaced.
func setEnv(req *dockerruntime.SandboxRequest, name, value string) {
	if !slices.ContainsFunc(req.Env, func(e string) bool { return strings.HasPrefix(e, name+"=") }) {
		req.Env = append(req.Env, name+"="+value)
	}
}

func newSoftwarePassword() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make up the software password: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func serviceSpec(s software.Item) dockerruntime.ServiceSpec {
	return dockerruntime.ServiceSpec{
		Name: s.Name, Image: serviceImage(s.Chosen), User: s.User, Entrypoint: s.Entrypoint, Command: s.Command,
		Env: s.ContainerEnv, Volumes: s.Volumes, Tmpfs: s.Tmpfs, Ports: s.Ports(), Memory: s.MemoryBytes,
		StartWait: time.Duration(s.StartSeconds) * time.Second,
	}
}

// serviceImage is the repository of the version's tag at its digest. The tag is left out, which Podman does not
// accept beside a digest.
func serviceImage(v software.Version) string {
	repository := v.Tag
	if colon := strings.LastIndex(repository, ":"); colon > strings.LastIndex(repository, "/") {
		repository = repository[:colon]
	}
	return repository + "@" + v.Digest
}

func (p *RuntimeProvisioner) toolImage(name, version string) string {
	return p.cfg.SoftwareImagePrefix + "software-" + name + "-" + version + ":" + p.cfg.SoftwareImageTag
}

// softwareRecord is what a sandbox records of its software, to describe it again when it is reused.
func softwareRecord(r software.Resolved) (string, error) {
	record, err := json.Marshal(r.Selection())
	if err != nil {
		return "", fmt.Errorf("record the software: %w", err)
	}
	return string(record), nil
}

// softwareGuide is what the agent is told about the sandbox it got. A reused sandbox is described as it was built,
// which the environment may have changed since.
func softwareGuide(spec SandboxSpec, res dockerruntime.SandboxResult) string {
	if res.Software == "" {
		return ""
	}
	resolved := spec.Software
	if record, err := softwareRecord(resolved); err != nil || record != res.Software {
		var selection []software.Selection
		if json.Unmarshal([]byte(res.Software), &selection) == nil {
			catalog := software.Default()
			if spec.Catalog != nil {
				catalog = *spec.Catalog
			}
			if built, resolveErr := catalog.Resolve(selection); resolveErr == nil {
				resolved = built
			}
		}
	}
	problems := make([]software.Problem, len(res.Problems))
	for i, problem := range res.Problems {
		problems[i] = software.Problem(problem)
	}
	return resolved.Guide(res.Password, problems)
}

// SoftwareOnHost reports whether the host holds the image of a version, so that its first use downloads nothing.
func (p *RuntimeProvisioner) SoftwareOnHost(ctx context.Context, entry software.Entry, version software.Version) (onHost, known bool) {
	ref := serviceImage(version)
	if entry.Kind == software.KindTool {
		if p.cfg.SoftwareImagePrefix == "" {
			return false, false
		}
		ref = p.toolImage(entry.Name, version.Version)
	}
	onHost, err := p.driver.ImageOnHost(ctx, ref)
	return onHost, err == nil
}

// SetSoftwareHost installs what tells which software is downloaded.
func (s *EnvironmentService) SetSoftwareHost(h softwareHost) { s.softwareHost = h }
