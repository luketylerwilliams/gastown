package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMaintainCommand_Registered(t *testing.T) {
	var found bool
	for _, cmd := range rootCmd.Commands() {
		if cmd.Name() == "maintain" {
			found = true

			if f := cmd.Flags().Lookup("force"); f == nil {
				t.Error("expected --force flag")
			}
			if f := cmd.Flags().Lookup("dry-run"); f == nil {
				t.Error("expected --dry-run flag")
			}
			if f := cmd.Flags().Lookup("threshold"); f == nil {
				t.Error("expected --threshold flag")
			} else if f.DefValue != "100" {
				t.Errorf("expected threshold default 100, got %s", f.DefValue)
			}

			if cmd.GroupID != GroupServices {
				t.Errorf("expected GroupServices, got %s", cmd.GroupID)
			}
			break
		}
	}
	if !found {
		t.Fatal("maintain command not registered on rootCmd")
	}
}

func TestMaintainThreshold(t *testing.T) {
	tests := []struct {
		commits   int
		threshold int
		flatten   bool
	}{
		{0, 100, false},
		{50, 100, false},
		{99, 100, false},
		{100, 100, true},
		{200, 100, true},
		{1000, 100, true},
		{5, 5, true},
		{4, 5, false},
	}
	for _, tt := range tests {
		flatten := tt.commits >= tt.threshold
		if flatten != tt.flatten {
			t.Errorf("commits=%d threshold=%d: got flatten=%v, want %v",
				tt.commits, tt.threshold, flatten, tt.flatten)
		}
	}
}

func TestMaintainDBInfo(t *testing.T) {
	// Verify the struct can hold expected values.
	info := maintainDBInfo{
		name:                "gastown",
		commitCount:         500,
		hasBackup:           true,
		hasFederationRemote: true,
	}
	if info.name != "gastown" {
		t.Errorf("expected name gastown, got %s", info.name)
	}
	if info.commitCount != 500 {
		t.Errorf("expected 500 commits, got %d", info.commitCount)
	}
	if !info.hasBackup {
		t.Error("expected hasBackup true")
	}
	if !info.hasFederationRemote {
		t.Error("expected hasFederationRemote true")
	}
}

func TestMaintainHasFederationRemote(t *testing.T) {
	cases := []struct {
		name    string
		config  string
		wantFed bool
	}{
		{
			name:    "sync block with remote (indented value)",
			config:  "prefix: dkst\nsync:\n    remote: \"git+http://host/luke/beads-dk.git\"\n",
			wantFed: true,
		},
		{
			name:    "no sync block",
			config:  "prefix: pcd\nexport.auto: \"false\"\nstorage.backend: dolt\n",
			wantFed: false,
		},
		{
			name:    "commented-out remote only",
			config:  "prefix: dkst\nsync:\n#    remote: \"http://host/x.git\"\n",
			wantFed: false,
		},
		{
			name:    "sync block empty then other key",
			config:  "sync:\n    attempts: 3\nother:\n    remote: \"http://host/y.git\"\n",
			wantFed: false,
		},
		{
			name:    "commented sync line not a section",
			config:  "# sync:\nprefix: x\n",
			wantFed: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			rig := "dkst"
			dir := filepath.Join(root, rig, ".beads")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tc.config), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := maintainHasFederationRemote(root, rig); got != tc.wantFed {
				t.Errorf("maintainHasFederationRemote()=%v want %v for:\n%s", got, tc.wantFed, tc.config)
			}
		})
	}
}

func TestMaintainHasFederationRemote_TownDBFallback(t *testing.T) {
	root := t.TempDir()

	// Town DB "hq" has no per-rig directory; its config lives at <root>/.beads/.
	if err := os.MkdirAll(filepath.Join(root, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".beads", "metadata.json"),
		[]byte(`{"backend":"dolt","database":"dolt","dolt_database":"hq"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".beads", "config.yaml"),
		[]byte("prefix: hq\nsync:\n    remote: \"git+http://host/luke/beads-hq.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := maintainHasFederationRemote(root, "hq"); !got {
		t.Error("maintainHasFederationRemote(hq)=false, want true (town DB fallback)")
	}
	// A non-town db with no config must still be non-federated.
	if got := maintainHasFederationRemote(root, "postiz_clone"); got {
		t.Error("maintainHasFederationRemote(postiz_clone)=true, want false")
	}
}

func TestMaintainConstants(t *testing.T) {
	if defaultMaintainThreshold != 100 {
		t.Errorf("expected default threshold 100, got %d", defaultMaintainThreshold)
	}
}
