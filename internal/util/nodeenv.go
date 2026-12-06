package util

import (
	"os"
	"path/filepath"
	"strings"
)

// NodeEnvPath returns a PATH with a usable node/npm toolchain prepended.
//
// Gas Town runs setup/lint/test/build commands (setup_command, gate suites)
// from the daemon process, whose environment is the systemd user scope —
// it never sources ~/.bashrc, so nvm-managed node is missing from PATH and
// every node-rig dispatch dies with "npm: command not found" (dkst-snoz).
//
// Resolution order, first hit wins:
//  1. $GT_NODE_BIN_DIR, if it exists (operator override)
//  2. An `npm` binary already on PATH (node present — PATH returned unchanged)
//  3. nvm's current default version: $NVM_DIR (default ~/.nvm) versions/
//     node/<alias-dir>/bin, falling back to the newest installed v* dir
//
// When nothing resolves, PATH is returned unchanged.
func NodeEnvPath(path string) string {
	sep := string(os.PathListSeparator)

	if dir := os.Getenv("GT_NODE_BIN_DIR"); dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return prependToPath(dir, path, sep)
		}
	}

	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		if fi, err := os.Stat(filepath.Join(dir, "npm")); err == nil && !fi.IsDir() {
			return path
		}
	}

	if dir := nvmDefaultBinDir(); dir != "" {
		return prependToPath(dir, path, sep)
	}
	return path
}

// prependToPath adds dir to the front of path unless it is already there.
func prependToPath(dir, path, sep string) string {
	for _, p := range filepath.SplitList(path) {
		if p == dir {
			return path
		}
	}
	if path == "" {
		return dir
	}
	return dir + sep + path
}

// nvmDefaultBinDir locates the bin directory for nvm's default node version.
func nvmDefaultBinDir() string {
	nvmDir := os.Getenv("NVM_DIR")
	if nvmDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		nvmDir = filepath.Join(home, ".nvm")
	}

	versionsDir := filepath.Join(nvmDir, "versions", "node")
	if fi, err := os.Stat(versionsDir); err != nil || !fi.IsDir() {
		return ""
	}

	if bin, ok := resolveNvmAlias(nvmDir, "default"); ok {
		return bin
	}

	entries, err := os.ReadDir(versionsDir)
	if err != nil {
		return ""
	}
	var newest string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() && strings.HasPrefix(name, "v") {
			if newest == "" || versionGreater(name, newest) {
				newest = name
			}
		}
	}
	if newest != "" {
		return filepath.Join(versionsDir, newest, "bin")
	}
	return ""
}

// resolveNvmAlias follows an nvm alias (e.g. "default" → "lts/*" → "v22...")
// up to a bounded depth and returns the installed version's bin dir.
func resolveNvmAlias(nvmDir, alias string) (string, bool) {
	for depth := 0; depth < 4; depth++ {
		data, err := os.ReadFile(filepath.Join(nvmDir, "alias", alias))
		if err != nil {
			return "", false
		}
		target := strings.TrimSpace(string(data))
		if target == "" {
			return "", false
		}
		// A concrete installed version ends the chain.
		if strings.HasPrefix(target, "v") {
			versionsDir := filepath.Join(nvmDir, "versions", "node")
			if fi, err := os.Stat(filepath.Join(versionsDir, target)); err == nil && fi.IsDir() {
				return filepath.Join(versionsDir, target, "bin"), true
			}
			return "", false
		}
		// Otherwise the value is another alias name (e.g. "lts/*").
		if _, err := os.Stat(filepath.Join(nvmDir, "alias", target)); err != nil {
			return "", false
		}
		alias = target
	}
	return "", false
}

// versionGreater compares two "vX.Y.Z" directory names by numeric segments.
// Lexicographic comparison is wrong for multi-digit parts ("v9" > "v10").
func versionGreater(a, b string) bool {
	as := strings.Split(strings.TrimPrefix(a, "v"), ".")
	bs := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var an, bn int
		if i < len(as) {
			an = atoiPrefix(as[i])
		}
		if i < len(bs) {
			bn = atoiPrefix(bs[i])
		}
		if an != bn {
			return an > bn
		}
	}
	return false
}

func atoiPrefix(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	return n
}
