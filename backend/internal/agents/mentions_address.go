package agents

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/github"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations/gitlab"
)

// repoAddress is a repository, or an issue or pull request of one, on GitHub or GitLab.
type repoAddress struct {
	// provider is github or gitlab, "" for a repository address whose shape fits both.
	provider string
	host     string
	// path is owner/name, or a GitLab project's full path, lowercased.
	path string
	// kind is ObjectRepository, ObjectIssue or ObjectPullRequest, or "" for a GitHub number whose kind is unknown.
	kind   integrations.ObjectKind
	number string
}

var (
	pathSegment  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	objectNumber = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
)

func validRepoPath(segments []string) bool {
	return len(segments) >= 2 && !slices.ContainsFunc(segments, func(s string) bool {
		return !pathSegment.MatchString(s) || strings.Trim(s, ".") == "" || s == "-"
	})
}

// parseRepoAddress reads an address a person pasted: an https web address of a repository, an issue, a pull request
// or a merge request. It does not say whether the host is one of the platform's connections.
func parseRepoAddress(raw string) (repoAddress, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return repoAddress{}, false
	}
	a := repoAddress{host: integrations.ObjectHost(u.Host), kind: integrations.ObjectRepository}
	segments, ok := a.readWebPath(strings.Trim(u.Path, "/"))
	if !ok || !validRepoPath(segments) || (a.kind != integrations.ObjectRepository && !objectNumber.MatchString(a.number)) {
		return repoAddress{}, false
	}
	a.path = strings.ToLower(strings.Join(segments, "/"))
	return a, true
}

// readWebPath reads the provider, kind and number that the path of a web address shows into a, and returns the
// segments that name the repository. ok is false for a GitLab path to anything but an issue or merge request.
func (a *repoAddress) readWebPath(webPath string) (segments []string, ok bool) {
	segments = strings.Split(webPath, "/")
	if project, object, found := strings.Cut(webPath, "/-/"); found {
		a.provider, segments = gitlab.Provider, strings.Split(project, "/")
		kind, number, _ := strings.Cut(object, "/")
		number, _, _ = strings.Cut(number, "/")
		switch kind {
		case "issues", "work_items":
			a.kind = integrations.ObjectIssue
		case "merge_requests":
			a.kind = integrations.ObjectPullRequest
		default:
			return nil, false
		}
		a.number = number
		return segments, true
	}
	if len(segments) >= 4 && (segments[2] == "issues" || segments[2] == "pull") {
		a.provider, a.kind, a.number = github.Provider, integrations.ObjectIssue, segments[3]
		if segments[2] == "pull" {
			a.kind = integrations.ObjectPullRequest
		}
		return segments[:2], true
	}
	segments[len(segments)-1] = strings.TrimSuffix(segments[len(segments)-1], ".git")
	if len(segments) > 2 {
		a.provider = gitlab.Provider
	}
	return segments, true
}

// parseMentionID reads the id of a repository or object mention: a key such as github:github.com/acme/api#12, the
// same without the host for github.com or gitlab.com, or a pasted address.
func parseMentionID(id string) (repoAddress, bool) {
	provider, rest, ok := strings.Cut(id, ":")
	if !ok || (provider != github.Provider && provider != gitlab.Provider) {
		return parseRepoAddress(id)
	}
	a := repoAddress{provider: provider}
	rest, a.kind, a.number, ok = cutKeyNumber(provider, rest)
	if !ok {
		return repoAddress{}, false
	}
	segments := strings.Split(rest, "/")
	a.host = provider + ".com"
	if len(segments) > 2 && strings.Contains(segments[0], ".") {
		a.host, segments = integrations.ObjectHost(segments[0]), segments[1:]
	}
	if !validRepoPath(segments) || (provider == github.Provider && len(segments) != 2) || strings.ContainsAny(a.host, "/?# ") {
		return repoAddress{}, false
	}
	a.path = strings.ToLower(strings.Join(segments, "/"))
	return a, true
}

// cutKeyNumber splits the number of an issue or pull request off the path of a key. "!" marks a GitLab merge
// request, and "#" a GitLab issue or a GitHub number whose kind is unknown. A path without either names a
// repository. ok is false for "!" on GitHub and for a number that is none.
func cutKeyNumber(provider, rest string) (path string, kind integrations.ObjectKind, number string, ok bool) {
	i := strings.LastIndexAny(rest, "#!")
	if i < 0 {
		return rest, integrations.ObjectRepository, "", true
	}
	switch {
	case rest[i] == '!' && provider == gitlab.Provider:
		kind = integrations.ObjectPullRequest
	case rest[i] == '#' && provider == gitlab.Provider:
		kind = integrations.ObjectIssue
	case rest[i] == '#':
		kind = ""
	default:
		return "", "", "", false
	}
	if !objectNumber.MatchString(rest[i+1:]) {
		return "", "", "", false
	}
	return rest[:i], kind, rest[i+1:], true
}

// name is the last segment of the path.
func (a repoAddress) name() string { return a.path[strings.LastIndex(a.path, "/")+1:] }

// id is the object key of the address.
func (a repoAddress) id() string {
	id := a.provider + ":" + a.host + "/" + a.path
	switch {
	case a.kind == integrations.ObjectRepository:
		return id
	case a.provider == gitlab.Provider && a.kind == integrations.ObjectPullRequest:
		return id + "!" + a.number
	}
	return id + "#" + a.number
}

// label is the short name of the address, such as api or api#12.
func (a repoAddress) label() string {
	switch {
	case a.kind == integrations.ObjectRepository:
		return a.name()
	case a.provider == gitlab.Provider && a.kind == integrations.ObjectPullRequest:
		return a.name() + "!" + a.number
	}
	return a.name() + "#" + a.number
}

// url is the web address, built from the parsed parts.
func (a repoAddress) url() string {
	base := "https://" + a.host + "/" + a.path
	switch {
	case a.kind == integrations.ObjectRepository:
		return base
	case a.provider == gitlab.Provider && a.kind == integrations.ObjectPullRequest:
		return base + "/-/merge_requests/" + a.number
	case a.provider == gitlab.Provider:
		return base + "/-/issues/" + a.number
	case a.kind == integrations.ObjectPullRequest:
		return base + "/pull/" + a.number
	}
	// GitHub redirects the issue address of a pull request to it.
	return base + "/issues/" + a.number
}

// objectWhat is how the block names an object's kind.
func objectWhat(kind integrations.ObjectKind) string {
	switch kind {
	case integrations.ObjectPullRequest:
		return "pull request"
	case integrations.ObjectIssue:
		return "issue"
	}
	return "issue or pull request"
}
