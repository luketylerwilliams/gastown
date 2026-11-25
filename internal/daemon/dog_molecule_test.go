package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseWispID(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		wantID string
	}{
		{
			name:   "standard wisp output",
			input:  "✓ Spawned wisp: gt-wisp-abc123 — Reap stale wisps",
			wantID: "gt-wisp-abc123",
		},
		{
			name:   "wisp ID with ANSI codes",
			input:  "\033[32m✓\033[0m Spawned wisp: \033[1mgt-wisp-xyz789\033[0m — Title",
			wantID: "gt-wisp-xyz789",
		},
		{
			name:   "empty output",
			input:  "",
			wantID: "",
		},
		{
			name:   "no wisp ID in output",
			input:  "Error: something went wrong",
			wantID: "",
		},
		{
			name:   "wisp ID at end of line",
			input:  "Created gt-wisp-def456",
			wantID: "gt-wisp-def456",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseWispID(tt.input)
			if got != tt.wantID {
				t.Errorf("parseWispID(%q) = %q, want %q", tt.input, got, tt.wantID)
			}
		})
	}
}

func TestStripANSI(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"no ANSI", "hello", "hello"},
		{"color code", "\033[32mgreen\033[0m", "green"},
		{"bold", "\033[1mbold\033[0m", "bold"},
		{"multiple codes", "\033[32m✓\033[0m \033[1mtext\033[0m", "✓ text"},
		{"empty", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripANSI(tt.input)
			if got != tt.want {
				t.Errorf("stripANSI(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseChildrenJSON(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantIDs []string
		wantErr bool
	}{
		{
			name:    "bare array",
			input:   `[{"id":"a","title":"Probe","status":"open"}]`,
			wantIDs: []string{"a"},
		},
		{
			name:    "map wrapper from bd show",
			input:   `{"hq-wisp-root":[{"id":"hq-wisp-a","title":"Probe","status":"open"},{"id":"hq-wisp-b","title":"Report","status":"open"}]}`,
			wantIDs: []string{"hq-wisp-a", "hq-wisp-b"},
		},
		{
			name:    "empty map wrapper",
			input:   `{"hq-wisp-root":[]}`,
			wantIDs: []string{},
		},
		{
			name:    "schema metadata with children",
			input:   `{"hq-wisp-root":[{"id":"hq-wisp-a","title":"Probe","status":"open"}],"schema_version":1}`,
			wantIDs: []string{"hq-wisp-a"},
		},
		{
			name:    "schema metadata with empty children",
			input:   `{"hq-wisp-root":[],"schema_version":1}`,
			wantIDs: []string{},
		},
		{
			name:    "multiple child arrays are deterministic",
			input:   `{"hq-wisp-b":[{"id":"b-step","title":"Report","status":"open"}],"schema_version":1,"hq-wisp-a":[{"id":"a-step","title":"Probe","status":"open"}]}`,
			wantIDs: []string{"a-step", "b-step"},
		},
		{
			name:    "schema key is metadata even if array-valued",
			input:   `{"schema_version":[{"id":"metadata","title":"Ignore","status":"open"}],"hq-wisp-root":[{"id":"hq-wisp-a","title":"Probe","status":"open"}]}`,
			wantIDs: []string{"hq-wisp-a"},
		},
		{
			name:    "empty array",
			input:   `[]`,
			wantIDs: []string{},
		},
		{
			name:    "empty input",
			input:   `   `,
			wantErr: true,
		},
		{
			name:    "malformed bare array",
			input:   `[`,
			wantErr: true,
		},
		{
			name:    "malformed object envelope",
			input:   `{"hq-wisp-root":[`,
			wantErr: true,
		},
		{
			name:    "invalid json",
			input:   `not json`,
			wantErr: true,
		},
		{
			name:    "malformed child array",
			input:   `{"hq-wisp-root":[{"id":1}],"schema_version":1}`,
			wantErr: true,
		},
		{
			name:    "non-array child payload",
			input:   `{"hq-wisp-root":1,"schema_version":1}`,
			wantErr: true,
		},
		{
			name:    "metadata only is not silent skip-all",
			input:   `{"schema_version":1}`,
			wantErr: true,
		},
		{
			name:    "empty object is not silent skip-all",
			input:   `{}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseChildrenJSON(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}

			gotIDs := make([]string, 0, len(got))
			for _, child := range got {
				gotIDs = append(gotIDs, child.ID)
			}
			if !reflect.DeepEqual(gotIDs, tt.wantIDs) {
				t.Errorf("got child IDs %v, want %v", gotIDs, tt.wantIDs)
			}
		})
	}
}

func TestOrderChildrenLeafFirst(t *testing.T) {
	t.Run("later-created children close first", func(t *testing.T) {
		in := []childInfo{
			{ID: "a", CreatedAt: "2026-11-25T10:00:00Z"},
			{ID: "b", CreatedAt: "2026-11-25T10:00:05Z"},
			{ID: "c", CreatedAt: "2026-11-25T10:00:02Z"},
		}
		got := orderChildrenLeafFirst(in)
		want := []string{"b", "c", "a"}
		if len(got) != len(want) {
			t.Fatalf("got %d children, want %d", len(got), len(want))
		}
		for i, id := range want {
			if got[i].ID != id {
				t.Errorf("position %d = %s, want %s (full: %v)", i, got[i].ID, id, orderIDs(got))
			}
		}
	})

	t.Run("input is not mutated", func(t *testing.T) {
		in := []childInfo{
			{ID: "a", CreatedAt: "2026-11-25T10:00:00Z"},
			{ID: "b", CreatedAt: "2026-11-25T10:00:05Z"},
		}
		_ = orderChildrenLeafFirst(in)
		if in[0].ID != "a" || in[1].ID != "b" {
			t.Errorf("input mutated: %v", orderIDs(in))
		}
	})

	t.Run("missing created_at keeps bd order (stable)", func(t *testing.T) {
		in := []childInfo{{ID: "a"}, {ID: "b"}, {ID: "c"}}
		got := orderChildrenLeafFirst(in)
		if got[0].ID != "a" || got[1].ID != "b" || got[2].ID != "c" {
			t.Errorf("expected bd order preserved, got %v", orderIDs(got))
		}
	})

	t.Run("empty input", func(t *testing.T) {
		if got := orderChildrenLeafFirst(nil); len(got) != 0 {
			t.Errorf("expected empty, got %v", orderIDs(got))
		}
	})
}

func orderIDs(children []childInfo) []string {
	ids := make([]string, 0, len(children))
	for _, c := range children {
		ids = append(ids, c.ID)
	}
	return ids
}

func TestIsForciblyCloseable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"blocked issue message",
			fmt.Errorf("exit status 1: cannot close blocked issue: hq-wisp-x is blocked by [hq-wisp-y] (use --force to override)"),
			true},
		{"open children message",
			fmt.Errorf("exit status 1: cannot close hq-wisp-r: 2 open child issue(s); close children first or use --force to override"),
			true},
		{"transient dolt error",
			fmt.Errorf("exit status 1: connection refused: dolt sql-server"),
			false},
		{"timeout error",
			fmt.Errorf("context deadline exceeded"),
			false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isForciblyCloseable(tt.err); got != tt.want {
				t.Errorf("isForciblyCloseable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// fakeBDScript emits a shell "bd" that records every call to logFile and
// emulates the hq-wa6h behaviors:
//   - close x      → deterministic blocked refusal, unless --force
//   - close t      → transient failure (Dolt unreachable), no --force escape
func fakeBDScript(t *testing.T, logFile string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "bd")
	src := fmt.Sprintf(`#!/bin/sh
id="$2"
shift 2
forced=0
for a in "$@"; do [ "$a" = "--force" ] && forced=1; done
echo "close $id forced=$forced" >> '%s'
case "$id" in
  x)
    [ "$forced" = "1" ] && exit 0
    echo "cannot close blocked issue: $id is blocked by [y] (use --force to override)" >&2
    exit 1 ;;
  t)
    echo "dolt sql-server: connection refused" >&2
    exit 1 ;;
esac
exit 0
`, logFile)
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatalf("writing fake bd: %v", err)
	}
	return script
}

func readLogLines(t *testing.T, logFile string) []string {
	t.Helper()
	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("reading bd log: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestCloseChildOrForce(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "bd.log")
	dm := &dogMol{
		rootID:  "root",
		stepIDs: map[string]string{},
		bdPath:  fakeBDScript(t, logFile),
	}

	t.Run("deterministic refusal escalates to force with no retry storm", func(t *testing.T) {
		forced, err := dm.closeChildOrForce("x")
		if err != nil {
			t.Fatalf("closeChildOrForce(x) = err %v, want nil", err)
		}
		if !forced {
			t.Error("expected forced=true for the blocked-then-forced close")
		}
		// The hq-wa6h defect: 3 wasted plain retries before any force. The
		// fixed path is exactly one plain attempt, then one forced attempt.
		lines := readLogLines(t, logFile)
		if len(lines) != 2 {
			t.Fatalf("expected exactly 2 bd calls (1 plain + 1 forced), got %d: %v", len(lines), lines)
		}
		if !strings.Contains(lines[0], "forced=0") {
			t.Errorf("first call should be the plain close, got %q", lines[0])
		}
		if !strings.Contains(lines[1], "forced=1") {
			t.Errorf("second call should be the forced close, got %q", lines[1])
		}
	})

	t.Run("plain success needs no force", func(t *testing.T) {
		if err := os.Remove(logFile); err != nil {
			t.Fatalf("resetting log: %v", err)
		}
		forced, err := dm.closeChildOrForce("ok")
		if err != nil {
			t.Fatalf("closeChildOrForce(ok) = err %v, want nil", err)
		}
		if forced {
			t.Error("expected forced=false for a clean close")
		}
		lines := readLogLines(t, logFile)
		if len(lines) != 1 {
			t.Fatalf("expected exactly 1 bd call, got %d: %v", len(lines), lines)
		}
	})

	t.Run("transient error keeps the 3-attempt retry loop, no force", func(t *testing.T) {
		if err := os.Remove(logFile); err != nil {
			t.Fatalf("resetting log: %v", err)
		}
		forced, err := dm.closeChildOrForce("t")
		if err == nil {
			t.Fatal("expected an error for the transient failure")
		}
		if forced {
			t.Error("transient errors must not be force-escalated")
		}
		lines := readLogLines(t, logFile)
		if len(lines) != dogCloseMaxAttempts {
			t.Fatalf("expected %d attempts (retry loop preserved), got %d", dogCloseMaxAttempts, len(lines))
		}
	})
}

func TestDogMolGracefulDegradation(t *testing.T) {
	// A dogMol with empty rootID should be a no-op for all operations.
	dm := &dogMol{
		rootID:  "",
		stepIDs: make(map[string]string),
	}

	// These should not panic or error — graceful degradation.
	dm.closeStep("scan")
	dm.failStep("scan", "test failure")
	dm.close()
}
