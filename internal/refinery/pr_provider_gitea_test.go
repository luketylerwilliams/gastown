package refinery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/steveyegge/gastown/internal/git"
)

// giteaProviderTestServer serves a Gitea API whose open-PR list contains one
// PR for the given branch (empty branch = no open PRs). Returns the server and
// a pointer to the last Authorization header seen.
func giteaProviderTestServer(t *testing.T, branch string) (*httptest.Server, *string) {
	t.Helper()
	var authHeader string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		resp := []map[string]any{}
		if branch != "" {
			resp = append(resp, map[string]any{
				"id": 1, "number": 42, "state": "open", "merged_at": "",
				"html_url": srv.URL + "/luke/repo/pulls/42",
				"head":     map[string]any{"ref": branch, "sha": "abc123"},
				"base":     map[string]any{},
			})
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv, &authHeader
}

func TestGiteaPRProviderFindPullRequest(t *testing.T) {
	srv, _ := giteaProviderTestServer(t, "polecat/chrome/fix+abc")
	t.Setenv("GITEA_TOKEN", "tok")

	g := git.NewGit(t.TempDir())
	provider, err := newGiteaPRProviderForTest(g, srv.URL+"/luke/repo.git")
	if err != nil {
		t.Fatalf("newGiteaPRProvider: %v", err)
	}

	pr, err := provider.FindPullRequest("polecat/chrome/fix+abc", "", 0, "")
	if err != nil {
		t.Fatalf("FindPullRequest: %v", err)
	}
	if pr == nil || pr.Number != 42 || !pr.Open() {
		t.Fatalf("unexpected PR: %+v", pr)
	}

	// No open PR for an unknown branch -> nil, no error.
	emptySrv, _ := giteaProviderTestServer(t, "")
	emptyProvider, err := newGiteaPRProviderForTest(g, emptySrv.URL+"/luke/repo.git")
	if err != nil {
		t.Fatalf("newGiteaPRProvider (empty): %v", err)
	}
	pr, err = emptyProvider.FindPullRequest("polecat/chrome/other", "", 0, "")
	if err != nil {
		t.Fatalf("FindPullRequest (none): %v", err)
	}
	if pr != nil {
		t.Fatalf("expected nil PR, got %+v", pr)
	}
}
