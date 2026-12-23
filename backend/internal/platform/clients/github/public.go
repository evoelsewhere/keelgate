package github

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/clients/httpclient"
	"github.com/evoelsewhere/keelgate/backend/internal/platform/logging"
)

// The addresses of GitHub.com that repositories are read from without the REST API.
const (
	DefaultWebBaseURL     = "https://github.com"
	DefaultArchiveBaseURL = "https://codeload.github.com"
)

const (
	// refsTimeout bounds a reference listing.
	refsTimeout = 30 * time.Second
	// archiveTimeout bounds the download and read of one archive.
	archiveTimeout = 2 * time.Minute
	// maxRefsBytes bounds a reference listing.
	maxRefsBytes = 16 << 20
	// maxRedirects bounds the redirects of one call.
	maxRedirects = 5
)

// PublicConfig is where a PublicClient reads from. Empty fields mean GitHub.com.
// GitHub Enterprise Server has other addresses.
type PublicConfig struct {
	WebBaseURL     string
	ArchiveBaseURL string
	APIBaseURL     string
}

// PublicClient reads repositories over the Git smart HTTP address and the
// archive address, which take no REST quota and need no token. A private
// repository is read with an installation token.
type PublicClient struct {
	*httpclient.Base
	web, archive, api string
}

// NewPublicClient returns a client whose connections guard checks and whose
// redirects stay on the configured hosts.
func NewPublicClient(cfg PublicConfig, guard *httpclient.EndpointGuard, logger logging.Logger) *PublicClient {
	or := func(v, def string) string {
		if v == "" {
			v = def
		}
		return strings.TrimRight(v, "/")
	}
	c := &PublicClient{web: or(cfg.WebBaseURL, DefaultWebBaseURL), archive: or(cfg.ArchiveBaseURL, DefaultArchiveBaseURL), api: or(cfg.APIBaseURL, DefaultBaseURL)}
	var hosts []string
	for _, base := range []string{c.web, c.archive, c.api} {
		if u, err := url.Parse(base); err == nil {
			hosts = append(hosts, u.Scheme+"://"+u.Host)
		}
	}
	c.Base = httpclient.NewWithTransport(tracerName, logger, 0, guard.Transport(), func(req *http.Request, via []*http.Request) error {
		if !slices.Contains(hosts, req.URL.Scheme+"://"+req.URL.Host) || len(via) >= maxRedirects {
			return fmt.Errorf("%w: %s", httpclient.ErrRedirectRefused, req.URL.Host)
		}
		return nil
	})
	return c
}

// WebURL is the web address of the GitHub that is read, without a trailing
// slash. A repository's pages are below it.
func (c *PublicClient) WebURL() string { return c.web }

// Host is the host repository addresses name, such as github.com.
func (c *PublicClient) Host() string {
	u, err := url.Parse(c.web)
	if err != nil {
		return ""
	}
	return u.Host
}

// ListRefs returns the reference listing of a repository: "HEAD" and each full
// reference name to its SHA, an annotated tag also as "<name>^{}" to its
// commit. token is "" for a public repository. A repository that does not
// exist and a private one read without a token answer the same, ErrNotFound.
func (c *PublicClient) ListRefs(ctx context.Context, token, owner, repo string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, refsTimeout)
	defer cancel()
	header := http.Header{"User-Agent": {"git/2.0"}}
	if token != "" {
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token)))
	}
	_, span, resp, err := c.Do(ctx, httpclient.Request{
		Method: http.MethodGet, BaseURL: c.web, Path: "/{owner}/{repo}.git/info/refs",
		Params: []string{owner, repo}, Query: url.Values{"service": {"git-upload-pack"}}, Header: header,
	})
	defer span.End()
	if err != nil {
		return nil, transportError(ctx, withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		refused := c.HandleErrorResponse(span, resp, ErrUnexpectedStatus)
		// An anonymous read of a repository that is not public is a 401.
		if token == "" && resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("%w: %w", ErrNotFound, refused)
		}
		return nil, statusError(resp, refused, http.StatusNotFound)
	}
	refs, err := parseRefs(io.LimitReader(resp.Body, maxRefsBytes))
	if err != nil {
		return nil, transportError(ctx, fmt.Errorf("read reference listing: %w", err))
	}
	return refs, nil
}

var errRefListing = errors.New("not a reference listing")

// parseRefs reads the pkt-lines of a smart HTTP reference advertisement.
func parseRefs(r io.Reader) (map[string]string, error) {
	br := bufio.NewReader(r)
	refs := map[string]string{}
	flushes := 0
	// The advertisement is the service line, a flush, the references, a flush.
	for flushes < 2 {
		var size [4]byte
		if _, err := io.ReadFull(br, size[:]); err != nil {
			return nil, fmt.Errorf("%w: %w", errRefListing, err)
		}
		n, err := strconv.ParseUint(string(size[:]), 16, 16)
		if err != nil || (n > 0 && n < 4) {
			return nil, errRefListing
		}
		if n == 0 {
			flushes++
			continue
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(br, line); err != nil {
			return nil, fmt.Errorf("%w: %w", errRefListing, err)
		}
		text, _, _ := strings.Cut(strings.TrimSuffix(string(line), "\n"), "\x00")
		sha, name, ok := strings.Cut(text, " ")
		if ok && isCommitSHA(sha) && (name == "HEAD" || strings.HasPrefix(name, "refs/")) {
			refs[name] = sha
		}
	}
	return refs, nil
}

// GetArchive streams the gzip archive of commit sha to read. A public
// repository is read from the archive address. With a token the REST tarball
// route redirects there.
func (c *PublicClient) GetArchive(ctx context.Context, token, owner, repo, sha string, read func(io.Reader) error) error {
	ctx, cancel := context.WithTimeout(ctx, archiveTimeout)
	defer cancel()
	req := httpclient.Request{Method: http.MethodGet, BaseURL: c.archive, Path: "/{owner}/{repo}/tar.gz/{sha}", Params: []string{owner, repo, sha}}
	if token != "" {
		req.BaseURL, req.Path = c.api, "/repos/{owner}/{repo}/tarball/{sha}"
		req.Header = http.Header{"Authorization": {"Bearer " + token}}
	}
	_, span, resp, err := c.Do(ctx, req)
	defer span.End()
	if err != nil {
		return transportError(ctx, withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp, c.HandleErrorResponse(span, resp, ErrUnexpectedStatus), http.StatusNotFound)
	}
	if err := read(resp.Body); err != nil {
		return fmt.Errorf("%w: %w", c.RecordError(span, ErrArchive), err)
	}
	return nil
}

// withoutURL drops the address from a transport error. A redirected download
// address carries a token.
func withoutURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
