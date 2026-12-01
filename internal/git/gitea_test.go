package git

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseGiteaRemote(t *testing.T) {
	tests := []struct {
		name    string
		url     string
		apiBase string
		owner   string
		repo    string
		wantErr bool
	}{
		{
			name:    "http with port and .git suffix",
			url:     "http://lukeserver.tailb90ec0.ts.net:3000/luke/aisocinabox.git",
			apiBase: "http://lukeserver.tailb90ec0.ts.net:3000/api/v1",
			owner:   "luke",
			repo:    "aisocinabox",
		},
		{
			name:    "https without .git",
			url:     "https://gitea.example.com/acme/widget",
			apiBase: "https://gitea.example.com/api/v1",
			owner:   "acme",
			repo:    "widget",
		},
		{
			name:    "userinfo stripped",
			url:     "http://luke:s3cret@host:3000/luke/repo.git",
			apiBase: "http://host:3000/api/v1",
			owner:   "luke",
			repo:    "repo",
		},
		{
			name:    "ssh form",
			url:     "git@gitea.example.com:acme/widget.git",
			apiBase: "http://gitea.example.com/api/v1",
			owner:   "acme",
			repo:    "widget",
		},
		{
			name:    "missing owner/repo",
			url:     "http://host:3000/nope",
			wantErr: true,
		},
		{
			name:    "unsupported scheme",
			url:     "ftp://host/owner/repo",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apiBase, owner, repo, err := ParseGiteaRemote(tt.url)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseGiteaRemote(%q) = %q/%q/%q, want error", tt.url, apiBase, owner, repo)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseGiteaRemote(%q): %v", tt.url, err)
			}
			if apiBase != tt.apiBase || owner != tt.owner || repo != tt.repo {
				t.Fatalf("got %s/%s/%s, want %s/%s/%s", apiBase, owner, repo, tt.apiBase, tt.owner, tt.repo)
			}
		})
	}
}

// newGiteaTestServer stands up a fake Gitea API serving one open PR for
// branch "polecat/chrome/fix+abc" at head SHA "deadbeef".
func newGiteaTestServer(t *testing.T, prs []map[string]any) (*httptest.Server, *string) {
	t.Helper()
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls") && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(prs)
		case strings.Contains(r.URL.Path, "/pulls/") && strings.HasSuffix(r.URL.Path, "/merge"):
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{"sha": "mergedsha"})
		default:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"status_label": "approved"})
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &authHeader
}

func giteaPRFixture(number int, branch, sha, state, mergedAt string) map[string]any {
	return map[string]any{
		"id":          number,
		"number":      number,
		"state":       state,
		"merged_at":   mergedAt,
		"html_url":    "http://gitea.test/luke/repo/pulls/" + itoa(number),
		"base_branch": "main",
		"head": map[string]any{
			"ref": branch,
			"sha": sha,
			"repo": map[string]any{
				"full_name": "luke/repo",
			},
		},
		"base": map[string]any{
			"repo": map[string]any{
				"full_name": "luke/repo",
			},
		},
	}
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

func TestFindGiteaPullRequestByHead(t *testing.T) {
	srv, auth := newGiteaTestServer(t, []map[string]any{
		giteaPRFixture(7, "polecat/chrome/fix+abc", "deadbeef", "open", ""),
		giteaPRFixture(8, "other/branch", "cafebabe", "open", ""),
	})
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	pr, err := client.FindGiteaPullRequest("polecat/chrome/fix+abc", "")
	if err != nil {
		t.Fatalf("FindGiteaPullRequest: %v", err)
	}
	if pr.Number != 7 || !pr.Open() || pr.HeadSHA != "deadbeef" {
		t.Fatalf("unexpected PR: %+v", pr)
	}
	if pr.LookupSource != "gitea-head" {
		t.Fatalf("LookupSource = %q, want gitea-head", pr.LookupSource)
	}
	if *auth != "token tok" {
		t.Fatalf("auth header = %q, want token tok", *auth)
	}
}

func TestFindGiteaPullRequestHeadSHAFilters(t *testing.T) {
	srv, _ := newGiteaTestServer(t, []map[string]any{
		giteaPRFixture(7, "polecat/chrome/fix+abc", "deadbeef", "open", ""),
	})
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	_, err := client.FindGiteaPullRequest("polecat/chrome/fix+abc", "submitted-sha")
	if err == nil || !errors.Is(err, ErrPullRequestNotFound) {
		t.Fatalf("err = %v, want ErrPullRequestNotFound on head drift", err)
	}

	pr, err := client.FindGiteaPullRequest("polecat/chrome/fix+abc", "deadbeef")
	if err != nil {
		t.Fatalf("FindGiteaPullRequest matching head: %v", err)
	}
	if pr.Number != 7 {
		t.Fatalf("Number = %d, want 7", pr.Number)
	}
}

func TestFindGiteaPullRequestNoneOpen(t *testing.T) {
	srv, _ := newGiteaTestServer(t, []map[string]any{})
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	_, err := client.FindGiteaPullRequest("polecat/chrome/fix+abc", "")
	if err == nil || !errors.Is(err, ErrPullRequestNotFound) {
		t.Fatalf("err = %v, want ErrPullRequestNotFound", err)
	}
}

func TestIsGiteaPRApproved(t *testing.T) {
	srv, _ := newGiteaTestServer(t, nil)
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	ok, err := client.IsGiteaPRApproved(&PullRequestInfo{Number: 7})
	if err != nil {
		t.Fatalf("IsGiteaPRApproved: %v", err)
	}
	if !ok {
		t.Fatal("IsGiteaPRApproved = false, want true (fixture status_label=approved)")
	}
}

func TestMergeGiteaPR(t *testing.T) {
	srv, _ := newGiteaTestServer(t, nil)
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	sha, err := client.MergeGiteaPR(&PullRequestInfo{Number: 7}, "squash")
	if err != nil {
		t.Fatalf("MergeGiteaPR: %v", err)
	}
	if sha != "mergedsha" {
		t.Fatalf("merge sha = %q, want mergedsha", sha)
	}

	if _, err := client.MergeGiteaPR(&PullRequestInfo{Number: 7}, "bogus"); err == nil {
		t.Fatal("MergeGiteaPR(bogus) should fail")
	}
}

func TestNewGiteaClientRequiresToken(t *testing.T) {
	t.Setenv("GITEA_TOKEN", "")
	if _, err := NewGiteaClient("http://host:3000/owner/repo.git", ""); err == nil {
		t.Fatal("NewGiteaClient without token should fail")
	}
	t.Setenv("GITEA_TOKEN", "from-env")
	c, err := NewGiteaClient("http://host:3000/owner/repo.git", "")
	if err != nil {
		t.Fatalf("NewGiteaClient with env token: %v", err)
	}
	if c.token != "from-env" {
		t.Fatalf("token = %q, want from-env", c.token)
	}
}

// giteaStateTestServer serves an open-PR list and a closed-PR list per state.
func giteaStateTestServer(t *testing.T, open, closed []map[string]any) (*httptest.Server, *string) {
	t.Helper()
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("state") {
		case "closed":
			json.NewEncoder(w).Encode(closed)
		default:
			json.NewEncoder(w).Encode(open)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &authHeader
}

func TestFindAnyGiteaPullRequestOpenWins(t *testing.T) {
	srv, _ := giteaStateTestServer(t,
		[]map[string]any{giteaPRFixture(7, "polecat/chrome/fix+abc", "deadbeef", "open", "")},
		[]map[string]any{giteaPRFixture(8, "polecat/chrome/fix+abc", "cafebabe", "merged", "2026-01-01T00:00:00Z")})
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	pr, err := client.FindAnyGiteaPullRequest("polecat/chrome/fix+abc", "")
	if err != nil {
		t.Fatalf("FindAnyGiteaPullRequest: %v", err)
	}
	if pr.Number != 7 || !pr.Open() {
		t.Fatalf("unexpected PR: %+v", pr)
	}
}

func TestFindAnyGiteaPullRequestFallsBackToClosed(t *testing.T) {
	srv, _ := giteaStateTestServer(t,
		nil,
		[]map[string]any{giteaPRFixture(8, "polecat/chrome/fix+abc", "cafebabe", "merged", "2026-01-01T00:00:00Z")})
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	pr, err := client.FindAnyGiteaPullRequest("polecat/chrome/fix+abc", "")
	if err != nil {
		t.Fatalf("FindAnyGiteaPullRequest (closed): %v", err)
	}
	if pr.Number != 8 || pr.Open() {
		t.Fatalf("unexpected PR: %+v", pr)
	}
}

func TestFindAnyGiteaPullRequestNone(t *testing.T) {
	srv, _ := giteaStateTestServer(t, nil, nil)
	client := newGiteaClientForTest(srv.URL+"/api/v1", "luke", "repo", "tok", srv.Client())

	_, err := client.FindAnyGiteaPullRequest("polecat/chrome/fix+abc", "")
	if err == nil || !errors.Is(err, ErrPullRequestNotFound) {
		t.Fatalf("err = %v, want ErrPullRequestNotFound", err)
	}
}

func TestHasOpenGiteaPullRequestGuard(t *testing.T) {
	g := NewGit(t.TempDir())

	// No GITEA_TOKEN -> lookup error -> protected (fail-closed).
	t.Setenv("GITEA_TOKEN", "")
	if !g.HasOpenGiteaPullRequest("http://host:3000/luke/repo.git", "polecat/x/y", "") {
		t.Fatal("missing token must protect the branch (fail-closed)")
	}

	// Open PR on the branch -> protected.
	openSrv, _ := giteaStateTestServer(t,
		[]map[string]any{giteaPRFixture(7, "polecat/x/y", "deadbeef", "open", "")}, nil)
	t.Setenv("GITEA_TOKEN", "tok")
	if !g.HasOpenGiteaPullRequest(openSrv.URL+"/luke/repo.git", "polecat/x/y", "") {
		t.Fatal("open PR must protect the branch")
	}

	// Only a merged PR -> NOT protected (this is the aiso-79f fix: merged
	// polecat refs must be deletable again).
	mergedSrv, _ := giteaStateTestServer(t,
		nil,
		[]map[string]any{giteaPRFixture(8, "polecat/x/y", "cafebabe", "merged", "2026-01-01T00:00:00Z")})
	if g.HasOpenGiteaPullRequest(mergedSrv.URL+"/luke/repo.git", "polecat/x/y", "") {
		t.Fatal("merged-only PR must not protect the branch")
	}

	// No PR at all -> NOT protected.
	emptySrv, _ := giteaStateTestServer(t, nil, nil)
	if g.HasOpenGiteaPullRequest(emptySrv.URL+"/luke/repo.git", "polecat/x/y", "") {
		t.Fatal("absent PR must not protect the branch")
	}

	// Head-SHA drift on the only open PR -> lookup not-found -> NOT protected.
	driftSrv, _ := giteaStateTestServer(t,
		[]map[string]any{giteaPRFixture(7, "polecat/x/y", "other-sha", "open", "")}, nil)
	if g.HasOpenGiteaPullRequest(driftSrv.URL+"/luke/repo.git", "polecat/x/y", "deadbeef") {
		t.Fatal("head-drifted open PR must not match (branch head moved past it)")
	}
}
