// Package runfs is where a run's files live. The session-manager and the sandbox see the
// workspace and TmpDir at the same absolute paths on the shared workspace volume.
package runfs

import (
	"os"
	"path/filepath"
	"strings"
)

// The sandbox descriptor: the folder in a run's workspace that the session-manager
// writes and keelgate-shell reads, and the files in it.
const (
	ExecDir       = ".sandbox-exec"
	EndpointFile  = "endpoint"
	ExecTokenFile = "exec-token"
)

// HomeVariable names the sandbox variable that moves $HOME from LocalDir to one path every run has.
const HomeVariable = "KEELGATE_SANDBOX_HOME"

// SandboxDir is the run's working folder, in its workspace. The session-manager and the sandbox see it at the same path.
const SandboxDir = "sandbox"

// IsRunID reports a run ID that is one plain path component, so it names
// exactly one directory under the workspaces root.
func IsRunID(s string) bool {
	return s != "" && s != "." && filepath.IsLocal(s) && !strings.ContainsAny(s, `/\`)
}

// HomeDir is the run's $HOME in the session-manager container, inside its workspace. A sandbox uses LocalDir as $HOME.
func HomeDir(workspace string) string {
	return filepath.Join(workspace, ".runhome")
}

// TmpDir is the run's $TMPDIR in the session-manager container. It sits beside the workspace, not in it: the agent
// can rename anything in its workspace, and a sandbox subpath it could swap for a
// symlink to ".." would mount the whole volume.
func TmpDir(workspace string) string {
	return filepath.Join(filepath.Dir(workspace), ".tmp", filepath.Base(workspace))
}

// LocalDir holds the run's build caches and tool installs, beside the workspace like TmpDir.
// The sandbox mounts a volume of its own there and uses it as $HOME; in the session-manager container it is on the workspace volume.
func LocalDir(workspace string) string {
	return filepath.Join(filepath.Dir(workspace), ".runlocal", filepath.Base(workspace))
}

// ConfigDir holds files the platform writes for the run's agent. It is beside the
// workspace and read-only to the agent. The sandbox mounts only SkillsDir of it, read-only.
func ConfigDir(workspace string) string {
	return filepath.Join(filepath.Dir(workspace), ".runconfig", filepath.Base(workspace))
}

// SkillsDir is the run's skills root: bundle skills under .claude/skills, with
// .agents/skills linked to them.
func SkillsDir(workspace string) string {
	return filepath.Join(ConfigDir(workspace), "skills")
}

// Dirs are the folders of a run on the workspace volume: its workspace and those beside it.
func Dirs(workspace string) []string {
	return []string{workspace, TmpDir(workspace), LocalDir(workspace), ConfigDir(workspace)}
}

// toolDirs are the sandbox image's toolchains that a non-login shell misses.
var toolDirs = []string{"/usr/local/go/bin", "/usr/local/cargo/bin"}

// InstallEnv points package managers, caches and user-level installs at dir, so installs work without root.
// Installed tools come last on PATH to keep them from shadowing a system binary.
//
// PIP_BREAK_SYSTEM_PACKAGES lets pip use the user site of Debian's managed
// Python; PIP_USER stays unset because it breaks pip inside a virtualenv.
func InstallEnv(dir, basePath string) []string {
	local := filepath.Join(dir, ".local")
	gopath := filepath.Join(dir, "go")
	cargoHome := filepath.Join(dir, ".cargo")
	cache := filepath.Join(dir, ".cache")
	path := append([]string{basePath}, toolDirs...)
	path = append(path, filepath.Join(local, "bin"), filepath.Join(gopath, "bin"), filepath.Join(cargoHome, "bin"))
	return []string{
		"NPM_CONFIG_PREFIX=" + local,
		"NPM_CONFIG_CACHE=" + filepath.Join(dir, ".npm"),
		"PYTHONUSERBASE=" + local,
		"PIP_BREAK_SYSTEM_PACKAGES=1",
		"PIP_CACHE_DIR=" + filepath.Join(cache, "pip"),
		"GOPATH=" + gopath,
		"GOMODCACHE=" + filepath.Join(gopath, "pkg", "mod"),
		"GOCACHE=" + filepath.Join(cache, "go-build"),
		"CARGO_HOME=" + cargoHome,
		"PATH=" + strings.Join(path, string(os.PathListSeparator)),
	}
}
