package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeNvmVersion creates a fake nvm layout: <root>/.nvm/versions/node/<name>/bin
// plus optional alias files, and returns the nvm root.
func writeNvmVersion(t *testing.T, nvmRoot, version string, aliases map[string]string) string {
	t.Helper()
	bin := filepath.Join(nvmRoot, "versions", "node", version, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range aliases {
		ap := filepath.Join(nvmRoot, "alias", name)
		if err := os.MkdirAll(filepath.Dir(ap), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ap, []byte(target+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

func TestNodeEnvPathOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GT_NODE_BIN_DIR", dir)
	got := NodeEnvPath("/usr/bin:/bin")
	if !strings.HasPrefix(got, dir+string(os.PathListSeparator)) {
		t.Fatalf("expected override dir first, got %q", got)
	}
}

func TestNodeEnvPathNoopWhenNpmPresent(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", filepath.Join(t.TempDir(), "nonexistent"))
	path := bin + string(os.PathListSeparator) + "/usr/bin"
	if got := NodeEnvPath(path); got != path {
		t.Fatalf("expected unchanged PATH, got %q", got)
	}
}

func TestNodeEnvPathNvmDefaultAlias(t *testing.T) {
	nvmRoot := t.TempDir()
	bin22 := writeNvmVersion(t, nvmRoot, "v22.23.2", map[string]string{"default": "v22.23.2"})
	writeNvmVersion(t, nvmRoot, "v9.0.0", nil)
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", nvmRoot)

	got := NodeEnvPath("/usr/bin:/bin")
	if !strings.HasPrefix(got, bin22+string(os.PathListSeparator)) {
		t.Fatalf("expected nvm default bin first, got %q", got)
	}
}

func TestNodeEnvPathNvmChainedAlias(t *testing.T) {
	nvmRoot := t.TempDir()
	bin22 := writeNvmVersion(t, nvmRoot, "v22.23.2", map[string]string{
		"default": "lts/hydrogen",
	})
	// alias file for lts/hydrogen
	ap := filepath.Join(nvmRoot, "alias", "lts", "hydrogen")
	if err := os.MkdirAll(filepath.Dir(ap), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ap, []byte("v22.23.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", nvmRoot)

	got := NodeEnvPath("/usr/bin")
	if !strings.HasPrefix(got, bin22+string(os.PathListSeparator)) {
		t.Fatalf("expected chained-alias bin first, got %q", got)
	}
}

func TestNodeEnvPathNvmNewestFallback(t *testing.T) {
	nvmRoot := t.TempDir()
	binNewest := writeNvmVersion(t, nvmRoot, "v10.0.0", nil)
	writeNvmVersion(t, nvmRoot, "v9.0.0", nil) // lexically "greater", numerically lesser
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", nvmRoot)

	got := NodeEnvPath("/usr/bin")
	if !strings.HasPrefix(got, binNewest+string(os.PathListSeparator)) {
		t.Fatalf("expected newest numeric version first, got %q", got)
	}
}

func TestNodeEnvPathNoNvmUnchanged(t *testing.T) {
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", filepath.Join(t.TempDir(), "missing"))
	path := "/usr/bin:/bin"
	if got := NodeEnvPath(path); got != path {
		t.Fatalf("expected unchanged PATH, got %q", got)
	}
}

func TestNodeEnvPathAlreadyIncluded(t *testing.T) {
	nvmRoot := t.TempDir()
	bin := writeNvmVersion(t, nvmRoot, "v22.0.0", map[string]string{"default": "v22.0.0"})
	t.Setenv("GT_NODE_BIN_DIR", "")
	t.Setenv("NVM_DIR", nvmRoot)
	path := bin + string(os.PathListSeparator) + "/usr/bin"
	if got := NodeEnvPath(path); got != path {
		t.Fatalf("expected no duplicate entry, got %q", got)
	}
}
