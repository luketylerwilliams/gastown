package polecat

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// WorktreeIntegrityError marks structural worktree damage that is safe to
// distinguish from transient git, permission, or tooling failures.
type WorktreeIntegrityError struct {
	Path string
	Err  error
}

func (e *WorktreeIntegrityError) Error() string {
	if e.Err == nil {
		return e.Path
	}
	return e.Err.Error()
}

func (e *WorktreeIntegrityError) Unwrap() error {
	return e.Err
}

// IsStructuralWorktreeError reports whether err proves the worktree shape is
// broken, rather than only proving git could not answer a runtime query.
func IsStructuralWorktreeError(err error) bool {
	var integrityErr *WorktreeIntegrityError
	return errors.As(err, &integrityErr)
}

func structuralWorktreeError(path string, format string, args ...any) error {
	return &WorktreeIntegrityError{Path: path, Err: fmt.Errorf(format, args...)}
}

// VerifyWorktreeExists checks that clonePath is a git worktree whose .git
// indirection points at an existing gitdir.
func VerifyWorktreeExists(clonePath string) error {
	info, err := os.Stat(clonePath)
	if err != nil {
		if os.IsNotExist(err) {
			return structuralWorktreeError(clonePath, "worktree directory does not exist: %s", clonePath)
		}
		return fmt.Errorf("checking worktree directory: %w", err)
	}
	if !info.IsDir() {
		return structuralWorktreeError(clonePath, "worktree path is not a directory: %s", clonePath)
	}

	gitPath := filepath.Join(clonePath, ".git")
	if _, err := os.Stat(gitPath); err != nil {
		if os.IsNotExist(err) {
			return structuralWorktreeError(clonePath, "worktree missing .git file (not a valid git worktree): %s", clonePath)
		}
		return fmt.Errorf("checking .git: %w", err)
	}

	gitContent, err := os.ReadFile(gitPath)
	if err == nil {
		content := strings.TrimSpace(string(gitContent))
		if strings.HasPrefix(content, "gitdir: ") {
			gitdirPath := strings.TrimPrefix(content, "gitdir: ")
			if !filepath.IsAbs(gitdirPath) {
				gitdirPath = filepath.Join(clonePath, gitdirPath)
			}
			if _, err := os.Stat(gitdirPath); err != nil {
				if os.IsNotExist(err) {
					return structuralWorktreeError(clonePath, "worktree .git references nonexistent gitdir %s: %w", gitdirPath, err)
				}
				return fmt.Errorf("checking worktree gitdir %s: %w", gitdirPath, err)
			}
		}
	}

	cmd := exec.Command("git", "-C", clonePath, "rev-parse", "--git-dir")
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("worktree at %s is not a valid git repository: %s", clonePath, strings.TrimSpace(string(output)))
	}

	return nil
}

// WorktreeResidueState classifies a worktree path that is not a live git
// repository. It distinguishes the residue-only state — a directory tree left
// behind by an interrupted removal that provably contains no files — from
// paths that still hold content and must keep failing closed.
type WorktreeResidueState int

const (
	// ResidueLiveRepo means the path is a functioning git repository; callers
	// should use normal git-based checks.
	ResidueLiveRepo WorktreeResidueState = iota
	// ResidueMissing means the path does not exist at all.
	ResidueMissing
	// ResidueNotDir means the path exists but is not a directory.
	ResidueNotDir
	// ResidueHasFiles means the path holds at least one file (or a walk could
	// not prove otherwise); callers must fail closed.
	ResidueHasFiles
	// ResidueEmptyTree means the path is a directory tree containing zero
	// files (only empty subdirectories). This is the safe-to-nuke/clean
	// residue state produced by failed removals of root-owned trees.
	ResidueEmptyTree
)

// ClassifyWorktreeResidue inspects clonePath without invoking git. A path only
// qualifies as ResidueEmptyTree when it exists, is a directory, and a full
// walk finds zero regular files or symlinks; any unreadable entry keeps the
// classification at ResidueHasFiles so callers stay fail-closed.
func ClassifyWorktreeResidue(clonePath string) WorktreeResidueState {
	info, err := os.Stat(clonePath)
	if err != nil {
		if os.IsNotExist(err) {
			return ResidueMissing
		}
		return ResidueHasFiles
	}
	if !info.IsDir() {
		return ResidueNotDir
	}

	fileSeen := false
	unreadable := false
	walkErr := filepath.WalkDir(clonePath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Unreadable entries are indistinguishable from hidden content:
			// remember them and keep walking, but never claim the tree is empty.
			unreadable = true
			return nil
		}
		if !d.IsDir() {
			fileSeen = true
			return nil
		}
		return nil
	})
	if walkErr != nil || fileSeen || unreadable {
		return ResidueHasFiles
	}
	return ResidueEmptyTree
}
