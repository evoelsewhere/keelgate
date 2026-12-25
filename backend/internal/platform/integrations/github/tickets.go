package github

import (
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/integrations"
)

// Ticket reads the issue or pull request of an event. GitHub sends all of its labels with each one. Only issues and
// pull_request events hear every label change: an App gets a comment without getting them.
func (a *githubAdapter) Ticket(eventType string, doc any) (integrations.Ticket, bool) {
	at := "issue"
	var hears bool
	switch eventType {
	case "issues":
		hears = true
	case sourceKindPullRequest:
		at, hears = sourceKindPullRequest, true
	case "pull_request_review", "pull_request_review_comment":
		at = sourceKindPullRequest
	case "issue_comment":
	default:
		return integrations.Ticket{}, false
	}
	repo, hasRepo := ParseRepoURL(integrations.ResolvePath(doc, "repository.html_url"))
	object := objectOf(hasRepo, repo.PullRequest, integrations.ResolvePath(doc, "pull_request.number"))
	if at == "issue" {
		object = issueObject(doc, repo, hasRepo)
	}
	labels, ok := integrations.ResolveNode(doc, at+".labels").([]any)
	updated, err := time.Parse(time.RFC3339, integrations.ResolvePath(doc, at+".updated_at"))
	if object == nil || !ok || err != nil {
		return integrations.Ticket{}, false
	}
	t := integrations.Ticket{
		Object: *object, Title: integrations.ResolvePath(doc, at+".title"), URL: integrations.ResolvePath(doc, at+".html_url"),
		Labels: make([]string, 0, len(labels)), UpdatedAt: updated, HearsLabels: hears,
	}
	for _, l := range labels {
		if name := integrations.ResolvePath(l, "name"); name != "" {
			t.Labels = append(t.Labels, name)
		}
	}
	if hears {
		switch integrations.ResolvePath(doc, "action") {
		case "labeled":
			t.Added = integrations.ResolvePath(doc, "label.name")
		case "unlabeled":
			t.Removed = integrations.ResolvePath(doc, "label.name")
		}
	}
	return t, true
}
