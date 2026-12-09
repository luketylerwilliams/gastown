package cmd

import (
	"strings"
	"testing"
)

// TestEnsureFormulaRequiredVars_PolecatFormulas regression-tests dkst-s15v:
// the direct-bond path dropped empty-valued rig command vars (loadRigCommandVars
// only emits non-empty values), so formulas outside the hard whitelist — and
// even whitelisted ones with empty commands — failed with "missing required
// variables". ensureFormulaRequiredVars must backfill all six command vars for
// every polecat work formula, including the monorepo/tdd variants.
func TestEnsureFormulaRequiredVars_PolecatFormulas(t *testing.T) {
	required := []string{"base_branch", "setup_command", "typecheck_command", "lint_command", "test_command", "build_command"}

	for _, formula := range []string{
		"mol-polecat-work",
		"polecat-work",
		"mol-polecat-work-monorepo",
		"mol-polecat-work-monorepo-tdd",
		"tdd-cycle",
	} {
		t.Run(formula, func(t *testing.T) {
			in := []string{"feature=Some work", "issue=dkst-s15v"}
			got := ensureFormulaRequiredVars(formula, in)

			seen := make(map[string]string, len(got))
			for _, v := range got {
				if eq := strings.Index(v, "="); eq > 0 {
					seen[v[:eq]] = v[eq+1:]
				}
			}
			for _, key := range required {
				if _, ok := seen[key]; !ok {
					t.Errorf("ensureFormulaRequiredVars(%q) dropped required var %q", formula, key)
				}
			}
			if seen["base_branch"] != "main" {
				t.Errorf("base_branch default = %q, want %q", seen["base_branch"], "main")
			}
			for _, key := range []string{"setup_command", "typecheck_command", "lint_command", "test_command", "build_command"} {
				if seen[key] != "" {
					t.Errorf("%s default = %q, want empty", key, seen[key])
				}
			}
			// Existing vars must be preserved, not duplicated.
			if seen["feature"] != "Some work" || seen["issue"] != "dkst-s15v" {
				t.Errorf("input vars not preserved: feature=%q issue=%q", seen["feature"], seen["issue"])
			}
		})
	}
}

// TestEnsureFormulaRequiredVars_EmptyTypecheckSupplied ensures an explicitly
// empty typecheck_command supplied by the caller is honoured, not overwritten.
func TestEnsureFormulaRequiredVars_EmptyTypecheckSupplied(t *testing.T) {
	got := ensureFormulaRequiredVars("mol-polecat-work-monorepo-tdd", []string{
		"feature=x", "issue=dkst-s15v", "typecheck_command=", "setup_command=",
	})
	count := 0
	for _, v := range got {
		if strings.HasPrefix(v, "typecheck_command=") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("typecheck_command appears %d times, want exactly 1 (got: %v)", count, got)
	}
}

// TestEnsureFormulaRequiredVars_OtherFormulasUntouched guards the whitelist:
// non-polecat formulas must not receive command-var backfill.
func TestEnsureFormulaRequiredVars_OtherFormulasUntouched(t *testing.T) {
	in := []string{"feature=x", "issue=dkst-1"}
	got := ensureFormulaRequiredVars("mol-dog-reaper", in)
	if len(got) != len(in) {
		t.Errorf("unrelated formula %q mutated: in=%v got=%v", "mol-dog-reaper", in, got)
	}
}
