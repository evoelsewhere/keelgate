package agents

import (
	"net/url"
	"strconv"
	"strings"
)

// DefaultGitHubWebURL is GitHub.com's web address.
const DefaultGitHubWebURL = "https://github.com"

const ownerOrganization = "Organization"

// equalOwner compares GitHub account names, which ignore case.
func equalOwner(a, b string) bool { return a != "" && strings.EqualFold(a, b) }

// installURL is where a person installs the App. GitHub Enterprise Server names the path otherwise.
func installURL(webURL, slug string) string {
	path := "/github-apps/"
	if webURL == DefaultGitHubWebURL {
		path = "/apps/"
	}
	return webURL + path + url.PathEscape(slug) + "/installations/new"
}

// ownerSettingsURL is the settings address of the App's owner.
func ownerSettingsURL(webURL string, app consoleApp) string {
	if app.OwnerType == ownerOrganization {
		return webURL + "/organizations/" + url.PathEscape(app.Owner) + "/settings"
	}
	return webURL + "/settings"
}

func appSettingsURL(webURL string, app consoleApp) string {
	return ownerSettingsURL(webURL, app) + "/apps/" + url.PathEscape(app.Slug)
}

func installationSettingsURL(webURL string, app consoleApp, installationID int64) string {
	return ownerSettingsURL(webURL, app) + "/installations/" + strconv.FormatInt(installationID, 10)
}
