package daemon

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckpointDogInterval_Default(t *testing.T) {
	interval := checkpointDogInterval(nil)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_NilPatrols(t *testing.T) {
	config := &DaemonPatrolConfig{}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_NilCheckpointDog(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval %v, got %v", defaultCheckpointDogInterval, interval)
	}
}

func TestCheckpointDogInterval_Configured(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "5m",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != 5*time.Minute {
		t.Errorf("expected 5m, got %v", interval)
	}
}

func TestCheckpointDogInterval_InvalidFallsBack(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "not-a-duration",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval for invalid config, got %v", interval)
	}
}

func TestCheckpointDogInterval_ZeroFallsBack(t *testing.T) {
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled:     true,
				IntervalStr: "0s",
			},
		},
	}
	interval := checkpointDogInterval(config)
	if interval != defaultCheckpointDogInterval {
		t.Errorf("expected default interval for zero config, got %v", interval)
	}
}

func TestCheckpointDogEnabled(t *testing.T) {
	// Nil config → disabled (opt-in patrol)
	if IsPatrolEnabled(nil, "checkpoint_dog") {
		t.Error("expected checkpoint_dog disabled for nil config")
	}

	// Explicitly enabled
	config := &DaemonPatrolConfig{
		Patrols: &PatrolsConfig{
			CheckpointDog: &CheckpointDogConfig{
				Enabled: true,
			},
		},
	}
	if !IsPatrolEnabled(config, "checkpoint_dog") {
		t.Error("expected checkpoint_dog enabled")
	}

	// Explicitly disabled
	config.Patrols.CheckpointDog.Enabled = false
	if IsPatrolEnabled(config, "checkpoint_dog") {
		t.Error("expected checkpoint_dog disabled when Enabled=false")
	}
}

func TestResolveCheckpointWorkDir_NestedLayout(t *testing.T) {
	// New polecat layout: polecats/<name>/<rigName>/.git is the worktree.
	tmp := t.TempDir()
	rig := "myrig"
	polecat := "alice"
	polecatsDir := filepath.Join(tmp, "polecats")
	worktree := filepath.Join(polecatsDir, polecat, rig)
	if err := os.MkdirAll(filepath.Join(worktree, ".git"), 0o755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got := resolveCheckpointWorkDir(polecatsDir, polecat, rig)
	if got != worktree {
		t.Errorf("got %q, want %q", got, worktree)
	}
}

func TestResolveCheckpointWorkDir_LegacyFlatLayout(t *testing.T) {
	// Legacy layout: polecats/<name>/.git directly. polecat.Manager still
	// recognizes this; checkpoint_dog must too rather than silently skip.
	tmp := t.TempDir()
	rig := "myrig"
	polecat := "bob"
	polecatsDir := filepath.Join(tmp, "polecats")
	worktree := filepath.Join(polecatsDir, polecat)
	if err := os.MkdirAll(filepath.Join(worktree, ".git"), 0o755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got := resolveCheckpointWorkDir(polecatsDir, polecat, rig)
	if got != worktree {
		t.Errorf("got %q, want %q (legacy flat layout)", got, worktree)
	}
}

func TestResolveCheckpointWorkDir_NoGitNeitherLevel(t *testing.T) {
	// Critical regression case: polecat container exists but has no .git
	// at either level. Function MUST return "" so the caller skips, NOT
	// fall back to a parent dir (which would have the workspace's .git
	// and cause the wrong-branch checkpoint bug this code prevents).
	tmp := t.TempDir()
	rig := "myrig"
	polecat := "carol"
	polecatsDir := filepath.Join(tmp, "polecats")
	if err := os.MkdirAll(filepath.Join(polecatsDir, polecat, rig), 0o755); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// Simulate top-level workspace .git that git would walk up to find.
	// resolveCheckpointWorkDir must NOT return a path that lets git walk
	// to this — it should return "" so the caller skips entirely.
	if err := os.MkdirAll(filepath.Join(tmp, ".git"), 0o755); err != nil {
		t.Fatalf("setup parent .git: %v", err)
	}
	got := resolveCheckpointWorkDir(polecatsDir, polecat, rig)
	if got != "" {
		t.Errorf("got %q, want empty (skip — no polecat-level .git)", got)
	}
}

func TestResolveCheckpointWorkDir_PrefersNestedOverFlat(t *testing.T) {
	// If both levels have .git (transitional state during a migration),
	// prefer the nested (newer) layout.
	tmp := t.TempDir()
	rig := "myrig"
	polecat := "dave"
	polecatsDir := filepath.Join(tmp, "polecats")
	flat := filepath.Join(polecatsDir, polecat)
	nested := filepath.Join(flat, rig)
	for _, d := range []string{flat, nested} {
		if err := os.MkdirAll(filepath.Join(d, ".git"), 0o755); err != nil {
			t.Fatalf("setup %s: %v", d, err)
		}
	}
	got := resolveCheckpointWorkDir(polecatsDir, polecat, rig)
	if got != nested {
		t.Errorf("got %q, want nested %q", got, nested)
	}
}

func TestIsGitWorktree(t *testing.T) {
	tmp := t.TempDir()
	if isGitWorktree(tmp) {
		t.Error("empty dir should not be a worktree")
	}
	// .git as directory (full clone)
	dirGit := filepath.Join(tmp, "fullclone")
	if err := os.MkdirAll(filepath.Join(dirGit, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitWorktree(dirGit) {
		t.Error(".git directory should count as worktree")
	}
	// .git as file (linked worktree — git uses a file pointing to commondir)
	fileGit := filepath.Join(tmp, "linked")
	if err := os.MkdirAll(fileGit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fileGit, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isGitWorktree(fileGit) {
		t.Error(".git file (linked worktree) should count as worktree")
	}
}

func TestCheckpointWorktreeExcludesNestedRuntimeArtifacts(t *testing.T) {
	workDir := t.TempDir()
	mustRunGit(t, workDir, "init")
	mustRunGit(t, workDir, "config", "user.name", "Checkpoint Dog")
	mustRunGit(t, workDir, "config", "user.email", "checkpoint@example.com")

	if err := os.MkdirAll(filepath.Join(workDir, "src"), 0o755); err != nil {
		t.Fatalf("setup src: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(workDir, "web", ".beads"), 0o755); err != nil {
		t.Fatalf("setup nested runtime dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "src", "app.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "web", ".beads", "redirect"), []byte("before\n"), 0o644); err != nil {
		t.Fatalf("write runtime file: %v", err)
	}
	mustRunGit(t, workDir, "add", "src/app.go", "web/.beads/redirect")
	mustRunGit(t, workDir, "commit", "-m", "initial")

	if err := os.WriteFile(filepath.Join(workDir, "src", "app.go"), []byte("package main\n// checkpoint me\n"), 0o644); err != nil {
		t.Fatalf("modify source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "web", ".beads", "redirect"), []byte("after\n"), 0o644); err != nil {
		t.Fatalf("modify runtime file: %v", err)
	}

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if !d.checkpointWorktree(workDir, "rig", "polecat") {
		t.Fatal("checkpointWorktree did not create a checkpoint commit")
	}

	if got := strings.TrimSpace(mustRunGit(t, workDir, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")); got != "src/app.go" {
		t.Fatalf("checkpoint commit changed %q, want only src/app.go", got)
	}
	if got := strings.TrimSpace(mustRunGit(t, workDir, "diff", "--cached", "--name-only")); got != "" {
		t.Fatalf("runtime artifact remained staged: %q", got)
	}
	if got := strings.TrimSpace(mustRunGit(t, workDir, "diff", "--", "web/.beads/redirect")); got == "" {
		t.Fatal("nested runtime artifact change was committed or lost; want it left unstaged in worktree")
	}
}

func TestCheckpointWorktreeSkipsRuntimeOnlyNestedArtifacts(t *testing.T) {
	workDir := t.TempDir()
	mustRunGit(t, workDir, "init")
	mustRunGit(t, workDir, "config", "user.name", "Checkpoint Dog")
	mustRunGit(t, workDir, "config", "user.email", "checkpoint@example.com")

	if err := os.MkdirAll(filepath.Join(workDir, "web", ".beads"), 0o755); err != nil {
		t.Fatalf("setup nested runtime dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "web", ".beads", "redirect"), []byte("before\n"), 0o644); err != nil {
		t.Fatalf("write runtime file: %v", err)
	}
	mustRunGit(t, workDir, "add", "web/.beads/redirect")
	mustRunGit(t, workDir, "commit", "-m", "initial")
	before := mustRunGit(t, workDir, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(workDir, "web", ".beads", "redirect"), []byte("after\n"), 0o644); err != nil {
		t.Fatalf("modify runtime file: %v", err)
	}

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if d.checkpointWorktree(workDir, "rig", "polecat") {
		t.Fatal("checkpointWorktree created a checkpoint for runtime-only changes")
	}
	if after := mustRunGit(t, workDir, "rev-parse", "HEAD"); after != before {
		t.Fatalf("checkpointWorktree advanced HEAD to %s, want %s", after, before)
	}
	if got := strings.TrimSpace(mustRunGit(t, workDir, "diff", "--cached", "--name-only")); got != "" {
		t.Fatalf("runtime artifact remained staged: %q", got)
	}
	if got := strings.TrimSpace(mustRunGit(t, workDir, "diff", "--", "web/.beads/redirect")); got == "" {
		t.Fatal("nested runtime artifact change was lost; want it left unstaged in worktree")
	}
}

// setupCheckpointPublishRepo builds a work repo whose origin is a local bare
// clone seeded with branchName at the initial commit, mirroring how a polecat
// worktree starts on (or behind) the rig default branch on origin.
func setupCheckpointPublishRepo(t *testing.T, branchName string) (workDir, originDir string) {
	t.Helper()
	base := t.TempDir()
	workDir = filepath.Join(base, "work")
	originDir = filepath.Join(base, "origin.git")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, workDir, "init", "-b", "main")
	mustRunGit(t, workDir, "config", "user.name", "Checkpoint Dog")
	mustRunGit(t, workDir, "config", "user.email", "checkpoint@example.com")
	if err := os.WriteFile(filepath.Join(workDir, "file.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, workDir, "add", "file.txt")
	mustRunGit(t, workDir, "commit", "-m", "initial")
	mustRunGit(t, workDir, "branch", branchName)
	mustRunGit(t, workDir, "checkout", branchName)

	out := mustRunGit(t, workDir, "rev-parse", "HEAD")
	mustRunGit(t, workDir, "init", "--bare", originDir)
	// Seed origin with the branch (and main, the upstream polecat worktrees
	// inherit from their spawn point) at the initial commit only.
	mustRunGit(t, workDir, "push", originDir,
		fmt.Sprintf("%s:refs/heads/%s", strings.TrimSpace(out), branchName))
	if branchName != "main" {
		mustRunGit(t, workDir, "push", originDir, "main:refs/heads/main")
		mustRunGit(t, workDir, "update-ref", "refs/remotes/origin/main", strings.TrimSpace(out))
	}
	// Simulate a stale fetch: origin/<branch> exists locally at the old tip.
	mustRunGit(t, workDir, "update-ref", "refs/remotes/origin/"+branchName, strings.TrimSpace(out))
	mustRunGit(t, workDir, "remote", "add", "origin", originDir)
	return workDir, originDir
}

func writeCheckpointChange(t *testing.T, workDir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(workDir, "file.txt"), []byte("checkpoint me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hq-5d4ko acceptance 1+2: a checkpoint commit on a polecat branch whose
// upstream is the rig default branch must still be published to origin via an
// explicit refspec within the patrol cycle.
func TestCheckpointWorktreePublishesPolecatBranchDespiteUpstreamMain(t *testing.T) {
	workDir, originDir := setupCheckpointPublishRepo(t, "polecat/rust/epic-1")
	// The GT polecat shape: branch was created from main, so its upstream
	// resolves to origin/main. A plain push would be rejected here.
	mustRunGit(t, workDir, "branch", "--set-upstream-to=origin/main",
		"polecat/rust/epic-1", "--")

	writeCheckpointChange(t, workDir)
	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if !d.checkpointWorktree(workDir, "rig", "rust") {
		t.Fatal("checkpointWorktree did not create a checkpoint commit")
	}

	head := strings.TrimSpace(mustRunGit(t, workDir, "rev-parse", "HEAD"))
	remoteRef := strings.TrimSpace(mustRunGit(t, originDir,
		"rev-parse", "--verify", "refs/heads/polecat/rust/epic-1"))
	if remoteRef != head {
		t.Fatalf("origin branch at %s, want checkpoint HEAD %s (checkpoint not published)", remoteRef, head)
	}
}

// hq-5d4ko acceptance 4: publish is best-effort — a failing push must not
// fail the checkpoint.
func TestCheckpointPublishFailureDoesNotFailCheckpoint(t *testing.T) {
	workDir, originDir := setupCheckpointPublishRepo(t, "polecat/rust/epic-1")
	mustRunGit(t, workDir, "branch", "--set-upstream-to=origin/main",
		"polecat/rust/epic-1", "--")

	writeCheckpointChange(t, workDir)
	// Make the push unable to reach origin.
	mustRunGit(t, workDir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone.git"))

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if !d.checkpointWorktree(workDir, "rig", "rust") {
		t.Fatal("failed publish must not fail the checkpoint commit")
	}
	// And the remote really has nothing new.
	if _, err := runGitCmd(originDir, "rev-parse", "--verify",
		"refs/heads/polecat/rust/epic-1^2"); err == nil {
		t.Fatal("origin unexpectedly received a checkpoint commit")
	}
}

// The dog must never publish anything but polecat/* branches — a checkpoint in
// a rig or mayor worktree must not push to main.
func TestCheckpointPublishSkipsNonPolecatBranches(t *testing.T) {
	base := t.TempDir()
	workDir := filepath.Join(base, "work")
	originDir := filepath.Join(base, "origin.git")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, workDir, "init", "-b", "main")
	mustRunGit(t, workDir, "config", "user.name", "Checkpoint Dog")
	mustRunGit(t, workDir, "config", "user.email", "checkpoint@example.com")
	if err := os.WriteFile(filepath.Join(workDir, "file.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, workDir, "add", "file.txt")
	mustRunGit(t, workDir, "commit", "-m", "initial")
	mustRunGit(t, workDir, "init", "--bare", originDir)
	mustRunGit(t, workDir, "push", originDir, "main:refs/heads/main")
	mustRunGit(t, workDir, "remote", "add", "origin", originDir)

	writeCheckpointChange(t, workDir)

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if !d.checkpointWorktree(workDir, "rig", "mayor") {
		t.Fatal("checkpointWorktree did not create a checkpoint commit")
	}
	head := strings.TrimSpace(mustRunGit(t, workDir, "rev-parse", "HEAD"))
	remoteMain := strings.TrimSpace(mustRunGit(t, originDir, "rev-parse", "--verify", "refs/heads/main"))
	if remoteMain == head {
		t.Fatal("checkpoint to a worktree on main must never publish to origin main")
	}
}

// Already-published HEADs (agent pushed its own work) must not be re-pushed
// every patrol.
func TestCheckpointPublishSkipsUpToDateBranch(t *testing.T) {
	workDir, _ := setupCheckpointPublishRepo(t, "polecat/rust/epic-1")
	writeCheckpointChange(t, workDir)
	mustRunGit(t, workDir, "add", "file.txt")
	mustRunGit(t, workDir, "commit", "-m", "agent pushed this")
	// Origin has HEAD both locally (stale fetch refs) and remotely.
	mustRunGit(t, workDir, "push", "origin", "HEAD:refs/heads/polecat/rust/epic-1")

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if d.publishCheckpointBranch(workDir) {
		t.Fatal("publishCheckpointBranch re-published an up-to-date branch")
	}
}

// No checkpoint commit means nothing to publish: the origin branch stays at
// its old tip.
func TestCheckpointNoCommitDoesNotPublish(t *testing.T) {
	workDir, originDir := setupCheckpointPublishRepo(t, "polecat/rust/epic-1")
	before := strings.TrimSpace(mustRunGit(t, originDir,
		"rev-parse", "--verify", "refs/heads/polecat/rust/epic-1"))

	d := &Daemon{logger: log.New(io.Discard, "", 0)}
	if d.checkpointWorktree(workDir, "rig", "rust") {
		t.Fatal("checkpointWorktree created a commit in a clean worktree")
	}
	after := strings.TrimSpace(mustRunGit(t, originDir,
		"rev-parse", "--verify", "refs/heads/polecat/rust/epic-1"))
	if after != before {
		t.Fatalf("origin branch moved from %s to %s without a checkpoint", before, after)
	}
}

func mustRunGit(t *testing.T, workDir string, args ...string) string {
	t.Helper()
	out, err := runGitCmd(workDir, args...)
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return out
}
