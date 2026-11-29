package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPolicyRiskClassificationProtectedChangesAndRules(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	runFixtureGit(t, dir, "init", "--template=")
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"docs", "migrations"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, dir, "docs/guide.md", []byte("# Guide\n"))
	put(t, dir, "docs/criteria.md", []byte("# Criteria\n\nOriginal acceptance.\n"))
	put(t, dir, "migrations/001.sql", []byte("SELECT 1;\n"))

	cfg := fmt.Sprintf(`schema_version: 1
context_budget_bytes: 16384
stack_overrides: {}
checks:
  - id: doc-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "pass"]
    cwd: "."
    timeout_seconds: 10
  - id: arch-violation
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "fail"]
    cwd: "."
    timeout_seconds: 10
integrations: []
`, exe, exe)
	put(t, dir, ConfigPath, []byte(cfg))

	policies := `schema_version: 1
protected_paths:
  - docs/criteria.md
rules:
  - id: prose-style
    source: docs/guide.md
    enforcement: documented_only
    min_risk: low
  - id: basic-doc-check
    source: docs/guide.md
    enforcement: executable
    check_id: doc-check
    min_risk: low
  - id: strict-arch-rule
    source: docs/criteria.md
    enforcement: executable
    check_id: arch-violation
    min_risk: high
  - id: missing-tool-rule
    source: docs/criteria.md
    enforcement: executable
    check_id: nonexistent-check
    min_risk: high
`
	put(t, dir, PoliciesPath, []byte(policies))

	runFixtureGit(t, dir, "add", ".")
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")

	if _, _, err := w.StartTask("t-pol", "Test policies", "docs/criteria.md"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.SaveCheckpoint(nil); err != nil {
		t.Fatal(err)
	}

	// 1. Small documentation change -> low risk, only low-risk rules apply, no owner review!
	put(t, dir, "docs/guide.md", []byte("# Guide\n\nMinor typo fix.\n"))
	eval, err := w.EvaluatePolicy(nil, false)
	if !errors.Is(err, ErrAuthorizationRequired) || eval.ClassifiedRisk != "low" || eval.RequiresOwnerReview || len(eval.Plan) != 1 || eval.Plan[0].ID != "doc-check" {
		t.Fatalf("low-risk doc plan: %+v %v", eval, err)
	}
	eval, err = w.EvaluatePolicy(nil, true)
	if err != nil || eval.ClassifiedRisk != "low" || eval.EffectiveRisk != "low" || eval.RequiresOwnerReview || eval.EvidenceStatus != "current" {
		t.Fatalf("low-risk doc eval: %+v %v", eval, err)
	}
	// Verify documented_only vs executable labeling and that high-risk rules were skipped.
	if len(eval.Rules) != 4 || eval.Rules[0].Enforcement != "documented_only" || !eval.Rules[0].Applicable ||
		eval.Rules[1].Enforcement != "executable" || eval.Rules[1].Evidence == nil || eval.Rules[1].Evidence.Outcome != "passed" ||
		eval.Rules[2].Applicable {
		t.Fatalf("unexpected low-risk rule results: %+v", eval.Rules)
	}

	// 2. Edit protected acceptance criteria + migration -> high risk, stale prior evidence,
	//    owner review required (even if user overrides --risk low!), executable violation surfaced,
	//    and redacted unified diffs rendered for protected changes.
	put(t, dir, "docs/criteria.md", []byte("# Criteria\n\nWeakened acceptance.\nAPI_KEY=SYNTHETIC_DIFF_SECRET_99\n"))
	put(t, dir, "migrations/001.sql", []byte("DROP TABLE users;\n"))
	if err := os.MkdirAll(filepath.Join(dir, "docs", "contracts"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "docs/contracts/added.md", []byte("# New Contract\n"))

	low := "low"
	overrideEval, err := w.EvaluatePolicy(&low, true)
	if err != nil || overrideEval.ClassifiedRisk != "high" || overrideEval.EffectiveRisk != "low" || !overrideEval.RequiresOwnerReview || !overrideEval.CriteriaChanged || !slices.Contains(overrideEval.ProtectedChanges, "docs/criteria.md") || !slices.Contains(overrideEval.ProtectedChanges, "migrations/001.sql") || !slices.Contains(overrideEval.ProtectedChanges, "docs/contracts/added.md") {
		t.Fatalf("override on protected change: %+v %v", overrideEval, err)
	}
	if len(overrideEval.Diffs) != 3 {
		t.Fatalf("expected 3 protected diffs, got %+v", overrideEval.Diffs)
	}
	diffByPath := map[string]ProtectedDiff{}
	for _, d := range overrideEval.Diffs {
		diffByPath[d.Path] = d
	}
	if d := diffByPath["docs/criteria.md"]; d.BaseSource != "git_head" || !strings.Contains(d.Unified, "-Original acceptance.") || !strings.Contains(d.Unified, "+Weakened acceptance.") || !strings.Contains(d.Unified, "+[REDACTED]") || strings.Contains(d.Unified, "SYNTHETIC_DIFF_SECRET_99") {
		t.Fatalf("unexpected criteria diff: %+v", d)
	}
	if d := diffByPath["docs/contracts/added.md"]; d.BaseSource != "new_file" || !strings.Contains(d.Unified, "--- /dev/null") || !strings.Contains(d.Unified, "+# New Contract") {
		t.Fatalf("unexpected new protected file diff: %+v", d)
	}

	// Optional policy gating: even if docs/criteria.md were restored and doc-check passed,
	// FinishTask blocks if an applicable executable policy rule lacks passing evidence.
	put(t, dir, "docs/criteria.md", []byte("# Criteria\n\nOriginal acceptance.\n"))
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrConflict) {
		t.Fatalf("finish should block while applicable executable policy rule lacks passing evidence: %v", err)
	}
	put(t, dir, "docs/criteria.md", []byte("# Criteria\n\nWeakened acceptance.\n"))

	// Full high-risk evaluation catches deliberate violation (failed) and missing rule check (unavailable).
	highEval, err := w.EvaluatePolicy(nil, true)
	if !errors.Is(err, ErrPolicyViolation) || highEval.ClassifiedRisk != "high" || !highEval.RequiresOwnerReview || !highEval.CriteriaChanged {
		t.Fatalf("high-risk eval should detect violation: %+v %v", highEval, err)
	}
	if highEval.Rules[2].Evidence == nil || highEval.Rules[2].Evidence.Outcome != "failed" {
		t.Fatalf("expected failed executable rule: %+v", highEval.Rules[2])
	}
	if highEval.Rules[3].Evidence == nil || highEval.Rules[3].Evidence.Outcome != "unavailable" {
		t.Fatalf("expected unavailable missing rule tool: %+v", highEval.Rules[3])
	}

	// 3. Reject conflicting/duplicate policy rule IDs.
	badPolicies := `schema_version: 1
protected_paths: []
rules:
  - id: dup
    source: docs/guide.md
    enforcement: documented_only
    min_risk: low
  - id: dup
    source: docs/guide.md
    enforcement: documented_only
    min_risk: low
`
	if _, err := ParsePolicies([]byte(badPolicies)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate policy rule accepted: %v", err)
	}
}
