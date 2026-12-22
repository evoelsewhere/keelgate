package mount

import (
	"slices"
	"strings"
	"testing"
)

func byTarget(p Plan) map[string]Entry {
	m := map[string]Entry{}
	for _, e := range p.Entries {
		m[e.Target] = e
	}
	return m
}

func TestForSandboxScopesTheWorkspaceToTheRun(t *testing.T) {
	p := ForSandbox("run-1", "acme", true, true)
	e := byTarget(p)

	if got := e["/workspaces/run-1"]; got.Source != Workspace || got.Subpath != "run-1" || got.ReadOnly {
		t.Errorf("run workspace = %+v", got)
	}
	for _, entry := range p.Entries {
		if entry.Source == Workspace && entry.Subpath == "" {
			t.Errorf("%s mounts the whole shared workspace volume, which holds sibling runs", entry.Target)
		}
	}
	skills := e["/workspaces/.runconfig/run-1/skills"]
	if skills.Subpath != ".runconfig/run-1/skills" || !skills.ReadOnly {
		t.Errorf("skills = %+v, want a read-only subpath", skills)
	}
	if tmp := e["/workspaces/.tmp/run-1"]; tmp.Subpath != ".tmp/run-1" {
		t.Errorf("run tmp = %+v", tmp)
	}
}

func TestForSandboxKeepsHomeAndTmpOnTheSandboxsOwnVolume(t *testing.T) {
	e := byTarget(ForSandbox("run-1", "acme", false, true))
	if got := e["/workspaces/.runlocal/run-1"]; got.Source != Local || got.Subpath != "home" {
		t.Errorf("HOME = %+v", got)
	}
	if got := e["/tmp"]; got.Source != Local || got.Subpath != ".tmp" {
		t.Errorf("/tmp = %+v", got)
	}
	for _, target := range []string{"/var/tmp", ImageHome} {
		if got := e[target]; got.Source != Scratch || got.Size == 0 {
			t.Errorf("%s = %+v, want a capped scratch mount", target, got)
		}
	}
}

func TestForSandboxAddsTheTenantCAOnlyWhenAsked(t *testing.T) {
	if _, ok := byTarget(ForSandbox("r", "acme", false, true))[OSTrustBundle]; ok {
		t.Error("a CA mount without a CA")
	}
	e := byTarget(ForSandbox("r", "acme", true, true))
	if got := e[OSTrustBundle]; got.Source != TenantCA || got.Subpath != "acme.ca.crt" || !got.ReadOnly {
		t.Errorf("OS bundle overlay = %+v, want the tenant's own certificate file", got)
	}
	if got := e[TenantCADir+"/ca.crt"]; got.Subpath != "acme.ca.crt" || !got.ReadOnly {
		t.Errorf("CA file = %+v", got)
	}
	// The volume also holds the private keys, so its root is never mounted.
	for _, entry := range ForSandbox("r", "acme", true, true).Entries {
		if entry.Source == TenantCA && entry.Subpath == "" {
			t.Errorf("%s mounts the whole CA volume, which holds every tenant's private key", entry.Target)
		}
	}
}

func TestForSandboxListsEveryDirectoryASubpathNeeds(t *testing.T) {
	p := ForSandbox("run-1", "acme", true, true)
	for _, entry := range p.Entries {
		if entry.Subpath == "" || entry.Source == TenantCA {
			continue
		}
		if !slices.Contains(p.Dirs[entry.Source], entry.Subpath) {
			t.Errorf("%s subpath %q is not in Dirs[%s]", entry.Target, entry.Subpath, entry.Source)
		}
	}
	if !slices.Contains(p.Dirs[Workspace], "run-1/sandbox") {
		t.Errorf("the working folder is missing from %v", p.Dirs[Workspace])
	}
	if slices.ContainsFunc(ForSandbox("run-1", "acme", true, false).Dirs[Workspace], func(d string) bool { return strings.HasSuffix(d, "/sandbox") }) {
		t.Error("the working folder was created while off")
	}
}
