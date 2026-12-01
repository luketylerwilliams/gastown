package refinery

import (
	"errors"

	"github.com/steveyegge/gastown/internal/git"
)

// giteaPRProvider implements PRProvider for Gitea/Gogs origins.
//
// Gas Town's merge queue was GitHub-only: pr-status and the gas-fk4 branch-
// delete guard both route through gh, which fails closed on non-GitHub
// remotes ("remote is not a GitHub repo"), so merged polecat/* branches were
// never deleted on Gitea-backed rigs (hq-aiso-79f). This provider talks to the
// Gitea REST API directly; auth via GITEA_TOKEN (see internal/git/gitea.go).
type giteaPRProvider struct {
	git       *git.Git
	remoteURL string
}

func newGiteaPRProvider(g *git.Git) (PRProvider, error) {
	remoteURL, err := g.RemoteURL("origin")
	if err != nil {
		return nil, err
	}
	return newGiteaPRProviderForTest(g, remoteURL)
}

// newGiteaPRProviderForTest builds the provider from an explicit origin URL so
// tests can point it at an httptest server.
func newGiteaPRProviderForTest(g *git.Git, remoteURL string) (PRProvider, error) {
	return &giteaPRProvider{git: g, remoteURL: remoteURL}, nil
}

func (p *giteaPRProvider) FindPullRequest(branch, _ string, _ int, headSHA string) (*git.PullRequestInfo, error) {
	pr, err := p.git.LookupGiteaPullRequest(p.remoteURL, branch, headSHA)
	if err != nil {
		if errors.Is(err, git.ErrPullRequestNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if !pr.Open() {
		return nil, nil
	}
	return pr, nil
}

func (p *giteaPRProvider) IsPRApproved(pr *git.PullRequestInfo) (bool, error) {
	return p.git.IsGiteaPRApproved(p.remoteURL, pr)
}

func (p *giteaPRProvider) MergePR(pr *git.PullRequestInfo, method string) (string, error) {
	return p.git.GhGiteaMergePullRequest(p.remoteURL, pr, method)
}
