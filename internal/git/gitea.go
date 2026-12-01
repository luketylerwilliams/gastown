package git

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Gitea forge support (hq-aiso-79f).
//
// Gas Town rigs whose origin is a Gitea/Gogs server (not GitHub) cannot use the
// gh-based PR lookup: githubRepoFromRemoteURL rejects non-GitHub remotes with
// "remote is not a GitHub repo", which makes gt mq pr-status error out and the
// refinery gas-fk4 branch-delete guard fail closed on every merge, leaving
// merged polecat/* and refinery/* refs to accumulate on the remote.
//
// This file adds a minimal Gitea REST client (Gitea API v1 is a superset of
// the older Gogs API) covering exactly what the merge queue needs:
//   - FindGiteaPullRequest: resolve the open PR for a head branch (head-SHA
//     validated by the caller via validatePullRequestHead)
//   - IsGiteaPRApproved: review-status check for require_review flows
//   - MergeGiteaPR: merge an open PR via the API
//
// Authentication uses the GITEA_TOKEN environment variable (any user token
// with read access to the repository; write access for merges), matching the
// BITBUCKET_TOKEN convention of the Bitbucket provider.

const giteaDefaultAPIVersion = "/api/v1"

// ParseGiteaRemote extracts the API base URL and owner/repo from a git remote
// URL pointing at a Gitea/Gogs server. Supported forms:
//
//	http://host:3000/owner/repo.git
//	https://host/owner/repo
//	git@host:owner/repo.git
func ParseGiteaRemote(remoteURL string) (apiBase, owner, repo string, err error) {
	s := strings.TrimSpace(remoteURL)
	var host, path string
	switch {
	case strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://"):
		rest := s
		if i := strings.Index(rest, "://"); i >= 0 {
			rest = rest[i+3:]
		}
		// Strip userinfo (user:token@) if present.
		if i := strings.LastIndex(rest, "@"); i >= 0 {
			rest = rest[i+1:]
		}
		host, path, _ = strings.Cut(rest, "/")
		if host == "" {
			return "", "", "", fmt.Errorf("gitea: cannot parse host from %q", remoteURL)
		}
		scheme := "http"
		if strings.HasPrefix(s, "https://") {
			scheme = "https"
		}
		apiBase = scheme + "://" + host
	case strings.HasPrefix(s, "git@"):
		rest := strings.TrimPrefix(s, "git@")
		host, path, _ = strings.Cut(rest, ":")
		if host == "" || path == "" {
			return "", "", "", fmt.Errorf("gitea: cannot parse host/path from %q", remoteURL)
		}
		apiBase = "http://" + host
	default:
		return "", "", "", fmt.Errorf("gitea: unsupported remote URL form: %q", remoteURL)
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	parts := strings.SplitN(path, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", fmt.Errorf("gitea: cannot parse owner/repo from %q", remoteURL)
	}
	return apiBase + giteaDefaultAPIVersion, parts[0], parts[1], nil
}

// GiteaClient wraps the Gitea REST API subset used by the merge queue.
type GiteaClient struct {
	httpClient *http.Client
	token      string
	apiBase    string // e.g. http://host:3000/api/v1
	owner      string
	repo       string
}

// NewGiteaClient builds a client from a git remote URL. The token comes from
// GITEA_TOKEN unless one is passed explicitly (tests).
func NewGiteaClient(remoteURL, token string) (*GiteaClient, error) {
	apiBase, owner, repo, err := ParseGiteaRemote(remoteURL)
	if err != nil {
		return nil, err
	}
	if token == "" {
		token = os.Getenv("GITEA_TOKEN")
	}
	if token == "" {
		return nil, fmt.Errorf("gitea: GITEA_TOKEN is required for Gitea PR operations")
	}
	return &GiteaClient{
		httpClient: http.DefaultClient,
		token:      token,
		apiBase:    apiBase,
		owner:      owner,
		repo:       repo,
	}, nil
}

// newGiteaClientForTest injects an HTTP client (httptest servers in tests).
func newGiteaClientForTest(apiBase, owner, repo, token string, hc *http.Client) *GiteaClient {
	return &GiteaClient{httpClient: hc, token: token, apiBase: apiBase, owner: owner, repo: repo}
}

// giteaRESTRequest performs an authenticated request against the Gitea API.
func (c *GiteaClient) giteaRESTRequest(method, path string, body any, result any) error {
	var reqBody *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("gitea: marshal request: %w", err)
		}
		reqBody = strings.NewReader(string(b))
	} else {
		reqBody = strings.NewReader("")
	}
	url := c.apiBase + path
	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		return fmt.Errorf("gitea: create request: %w", err)
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("gitea: %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("gitea: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitea: %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if result != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("gitea: decode response: %w", err)
		}
	}
	return nil
}

// giteaPullRequest is the Gitea API pull-request shape (fields we consume).
type giteaPullRequest struct {
	ID         int    `json:"id"`
	Number     int    `json:"number"`
	State      string `json:"state"`
	MergedAt   string `json:"merged_at"`
	HTMLURL    string `json:"html_url"`
	BaseBranch string `json:"base_branch"`
	Head       struct {
		Ref  string `json:"ref"`
		SHA  string `json:"sha"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"base"`
}

// toInfo normalizes a Gitea PR into the shared PullRequestInfo shape.
func (p *giteaPullRequest) toInfo() *PullRequestInfo {
	state := strings.ToUpper(p.State)
	if state == "CLOSED" && p.MergedAt != "" {
		state = "MERGED"
	}
	return &PullRequestInfo{
		Number:      p.Number,
		URL:         p.HTMLURL,
		State:       state,
		MergedAt:    p.MergedAt,
		HeadRefName: p.Head.Ref,
		HeadSHA:     p.Head.SHA,
		HeadRepo:    p.Head.Repo.FullName,
		BaseRepo:    p.Base.Repo.FullName,
	}
}

// FindGiteaPullRequest returns the open PR for the given head branch in this
// client's repository, or ErrPullRequestNotFound when none exists. headSHA,
// when non-empty, must match the PR head (fail-closed on drift).
func (c *GiteaClient) FindGiteaPullRequest(branch, headSHA string) (*PullRequestInfo, error) {
	return c.findPullRequest(branch, headSHA, "open")
}

// FindAnyGiteaPullRequest resolves a PR for the branch across all states
// (open, merged, closed), preferring an exact head-SHA match. Used by the
// gas-fk4 branch-delete guard on Gitea origins: a merged PR must NOT protect
// the branch (the whole point of the aiso-79f fix is that merged refs get
// deleted), while an open or lookup-failed PR keeps the branch protected.
func (c *GiteaClient) FindAnyGiteaPullRequest(branch, headSHA string) (*PullRequestInfo, error) {
	pr, err := c.findPullRequest(branch, headSHA, "open")
	if err == nil {
		return pr, nil
	}
	if !errors.Is(err, ErrPullRequestNotFound) {
		return nil, err
	}
	return c.findPullRequest(branch, headSHA, "closed")
}

func (c *GiteaClient) findPullRequest(branch, headSHA, state string) (*PullRequestInfo, error) {
	var raw []giteaPullRequest
	path := fmt.Sprintf("/repos/%s/%s/pulls?state=%s&limit=50", c.owner, c.repo, state)
	if err := c.giteaRESTRequest(http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	matches := make([]*PullRequestInfo, 0, len(raw))
	for i := range raw {
		pr := raw[i].toInfo()
		if pr.HeadRefName != "" && pr.HeadRefName != branch {
			continue
		}
		if headSHA != "" && pr.HeadSHA != headSHA {
			continue
		}
		pr.LookupSource = "gitea-head"
		matches = append(matches, pr)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("%w: no %s PR for head %s in %s/%s", ErrPullRequestNotFound, state, branch, c.owner, c.repo)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("%w: head %s in %s/%s matched %d %s PRs", ErrPullRequestAmbiguous, branch, c.owner, c.repo, len(matches), state)
	}
	return matches[0], nil
}

// IsGiteaPRApproved reports whether the PR has reached an approving review
// state. Gitea exposes this as status_label ("approved" / "changes_requested").
func (c *GiteaClient) IsGiteaPRApproved(pr *PullRequestInfo) (bool, error) {
	if pr == nil || pr.Number == 0 {
		return false, fmt.Errorf("pull request identity is missing")
	}
	var raw struct {
		StatusLabel string `json:"status_label"`
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d", c.owner, c.repo, pr.Number)
	if err := c.giteaRESTRequest(http.MethodGet, path, nil, &raw); err != nil {
		return false, err
	}
	return strings.EqualFold(raw.StatusLabel, "approved"), nil
}

// MergeGiteaPR merges an open PR via the API. method maps to Gitea's
// merge_style: "merge" -> "merge", "squash" -> "squash", "rebase" -> "rebase".
// Returns the resulting commit SHA when the API provides it.
func (c *GiteaClient) MergeGiteaPR(pr *PullRequestInfo, method string) (string, error) {
	if pr == nil || pr.Number == 0 {
		return "", fmt.Errorf("pull request identity is missing")
	}
	style := method
	switch strings.ToLower(method) {
	case "", "merge":
		style = "merge"
	case "squash", "rebase":
		style = method
	default:
		return "", fmt.Errorf("unsupported merge method %q (want merge, squash, rebase)", method)
	}
	body := map[string]string{"merge_style": style}
	var raw struct {
		SHA string `json:"sha"`
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", c.owner, c.repo, pr.Number)
	if err := c.giteaRESTRequest(http.MethodPost, path, body, &raw); err != nil {
		return "", err
	}
	return raw.SHA, nil
}
