// Package pluginfile is the file in which the session-manager lists the hooks
// and local MCP servers of a run, for keelgate-shell and keelgate-runtime-mcp.
// Both
// run what it lists in the run's sandbox.
package pluginfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/agents/sandbox/runfs"
)

// maxSize bounds the file that is read.
const maxSize = 4 << 20

// File is plugins.json.
type File struct {
	// Harness is the run's harness. A file without one is of a Claude Code run.
	Harness string   `json:"harness,omitempty"`
	Hooks   []Hook   `json:"hooks"`
	Servers []Server `json:"servers"`
}

// Hook is one accepted command hook. Root is the plugin's folder.
type Hook struct {
	Plugin      string   `json:"plugin"`
	Root        string   `json:"root"`
	Event       string   `json:"event"`
	Matcher     string   `json:"matcher,omitempty"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	TimeoutSecs int      `json:"timeoutSecs,omitempty"`
	Async       bool     `json:"async,omitempty"`
	// Env holds the plugin's option values.
	Env []EnvVar `json:"env,omitempty"`
}

// Server is one accepted local MCP server, under the name the harness knows.
type Server struct {
	Name    string   `json:"name"`
	Plugin  string   `json:"plugin"`
	Root    string   `json:"root"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Env     []EnvVar `json:"env,omitempty"`
	Cwd     string   `json:"cwd,omitempty"`
}

// EnvVar is an environment variable of a server's definition.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// Variable names the sandbox variable to take the value from, when it is set.
	Variable string `json:"variable,omitempty"`
}

// Path is plugins.json of the run in workspace: in its config folder, which the
// agent can only read.
func Path(workspace string) string {
	return filepath.Join(runfs.ConfigDir(workspace), "plugins.json")
}

var errTooLarge = errors.New("plugins.json is too large")

// Load reads plugins.json. A run without hooks and servers has none, which is
// an empty File.
func Load(workspace string) (File, error) {
	var out File
	if workspace == "" {
		return out, nil
	}
	f, err := os.Open(Path(workspace))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("open plugins.json: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return out, fmt.Errorf("read plugins.json: %w", err)
	}
	if len(data) > maxSize {
		return out, errTooLarge
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return File{}, fmt.Errorf("decode plugins.json: %w", err)
	}
	return out, nil
}

// rootVars are the names the tools give a plugin's folder.
var rootVars = []string{"CLAUDE_PLUGIN_ROOT", "PLUGIN_ROOT", "CURSOR_PLUGIN_ROOT", "CODEX_PLUGIN_ROOT", "COPILOT_PLUGIN_ROOT"}

// DataDir keeps a plugin's own data, under the home of the run's sandbox.
func DataDir(workspace, plugin string) string {
	return filepath.Join(runfs.LocalDir(workspace), ".plugin-data", plugin)
}

// Env is what a program of a plugin gets besides the sandbox's environment.
func Env(workspace, plugin, root string) []string {
	env := []string{
		"CLAUDE_PLUGIN_DATA=" + DataDir(workspace, plugin),
		"PLUGIN_DATA=" + DataDir(workspace, plugin),
		"CLAUDE_PROJECT_DIR=" + workspace,
	}
	for _, name := range rootVars {
		env = append(env, name+"="+root)
	}
	return env
}

// Assignments is vars as NAME=value entries.
func Assignments(vars []EnvVar) []string {
	out := make([]string, 0, len(vars))
	for _, v := range vars {
		out = append(out, v.Name+"="+v.Value)
	}
	return out
}

// IsPluginVar reports a variable that Env sets.
func IsPluginVar(name string) bool {
	if slices.Contains(rootVars, name) {
		return true
	}
	return name == "CLAUDE_PLUGIN_DATA" || name == "PLUGIN_DATA" || name == "CLAUDE_PROJECT_DIR"
}

// Quote is s as one word of a POSIX shell that reads nothing in it.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var placeholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-[^}]*)?\}`)

// Word is s as one word of a POSIX shell, in which the shell fills ${NAME} and
// ${NAME:-default} of the names allow admits, and nothing else. A nil allow
// admits every name. Everything else is quoted, so no value can end the word.
func Word(s string, allow func(string) bool) string {
	var b strings.Builder
	last := 0
	for _, m := range placeholder.FindAllStringSubmatchIndex(s, -1) {
		name := s[m[2]:m[3]]
		if allow != nil && !allow(name) {
			continue
		}
		if m[0] > last {
			b.WriteString(Quote(s[last:m[0]]))
		}
		if m[4] < 0 {
			b.WriteString(`"${` + name + `-}"`)
		} else {
			def := s[m[4]+2 : m[5]]
			b.WriteString(`"$(if [ -n "${` + name + `-}" ]; then printf %s "$` + name + `"; else printf %s ` + Quote(def) + `; fi)"`)
		}
		last = m[1]
	}
	if last < len(s) || b.Len() == 0 {
		b.WriteString(Quote(s[last:]))
	}
	return b.String()
}
