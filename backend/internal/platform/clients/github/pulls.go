package github

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strconv"
)

// Change is a commit on a new branch, and the pull request that asks to merge it.
type Change struct {
	// Base is the branch to merge into, and Commit its head that the change is made on.
	Base, Commit string
	// Branch is the name of the new branch.
	Branch string
	Title  string
	Body   string
	// Files are the new contents by path.
	Files map[string][]byte
}

// PullRequest is a pull request.
type PullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
	// State is open or closed.
	State  string `json:"state"`
	Merged bool   `json:"merged"`
}

type gitObject struct {
	SHA string `json:"sha"`
}

// ProposeChange commits the files to a new branch and opens a pull request. When the pull request cannot be opened the branch
// is deleted again.
func (c *Client) ProposeChange(ctx context.Context, token, owner, repo string, change Change) (PullRequest, error) {
	in := []string{owner, repo}
	const git = "/repos/{owner}/{repo}/git"
	var base struct {
		Tree gitObject `json:"tree"`
	}
	if err := c.send(ctx, token, http.MethodGet, git+"/commits/{sha}", append(slices.Clone(in), change.Commit), nil, nil, &base); err != nil {
		return PullRequest{}, err
	}
	type entry struct {
		Path    string `json:"path"`
		Mode    string `json:"mode"`
		Type    string `json:"type"`
		Content string `json:"content"`
	}
	var entries []entry
	for _, name := range slices.Sorted(maps.Keys(change.Files)) {
		entries = append(entries, entry{Path: name, Mode: "100644", Type: "blob", Content: string(change.Files[name])})
	}
	var tree, commit gitObject
	if err := c.send(ctx, token, http.MethodPost, git+"/trees", in, nil, map[string]any{"base_tree": base.Tree.SHA, "tree": entries}, &tree); err != nil {
		return PullRequest{}, err
	}
	message := map[string]any{"message": change.Title, "tree": tree.SHA, "parents": []string{change.Commit}}
	if err := c.send(ctx, token, http.MethodPost, git+"/commits", in, nil, message, &commit); err != nil {
		return PullRequest{}, err
	}
	ref := map[string]string{"ref": "refs/heads/" + change.Branch, "sha": commit.SHA}
	if err := c.send(ctx, token, http.MethodPost, git+"/refs", in, nil, ref, nil); err != nil {
		return PullRequest{}, err
	}
	var out PullRequest
	err := c.send(ctx, token, http.MethodPost, "/repos/{owner}/{repo}/pulls", in, nil,
		map[string]string{"title": change.Title, "head": change.Branch, "base": change.Base, "body": change.Body}, &out)
	if err != nil {
		// Nobody would find a branch without a pull request.
		_ = c.send(context.WithoutCancel(ctx), token, http.MethodDelete, git+"/refs/heads/{branch}", append(slices.Clone(in), change.Branch), nil, nil, nil)
	}
	return out, err
}

// GetPullRequest reads a pull request.
func (c *Client) GetPullRequest(ctx context.Context, token, owner, repo string, number int) (PullRequest, error) {
	var out PullRequest
	err := c.send(ctx, token, http.MethodGet, "/repos/{owner}/{repo}/pulls/{number}", []string{owner, repo, strconv.Itoa(number)}, nil, nil, &out)
	return out, err
}

// DefaultBranch returns the name of the repository's default branch.
func (c *Client) DefaultBranch(ctx context.Context, token, owner, repo string) (string, error) {
	var out struct {
		DefaultBranch string `json:"default_branch"`
	}
	err := c.send(ctx, token, http.MethodGet, "/repos/{owner}/{repo}", []string{owner, repo}, nil, nil, &out)
	return out.DefaultBranch, err
}
