package git

import (
	"errors"
	"fmt"
)

// Gitea PR lookup entry points used by the refinery gitea PR provider and by
// gt mq pr-status when the rig's origin is a Gitea/Gogs server.

// LookupGiteaPullRequest resolves the open PR for branch against the Gitea
// repository derived from the given remote URL (or an explicit apiBase/owner/repo
// override). headSHA, when non-empty, must match the PR head (fail-closed on
// drift). Returns ErrPullRequestNotFound when no open PR exists for the branch.
func (g *Git) LookupGiteaPullRequest(remoteURL, branch, headSHA string) (*PullRequestInfo, error) {
	client, err := NewGiteaClient(remoteURL, "")
	if err != nil {
		return nil, err
	}
	pr, err := client.FindGiteaPullRequest(branch, headSHA)
	if err != nil {
		if errors.Is(err, ErrPullRequestNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("gitea PR lookup for %s: %w", branch, err)
	}
	return pr, nil
}

// IsGiteaPRApproved checks whether the PR has an approving review state.
func (g *Git) IsGiteaPRApproved(remoteURL string, pr *PullRequestInfo) (bool, error) {
	client, err := NewGiteaClient(remoteURL, "")
	if err != nil {
		return false, err
	}
	return client.IsGiteaPRApproved(pr)
}

// HasOpenGiteaPullRequest is the forge-aware gas-fk4 branch-delete guard for
// Gitea origins. It reports whether the branch is protected from remote
// deletion: an open PR protects it (deleting would auto-close the PR and
// destroy the audit trail), a merged or absent PR does not. Any lookup error
// (missing GITEA_TOKEN, unreachable API, ambiguity) protects the branch,
// mirroring the fail-closed semantics of HasOpenPullRequest on GitHub.
func (g *Git) HasOpenGiteaPullRequest(remoteURL, branch, headSHA string) bool {
	client, err := NewGiteaClient(remoteURL, "")
	if err != nil {
		return true
	}
	pr, err := client.FindAnyGiteaPullRequest(branch, headSHA)
	if err != nil {
		return !errors.Is(err, ErrPullRequestNotFound)
	}
	return pr.Open()
}

// GhGiteaMergePullRequest merges a Gitea PR via the API (merge_style mapping
// in MergeGiteaPR). Returns the resulting commit SHA when available.
func (g *Git) GhGiteaMergePullRequest(remoteURL string, pr *PullRequestInfo, method string) (string, error) {
	client, err := NewGiteaClient(remoteURL, "")
	if err != nil {
		return "", err
	}
	return client.MergeGiteaPR(pr, method)
}
