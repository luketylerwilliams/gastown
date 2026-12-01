package polecat

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyWorktreeExistsStructuralFailures(t *testing.T) {
	tmp := t.TempDir()

	t.Run("missing directory", func(t *testing.T) {
		err := VerifyWorktreeExists(filepath.Join(tmp, "missing"))
		if !IsStructuralWorktreeError(err) {
			t.Fatalf("VerifyWorktreeExists missing dir structural = false, err=%v", err)
		}
		if !IsStructuralWorktreeError(fmt.Errorf("wrapped: %w", err)) {
			t.Fatalf("wrapped structural error was not classified as structural: %v", err)
		}
	})

	t.Run("path is file", func(t *testing.T) {
		path := filepath.Join(tmp, "file")
		if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		err := VerifyWorktreeExists(path)
		if !IsStructuralWorktreeError(err) {
			t.Fatalf("VerifyWorktreeExists file path structural = false, err=%v", err)
		}
	})

	t.Run("missing git file", func(t *testing.T) {
		path := filepath.Join(tmp, "missing-git")
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		err := VerifyWorktreeExists(path)
		if !IsStructuralWorktreeError(err) {
			t.Fatalf("VerifyWorktreeExists missing .git structural = false, err=%v", err)
		}
	})

	t.Run("broken gitdir reference", func(t *testing.T) {
		path := filepath.Join(tmp, "broken-gitdir")
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, ".git"), []byte("gitdir: missing-gitdir\n"), 0644); err != nil {
			t.Fatal(err)
		}
		err := VerifyWorktreeExists(path)
		if !IsStructuralWorktreeError(err) {
			t.Fatalf("VerifyWorktreeExists broken gitdir structural = false, err=%v", err)
		}
	})

	t.Run("invalid git content is non structural", func(t *testing.T) {
		path := filepath.Join(tmp, "invalid-git")
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, ".git"), []byte("not a gitdir"), 0644); err != nil {
			t.Fatal(err)
		}
		err := VerifyWorktreeExists(path)
		if err == nil {
			t.Fatal("VerifyWorktreeExists invalid git content returned nil")
		}
		if IsStructuralWorktreeError(err) {
			t.Fatalf("VerifyWorktreeExists invalid git content structural = true, err=%v", err)
		}
	})
}

func TestClassifyWorktreeResidue(t *testing.T) {
	tmp := t.TempDir()

	t.Run("missing path", func(t *testing.T) {
		if got := ClassifyWorktreeResidue(filepath.Join(tmp, "nope")); got != ResidueMissing {
			t.Fatalf("ClassifyWorktreeResidue(missing) = %v, want %v", got, ResidueMissing)
		}
	})

	t.Run("file path", func(t *testing.T) {
		path := filepath.Join(tmp, "file")
		if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
		if got := ClassifyWorktreeResidue(path); got != ResidueNotDir {
			t.Fatalf("ClassifyWorktreeResidue(file) = %v, want %v", got, ResidueNotDir)
		}
	})

	t.Run("empty tree with nested empty dirs", func(t *testing.T) {
		path := filepath.Join(tmp, "residue", "apps", "agent-orchestrator", "policies")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if got := ClassifyWorktreeResidue(path); got != ResidueEmptyTree {
			t.Fatalf("ClassifyWorktreeResidue(empty tree) = %v, want %v", got, ResidueEmptyTree)
		}
	})

	t.Run("tree with a file is not residue", func(t *testing.T) {
		path := filepath.Join(tmp, "with-file", "sub")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "leftover.txt"), []byte("data"), 0644); err != nil {
			t.Fatal(err)
		}
		if got := ClassifyWorktreeResidue(path); got != ResidueHasFiles {
			t.Fatalf("ClassifyWorktreeResidue(tree with file) = %v, want %v", got, ResidueHasFiles)
		}
	})

	t.Run("tree with only hidden files is not residue", func(t *testing.T) {
		path := filepath.Join(tmp, "hidden")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, ".git"), []byte("gitdir: gone\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if got := ClassifyWorktreeResidue(path); got != ResidueHasFiles {
			t.Fatalf("ClassifyWorktreeResidue(hidden file) = %v, want %v", got, ResidueHasFiles)
		}
	})

	t.Run("unreadable entry fails closed", func(t *testing.T) {
		path := filepath.Join(tmp, "unreadable")
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(path, "locked"), 0000); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(filepath.Join(path, "locked"), 0755) }()
		if got := ClassifyWorktreeResidue(path); got != ResidueHasFiles {
			t.Fatalf("ClassifyWorktreeResidue(unreadable entry) = %v, want fail-closed %v", got, ResidueHasFiles)
		}
	})
}
