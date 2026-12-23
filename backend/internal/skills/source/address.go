// Package source reads the places skills are imported from: repository
// addresses, the catalogs of plugin marketplaces, plugin folders and uploaded
// archives. It does no I/O beyond the readers it is given, and everything it
// reads is untrusted.
//
// See docs/adr/2026-12-23-skill-import-and-upload.md.
package source

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// ErrAddress is an address that names no repository on the accepted host.
var ErrAddress = errors.New("invalid repository address")

var (
	ownerPattern  = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// maxRefLength bounds a branch or tag name.
const maxRefLength = 250

// Address is a parsed repository address. Ref is the reference named with
// "@". Rest holds the segments of a tree or blob link, where the reference and
// the folder can only be told apart against the reference listing.
type Address struct {
	Owner string
	Repo  string
	Ref   string
	Rest  []string
}

// Repository is owner/repo.
func (a Address) Repository() string { return a.Owner + "/" + a.Repo }

// IsCommit reports whether ref is a full commit SHA.
func IsCommit(ref string) bool { return commitPattern.MatchString(ref) }

// ValidRepository reports whether owner and repo are names a repository can have.
func ValidRepository(owner, repo string) bool {
	return ownerPattern.MatchString(owner) && repoPattern.MatchString(repo) && repo != "." && repo != ".."
}

// ParseAddress reads owner/repo, owner/repo@ref, or an https link to a
// repository, branch, tag or folder on host. Any other host is refused.
func ParseAddress(raw, host string) (Address, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2000 {
		return Address{}, fmt.Errorf("%w: give owner/repo or a link to %s", ErrAddress, host)
	}
	if strings.Contains(raw, "://") {
		return parseLink(raw, host)
	}
	if rest, ok := strings.CutPrefix(raw, host+"/"); ok {
		return parseLink("https://"+host+"/"+rest, host)
	}
	name, ref, hasRef := strings.Cut(raw, "@")
	owner, repo, ok := strings.Cut(strings.TrimSuffix(name, "/"), "/")
	repo = strings.TrimSuffix(repo, ".git")
	if !ok || !ValidRepository(owner, repo) {
		return Address{}, fmt.Errorf("%w: give owner/repo or a link to %s", ErrAddress, host)
	}
	if hasRef && !validRef(ref) {
		return Address{}, fmt.Errorf("%w: %q is not a branch, tag or commit", ErrAddress, ref)
	}
	return Address{Owner: owner, Repo: repo, Ref: ref}, nil
}

func parseLink(raw, host string) (Address, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, host) || u.User != nil {
		return Address{}, fmt.Errorf("%w: only https links to %s are read", ErrAddress, host)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return Address{}, fmt.Errorf("%w: the link names no repository", ErrAddress)
	}
	a := Address{Owner: parts[0], Repo: strings.TrimSuffix(parts[1], ".git")}
	if !ValidRepository(a.Owner, a.Repo) {
		return Address{}, fmt.Errorf("%w: the link names no repository", ErrAddress)
	}
	if err := a.readTarget(parts[2:]); err != nil {
		return Address{}, err
	}
	return a, nil
}

// emptyOrRelative reports a segment of a link that names nothing below its parent.
func emptyOrRelative(segment string) bool { return segment == "" || segment == "." || segment == ".." }

// readTarget sets the reference, or the segments that hold one, from what follows owner/repo in a link.
func (a *Address) readTarget(rest []string) error {
	if slices.ContainsFunc(rest, emptyOrRelative) {
		return fmt.Errorf("%w: the link has an empty or relative segment", ErrAddress)
	}
	switch {
	case len(rest) == 0:
	case len(rest) >= 2 && rest[0] == "tree":
		a.Rest = rest[1:]
	// A link to a file stands for its folder.
	case len(rest) >= 3 && rest[0] == "blob":
		a.Rest = rest[1 : len(rest)-1]
	case len(rest) == 2 && rest[0] == "commit":
		a.Ref = rest[1]
	case len(rest) >= 3 && rest[0] == "releases" && rest[1] == "tag":
		a.Ref = strings.Join(rest[2:], "/")
	default:
		return fmt.Errorf("%w: link to a repository, a branch, a tag or a folder", ErrAddress)
	}
	if a.Ref != "" && !validRef(a.Ref) {
		return fmt.Errorf("%w: %q is not a branch, tag or commit", ErrAddress, a.Ref)
	}
	return nil
}

func validRef(ref string) bool {
	return ref != "" && len(ref) <= maxRefLength && !strings.ContainsAny(ref, " ~^:?*[\\\x00\n\r\t") &&
		!strings.Contains(ref, "..") && !strings.HasPrefix(ref, "-") && !strings.HasPrefix(ref, "/") && !strings.HasSuffix(ref, "/")
}

// Refs is a repository's reference listing: "HEAD", "refs/heads/<branch>" and
// "refs/tags/<tag>" to their SHAs. An annotated tag also has
// "refs/tags/<tag>^{}", the commit it points at.
type Refs map[string]string

// Commit returns the commit of ref: "" is the default branch, else a branch,
// a tag or a commit SHA.
func (r Refs) Commit(ref string) (string, bool) {
	if ref == "" {
		sha, ok := r["HEAD"]
		return sha, ok
	}
	if sha, ok := r["refs/heads/"+ref]; ok {
		return sha, true
	}
	if sha, ok := r["refs/tags/"+ref+"^{}"]; ok {
		return sha, true
	}
	if sha, ok := r["refs/tags/"+ref]; ok {
		return sha, true
	}
	return ref, IsCommit(ref)
}

// Split returns the reference and folder an address names. In a tree link the
// reference is the longest leading part that names a branch or tag, since a
// branch name can hold a slash.
func (r Refs) Split(a Address) (ref, folder string, err error) {
	if len(a.Rest) == 0 {
		if _, ok := r.Commit(a.Ref); !ok {
			return "", "", fmt.Errorf("%w: no branch, tag or commit %q", ErrAddress, a.Ref)
		}
		return a.Ref, "", nil
	}
	for i := len(a.Rest); i > 0; i-- {
		name := strings.Join(a.Rest[:i], "/")
		_, branch := r["refs/heads/"+name]
		_, tag := r["refs/tags/"+name]
		if branch || tag || (i == 1 && IsCommit(name)) {
			return name, strings.Join(a.Rest[i:], "/"), nil
		}
	}
	return "", "", fmt.Errorf("%w: no branch or tag matches the link", ErrAddress)
}

// CleanPath returns p as a path inside a repository, "" for its root. A path
// that leaves the repository is refused.
func CleanPath(p string) (string, bool) {
	if strings.ContainsAny(p, "\\\x00") || path.IsAbs(p) {
		return "", false
	}
	c := path.Clean(p)
	switch {
	case c == ".":
		return "", true
	case c == ".." || strings.HasPrefix(c, "../"):
		return "", false
	}
	return c, true
}
