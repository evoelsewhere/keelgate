// Package mount decides which paths of a run a sandbox shares with the session-manager that hosts the run
// (docs/adr/2026-12-15-docker-runtime.md, Decision 5). Both containers run on one host, so the paths are shared
// through named volumes.
//
// The session-manager container mounts one workspace volume that every run on it shares. A sandbox mounts that volume by subpath, scoped to its own run, so it never sees a sibling run's files
// (https://github.com/evoelsewhere/keelgate/issues/134). It keeps its HOME, caches and tool installs on a volume of its
// own, which only it mounts.
package mount

import (
	"path"
	"path/filepath"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

// Source is the volume a mount reads from.
type Source string

// Sources of a mount.
const (
	// Workspace is the workspace volume of the session-manager that hosts the run.
	Workspace Source = "workspace"
	// Local is the sandbox's own volume.
	Local Source = "local"
	// TenantCA is the volume that holds the tenant CA root.
	TenantCA Source = "tenant-ca"
	// Scratch is a tmpfs.
	Scratch Source = "scratch"
)

// Entry is one mount of the sandbox container.
type Entry struct {
	Source Source
	// Subpath is the directory of the volume to mount. Empty mounts the volume's root.
	Subpath  string
	Target   string
	ReadOnly bool
	// Size caps a Scratch mount, in bytes.
	Size int64
}

// Paths the plan uses besides the runfs ones.
const (
	// WorkspacesRoot is where the session-manager mounts its workspace volume. Each run's workspace is the
	// directory named for it.
	WorkspacesRoot = "/workspaces"
	// ImageHome is the keelgate user's home in the sandbox image, used by tools that read it from passwd.
	ImageHome = "/home/keelgate"
	// TenantCADir is where the tenant CA root is mounted, and OSTrustBundle the OS bundle it replaces so tools
	// that read the system trust store trust the interception certificate too.
	TenantCADir   = "/var/run/keelgate/tenant-ca"
	OSTrustBundle = "/etc/ssl/certs/ca-certificates.crt"

	// localHomeSubpath is the local volume's directory mounted as HOME, and localTmpSubpath the one mounted at /tmp.
	localHomeSubpath = "home"
	localTmpSubpath  = ".tmp"

	varTmpSize = 256 << 20
	homeSize   = 64 << 20
)

// RunWorkspace is the run's workspace path, the same in the session-manager and in its sandbox.
func RunWorkspace(runID string) string { return path.Join(WorkspacesRoot, runID) }

// Plan is what a run's sandbox mounts and the directories that must exist before the engine mounts them.
type Plan struct {
	Entries []Entry
	// Dirs lists the directories to create in each volume, relative to its root. The engine refuses a subpath that
	// does not exist.
	Dirs map[Source][]string
}

// ForSandbox returns the plan of the run's sandbox. withCA adds the read-only mounts of the tenant's CA certificate. The
// CA volume holds every tenant's certificate and private key side by side (`<tenant>.ca.crt`, `<tenant>.ca.key`), so the
// sandbox mounts its own tenant's certificate file by subpath and never the volume's root.
// workingFolder keeps the run's sandbox folder, the directory both containers see at /workspaces/<run>/sandbox, in
// the plan's directories.
func ForSandbox(runID, tenantID string, withCA, workingFolder bool) Plan {
	workspace := RunWorkspace(runID)
	rel := func(p string) string {
		r, err := filepath.Rel(WorkspacesRoot, filepath.FromSlash(p))
		if err != nil {
			return p
		}
		return filepath.ToSlash(r)
	}
	tmp, skills, local := slash(runfs.TmpDir(workspace)), slash(runfs.SkillsDir(workspace)), slash(runfs.LocalDir(workspace))
	plan := Plan{
		Entries: []Entry{
			{Source: Workspace, Subpath: runID, Target: workspace},
			// The agent's TMPDIR, for files its harness names in commands, such as the working directory file.
			{Source: Workspace, Subpath: rel(tmp), Target: tmp},
			// The run's bundle skills at the path the harness lists them, read-only so commands cannot change them.
			{Source: Workspace, Subpath: rel(skills), Target: skills, ReadOnly: true},
			// Writable paths outside the workspace under a read-only root, for tools that ignore HOME and TMPDIR.
			{Source: Scratch, Target: "/var/tmp", Size: varTmpSize},
			{Source: Scratch, Target: ImageHome, Size: homeSize},
			// The sandbox's HOME, caches and installs sit at the run's local directory, so the PATH the agent replays
			// finds the installs, and its TMPDIR sits on the same volume.
			{Source: Local, Subpath: localHomeSubpath, Target: local},
			{Source: Local, Subpath: localTmpSubpath, Target: "/tmp"},
		},
		Dirs: map[Source][]string{
			Workspace: {runID, rel(tmp), rel(skills)},
			Local:     {localHomeSubpath, localTmpSubpath},
		},
	}
	if workingFolder {
		// The working folder is a directory of the run's workspace, so the session-manager reads it with no mount.
		plan.Dirs[Workspace] = append(plan.Dirs[Workspace], path.Join(runID, runfs.SandboxDir))
	}
	if withCA {
		plan.Entries = append(plan.Entries,
			Entry{Source: TenantCA, Subpath: tenantID + ".ca.crt", Target: TenantCADir + "/ca.crt", ReadOnly: true},
			Entry{Source: TenantCA, Subpath: tenantID + ".ca.crt", Target: OSTrustBundle, ReadOnly: true},
		)
	}
	return plan
}

// slash converts a path runfs built with the host's separator to the slash form the containers use.
func slash(p string) string { return filepath.ToSlash(p) }
