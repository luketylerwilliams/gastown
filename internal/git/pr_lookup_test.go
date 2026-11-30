package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLookupPullRequestRecordedURLSurvivesDeletedHead(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
case "$*" in
  *baseRepository*) printf 'unsupported field requested: %s\n' "$*" >&2; exit 2 ;;
esac
if [ "$1" = "pr" ] && [ "$2" = "view" ] && [ "$3" = "https://github.com/upstream/repo/pull/42" ]; then
  printf '%s\n' '{"number":42,"url":"https://github.com/upstream/repo/pull/42","state":"MERGED","mergedAt":"2026-07-13T12:00:00Z","headRefName":"fix/deleted-head","headRefOid":"abc123","headRepository":null,"headRepositoryOwner":{"login":"fork-owner"},"baseRepository":{"nameWithOwner":"upstream/repo"}}'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	pr, err := g.LookupPullRequest(PullRequestRef{URL: "https://github.com/upstream/repo/pull/42", Branch: "fix/deleted-head"})
	if err != nil {
		t.Fatalf("LookupPullRequest: %v", err)
	}
	if !pr.Merged() || pr.Number != 42 || pr.HeadOwner != "fork-owner" {
		t.Fatalf("unexpected PR: %+v", pr)
	}
	if pr.LookupSource != "recorded-url" {
		t.Fatalf("LookupSource = %q, want recorded-url", pr.LookupSource)
	}
}

func TestLookupPullRequestRecordedURLRejectsHeadDrift(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "view" ] && [ "$3" = "https://github.com/upstream/repo/pull/42" ]; then
  printf '%s\n' '{"number":42,"url":"https://github.com/upstream/repo/pull/42","state":"OPEN","mergedAt":"","headRefName":"fix/drift","headRefOid":"new-head","headRepository":{"nameWithOwner":"fork/repo"},"headRepositoryOwner":{"login":"fork"},"baseRepository":{"nameWithOwner":"upstream/repo"}}'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	_, err := g.LookupPullRequest(PullRequestRef{URL: "https://github.com/upstream/repo/pull/42", Branch: "fix/drift", HeadSHA: "submitted"})
	if err == nil || !strings.Contains(err.Error(), "head changed") {
		t.Fatalf("LookupPullRequest err = %v, want head changed", err)
	}
}

func TestLookupPullRequestQualifiedForkHead(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "api" ] && [ "$2" = "-X" ] && [ "$3" = "GET" ] && [ "$4" = "repos/upstream/repo/pulls" ]; then
  printf '%s\n' '[{"number":4474,"html_url":"https://github.com/upstream/repo/pull/4474","state":"open","merged_at":null,"head":{"ref":"fix/fork-head","sha":"sha4474","repo":{"full_name":"blairsilverberg/repo","owner":{"login":"blairsilverberg"}},"user":{"login":"blairsilverberg"}},"base":{"repo":{"full_name":"upstream/repo"}}}]'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	pr, err := g.LookupPullRequest(PullRequestRef{Branch: "fix/fork-head", HeadOwner: "blairsilverberg"})
	if err != nil {
		t.Fatalf("LookupPullRequest: %v", err)
	}
	if !pr.Open() || pr.Number != 4474 || pr.HeadOwner != "blairsilverberg" {
		t.Fatalf("unexpected PR: %+v", pr)
	}
	if pr.LookupSource != "qualified-head" {
		t.Fatalf("LookupSource = %q, want qualified-head", pr.LookupSource)
	}
}

func TestLookupPullRequestBranchAmbiguityFailsClosed(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "list" ]; then
  printf '%s\n' '[{"number":1,"url":"https://github.com/upstream/repo/pull/1","state":"OPEN","mergedAt":"","headRefName":"shared","headRefOid":"a1","headRepository":{"nameWithOwner":"one/repo"},"headRepositoryOwner":{"login":"one"},"baseRepository":{"nameWithOwner":"upstream/repo"}},{"number":2,"url":"https://github.com/upstream/repo/pull/2","state":"OPEN","mergedAt":"","headRefName":"shared","headRefOid":"b2","headRepository":{"nameWithOwner":"two/repo"},"headRepositoryOwner":{"login":"two"},"baseRepository":{"nameWithOwner":"upstream/repo"}}]'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	_, err := g.LookupPullRequest(PullRequestRef{Branch: "shared"})
	if !errors.Is(err, ErrPullRequestAmbiguous) {
		t.Fatalf("LookupPullRequest err = %v, want ErrPullRequestAmbiguous", err)
	}
	if !g.HasOpenPR("shared") {
		t.Fatal("HasOpenPR should protect branch deletion on ambiguous lookup")
	}
}

func TestLookupPullRequestBranchHeadSHADisambiguates(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "list" ]; then
  printf '%s\n' '[{"number":1,"url":"https://github.com/upstream/repo/pull/1","state":"CLOSED","mergedAt":"","headRefName":"shared","headRefOid":"old","headRepository":{"nameWithOwner":"one/repo"},"headRepositoryOwner":{"login":"one"},"baseRepository":{"nameWithOwner":"upstream/repo"}},{"number":2,"url":"https://github.com/upstream/repo/pull/2","state":"CLOSED","mergedAt":"2026-07-13T12:00:00Z","headRefName":"shared","headRefOid":"wanted","headRepository":{"nameWithOwner":"two/repo"},"headRepositoryOwner":{"login":"two"},"baseRepository":{"nameWithOwner":"upstream/repo"}}]'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	pr, err := g.LookupPullRequest(PullRequestRef{Branch: "shared", HeadSHA: "wanted"})
	if err != nil {
		t.Fatalf("LookupPullRequest: %v", err)
	}
	if pr.Number != 2 || !pr.Merged() {
		t.Fatalf("unexpected PR: %+v", pr)
	}
}

func TestFindPRNumberRequiresOpenPR(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "view" ] && [ "$3" = "99" ]; then
  printf '%s\n' '{"number":99,"url":"https://github.com/upstream/repo/pull/99","state":"CLOSED","mergedAt":"","headRefName":"closed","headRefOid":"abc","headRepository":{"nameWithOwner":"fork/repo"},"headRepositoryOwner":{"login":"fork"},"baseRepository":{"nameWithOwner":"upstream/repo"}}'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGitHubRemotes(t, g)

	number, err := g.FindPRNumberForRef(PullRequestRef{Number: 99})
	if err != nil {
		t.Fatalf("FindPRNumberForRef: %v", err)
	}
	if number != 0 {
		t.Fatalf("FindPRNumberForRef = %d, want 0 for closed-unmerged PR", number)
	}
}

func TestPullRequestApprovalAndMergeUseResolvedURLAndRepo(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "gh.log")
	t.Setenv("GH_LOG", logPath)
	installFakeGH(t, `#!/bin/sh
printf '%s\n' "$*" >> "$GH_LOG"
if [ "$1" = "pr" ] && [ "$2" = "view" ]; then
  printf '%s\n' '{"reviewDecision":"APPROVED"}'
  exit 0
fi
if [ "$1" = "pr" ] && [ "$2" = "merge" ]; then
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	pr := &PullRequestInfo{Number: 42, URL: "https://github.com/upstream/repo/pull/42", BaseRepo: "upstream/repo", HeadSHA: "abc123"}

	approved, err := g.IsPullRequestApproved(pr)
	if err != nil {
		t.Fatalf("IsPullRequestApproved: %v", err)
	}
	if !approved {
		t.Fatal("IsPullRequestApproved = false, want true")
	}
	if _, err := g.GhPrMergePullRequest(pr, "squash"); err != nil {
		t.Fatalf("GhPrMergePullRequest: %v", err)
	}

	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read gh log: %v", err)
	}
	log := string(logBytes)
	for _, want := range []string{
		"pr view https://github.com/upstream/repo/pull/42 --json reviewDecision --repo upstream/repo",
		"pr merge https://github.com/upstream/repo/pull/42 --squash --match-head-commit abc123 --repo upstream/repo",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("gh log missing %q\nlog:\n%s", want, log)
		}
	}
}

// addGiteaRemotes wires an origin shaped like a self-hosted Gitea forge
// (non-github.com host, credentials, port) and no upstream remote.
func addGiteaRemotes(t *testing.T, g *Git) {
	t.Helper()
	if _, err := g.AddRemote("origin", "http://user:token@gite.example.ts.net:3000/luke/repo.git"); err != nil && !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("AddRemote origin: %v", err)
	}
}

func TestHasOpenPullRequestNonGitHubRemoteFailsOpen(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	tests := []struct {
		name string
		ref  PullRequestRef
	}{
		{name: "branch-only lookup", ref: PullRequestRef{Branch: "polecat/test/merged"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := initTestRepo(t)
			g := NewGit(dir)
			addGiteaRemotes(t, g)
			if g.HasOpenPullRequest(tt.ref) {
				t.Fatal("HasOpenPullRequest must fail open on a non-GitHub remote so merged branch cleanup proceeds (gas-fk4 guard on Gitea)")
			}
			if g.HasOpenPR("polecat/test/merged") {
				t.Fatal("HasOpenPR must fail open on a non-GitHub remote")
			}
		})
	}
}

func TestLookupPullRequestNonGitHubRemoteReportsNotFound(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGiteaRemotes(t, g)

	_, err := g.LookupPullRequest(PullRequestRef{Branch: "polecat/test/merged"})
	if !errors.Is(err, ErrPullRequestNotFound) {
		t.Fatalf("LookupPullRequest err = %v, want ErrPullRequestNotFound on non-GitHub remote", err)
	}
	number, err := g.FindPRNumberForRef(PullRequestRef{Branch: "polecat/test/merged"})
	if err != nil || number != 0 {
		t.Fatalf("FindPRNumberForRef = %d, %v; want 0, nil on non-GitHub remote", number, err)
	}
}

func TestLookupPullRequestExplicitTargetRepoSkipsRemoteResolution(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
if [ "$1" = "pr" ] && [ "$2" = "list" ] && [ "$4" = "self-hosted.example/luke/repo" ]; then
  printf '%s\n' '[{"number":5,"url":"https://self-hosted.example/luke/repo/pull/5","state":"OPEN","mergedAt":"","headRefName":"feat/x","headRefOid":"abc123","headRepository":{"nameWithOwner":"luke/repo"},"headRepositoryOwner":{"login":"luke"},"baseRepository":{"nameWithOwner":"self-hosted.example/luke/repo"}}]'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGiteaRemotes(t, g)

	// An explicit TargetRepo must be honored even when no remote is GitHub:
	// remote-independent recorded/explicit identities are not gated on the
	// forge check; the lookup still runs against the caller's host.
	pr, err := g.LookupPullRequest(PullRequestRef{Branch: "feat/x", TargetRepo: "self-hosted.example/luke/repo"})
	if err != nil {
		t.Fatalf("LookupPullRequest with explicit TargetRepo: %v", err)
	}
	if pr == nil || pr.Number != 5 || !pr.Open() {
		t.Fatalf("unexpected PR: %+v", pr)
	}
}

func TestLookupPullRequestRecordedURLResolvesOnNonGitHubRemote(t *testing.T) {
	installFakeGH(t, `#!/bin/sh
case "$*" in
  *baseRepository*) printf 'unsupported field requested: %s\n' "$*" >&2; exit 2 ;;
esac
if [ "$1" = "pr" ] && [ "$2" = "view" ] && [ "$3" = "https://github.com/upstream/repo/pull/42" ]; then
  printf '%s\n' '{"number":42,"url":"https://github.com/upstream/repo/pull/42","state":"OPEN","mergedAt":"","headRefName":"feat/x","headRefOid":"abc123","headRepository":{"nameWithOwner":"upstream/repo"},"headRepositoryOwner":{"login":"upstream"},"baseRepository":{"nameWithOwner":"upstream/repo"}}'
  exit 0
fi
printf 'unexpected gh args: %s\n' "$*" >&2
exit 1
`)
	dir := initTestRepo(t)
	g := NewGit(dir)
	addGiteaRemotes(t, g)

	// A recorded GitHub PR identity still resolves even when origin is Gitea:
	// the recorded-url path is authoritative and remote-independent.
	pr, err := g.LookupPullRequest(PullRequestRef{URL: "https://github.com/upstream/repo/pull/42", Branch: "feat/x"})
	if err != nil {
		t.Fatalf("LookupPullRequest: %v", err)
	}
	if !pr.Open() || pr.Number != 42 {
		t.Fatalf("unexpected PR: %+v", pr)
	}
	if !g.HasOpenPullRequest(PullRequestRef{URL: "https://github.com/upstream/repo/pull/42", Branch: "feat/x"}) {
		t.Fatal("HasOpenPullRequest must still protect branches with a recorded open GitHub PR")
	}
}

func installFakeGH(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gh")
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func addGitHubRemotes(t *testing.T, g *Git) {
	t.Helper()
	if _, err := g.AddRemote("origin", "https://github.com/fork/repo.git"); err != nil && !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("AddRemote origin: %v", err)
	}
	if err := g.AddUpstreamRemote("https://github.com/upstream/repo.git"); err != nil {
		t.Fatalf("AddUpstreamRemote: %v", err)
	}
}
