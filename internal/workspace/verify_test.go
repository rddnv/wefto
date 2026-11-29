package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestVerifyHelperProcess acts as a cross-platform test executable for verify tests.
func TestVerifyHelperProcess(t *testing.T) {
	args := os.Args
	idx := slices.Index(args, "verify-helper")
	if idx < 0 || idx+1 >= len(args) {
		return
	}
	mode := args[idx+1]
	switch mode {
	case "pass":
		fmt.Printf("PASSED env=%q args=%q\n", os.Getenv("SYNTHETIC_INHERITED_SECRET"), args[idx+2:])
		os.Exit(0)
	case "fail":
		fmt.Fprintln(os.Stderr, "synthetic failure")
		os.Exit(7)
	case "timeout":
		time.Sleep(3 * time.Second)
		os.Exit(0)
	case "mutate":
		if idx+2 < len(args) {
			_ = os.WriteFile(args[idx+2], []byte("mutated during run\n"), 0600)
		}
		fmt.Println("mutated")
		os.Exit(0)
	case "hostile":
		fmt.Println("API_KEY=SYNTHETIC_CHECK_SECRET_42")
		fmt.Println(strings.Repeat("A", 20000))
		os.Exit(0)
	}
}

func TestDoctorDiagnostics(t *testing.T) {
	// 1. Missing workspace -> exit/error ErrNotFound + finding.
	empty := t.TempDir()
	res, err := Diagnose(empty, true)
	if !errors.Is(err, ErrNotFound) || len(res.Findings) == 0 || res.Findings[0].Severity != "error" {
		t.Fatalf("diagnose missing workspace: %+v %v", res, err)
	}

	// 2. Healthy initialized workspace -> no error, info + warning for missing Git.
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	res, err = w.Doctor()
	if err != nil {
		t.Fatalf("healthy doctor failed: %+v %v", res, err)
	}
	if !slices.ContainsFunc(res.Findings, func(f DoctorFinding) bool { return f.ID == "schemas" && f.Severity == "info" }) ||
		!slices.ContainsFunc(res.Findings, func(f DoctorFinding) bool { return f.ID == "git-availability" && f.Severity == "warning" }) {
		t.Fatalf("unexpected healthy findings: %+v", res.Findings)
	}

	// 3. Corrupt config -> ErrInvalid (exit 3) with schema-config error finding.
	origConfig, err := w.ReadFile(ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, ConfigPath, []byte("schema_version: 99\n"))
	res, err = w.Doctor()
	if !errors.Is(err, ErrInvalid) || !slices.ContainsFunc(res.Findings, func(f DoctorFinding) bool { return f.ID == "schema-config" && f.Severity == "error" }) {
		t.Fatalf("corrupt config doctor: %+v %v", res, err)
	}
	put(t, dir, ConfigPath, origConfig)

	// 4. Interrupted transaction -> ErrRecovery (exit 4) with interrupted-transaction finding.
	if err := os.Mkdir(filepath.Join(dir, transactionDir), 0700); err != nil {
		t.Fatal(err)
	}
	res, err = w.Doctor()
	if !errors.Is(err, ErrRecovery) || !slices.ContainsFunc(res.Findings, func(f DoctorFinding) bool { return f.ID == "interrupted-transaction" && f.Severity == "error" }) {
		t.Fatalf("interrupted tx doctor: %+v %v", res, err)
	}
}

func TestVerifyPlanExecutionOutcomesFreshnessAndSecurity(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "spec.md", []byte("# Spec\n"))
	put(t, dir, "target.txt", []byte("original\n"))

	// Empty check suite -> ErrVerificationIncomplete (exit 5).
	if _, err := w.Verify(nil, false); !errors.Is(err, ErrVerificationIncomplete) {
		t.Fatalf("empty checks should return ErrVerificationIncomplete, got %v", err)
	}

	// Configure checks covering pass, fail, missing, timeout, mutate, hostile output, and punctuation arg.
	mutateTarget := filepath.Join(dir, "target.txt")
	yamlCfg := fmt.Sprintf(`schema_version: 1
context_budget_bytes: 16384
stack_overrides: {}
checks:
  - id: pass-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "pass", "literal; echo NO_SHELL"]
    cwd: "."
    timeout_seconds: 10
  - id: fail-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "fail"]
    cwd: "."
    timeout_seconds: 10
  - id: missing-check
    argv: ["definitely-missing-wefto-tool-xyz"]
    cwd: "."
    timeout_seconds: 5
  - id: timeout-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "timeout"]
    cwd: "."
    timeout_seconds: 1
  - id: mutate-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "mutate", %q]
    cwd: "."
    timeout_seconds: 10
  - id: hostile-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "hostile"]
    cwd: "."
    timeout_seconds: 10
integrations: []
`, exe, exe, exe, exe, mutateTarget, exe)
	put(t, dir, ConfigPath, []byte(yamlCfg))

	// Unknown check ID -> ErrArgument (exit 2).
	if _, err := w.Verify([]string{"no-such-check"}, false); !errors.Is(err, ErrArgument) {
		t.Fatalf("unknown check ID: got %v", err)
	}

	// Without --allow-run -> ErrAuthorizationRequired (exit 4) with resolved plan.
	planRes, err := w.Verify([]string{"pass-check", "missing-check"}, false)
	if !errors.Is(err, ErrAuthorizationRequired) || len(planRes.Plan) != 2 || planRes.Plan[0].ResolvedExecutable == "" || planRes.Plan[1].ResolvedExecutable != "" {
		t.Fatalf("plan without allow-run: %+v %v", planRes, err)
	}

	// Running with --allow-run without an active task -> ErrConflict (exit 4).
	if _, err := w.Verify([]string{"pass-check"}, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("verify without active task: got %v", err)
	}

	// Start active task and set an inherited secret env var to prove stripping.
	if _, _, err := w.StartTask("t-ver", "Verify checks", "spec.md"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYNTHETIC_INHERITED_SECRET", "DO_NOT_LEAK_ME")

	// 1. Passing check with punctuation arg + stripped env -> exit 0, current freshness!
	res, err := w.Verify([]string{"pass-check"}, true)
	if err != nil || len(res.Checks) != 1 || res.Checks[0].Outcome != "passed" || res.EvidenceStatus != "current" {
		t.Fatalf("passing check: %+v %v", res, err)
	}
	if strings.Contains(res.Checks[0].Summary, "DO_NOT_LEAK_ME") {
		t.Fatalf("inherited secret leaked into check subprocess: %s", res.Checks[0].Summary)
	}
	if !strings.Contains(res.Checks[0].Summary, "literal; echo NO_SHELL") {
		t.Fatalf("punctuation argument was not preserved literally: %s", res.Checks[0].Summary)
	}

	// 2. Modify an input after passing run -> status reports stale!
	put(t, dir, "target.txt", []byte("edited after check\n"))
	st, err := w.Status()
	if err != nil || st.EvidenceStatus != "stale" {
		t.Fatalf("expected stale after input edit, got %+v %v", st, err)
	}

	// 3. Hostile output check -> bounded & secret redacted.
	res, err = w.Verify([]string{"hostile-check"}, true)
	if err != nil && !errors.Is(err, ErrVerificationIncomplete) {
		t.Fatalf("hostile check unexpected error: %v", err)
	}
	if len(res.Checks) != 1 || res.Checks[0].Outcome != "passed" || strings.Contains(res.Checks[0].Summary, "SYNTHETIC_CHECK_SECRET_42") || len(res.Checks[0].Summary) > 512 {
		t.Fatalf("hostile output not sanitized/bounded: %+v", res.Checks)
	}

	// 4. Failed, unavailable, and timed_out checks -> all distinguishable, exit 5 (ErrVerificationIncomplete).
	res, err = w.Verify([]string{"fail-check", "missing-check", "timeout-check"}, true)
	if !errors.Is(err, ErrVerificationIncomplete) || len(res.Checks) != 3 {
		t.Fatalf("incomplete checks: %+v %v", res, err)
	}
	if res.Checks[0].Outcome != "failed" || res.Checks[1].Outcome != "unavailable" || res.Checks[2].Outcome != "timed_out" {
		t.Fatalf("unexpected outcomes: %+v", res.Checks)
	}

	// 5. Dirty-tree edit during check run -> recorded as stale & returns ErrVerificationIncomplete!
	res, err = w.Verify([]string{"mutate-check"}, true)
	if !errors.Is(err, ErrVerificationIncomplete) || res.EvidenceStatus != "stale" {
		t.Fatalf("dirty-tree edit during run not marked stale: %+v %v", res, err)
	}

	// 6. Skipped outcome distinguishes from current passing evidence.
	skippedTask := &Task{Evidence: []Evidence{{ID: "skip-1", Command: "x", Outcome: "skipped", TestedAt: "2026-11-29T20:00:00Z", Inputs: []Input{}, Summary: "skipped"}}}
	if got := w.EvidenceStatus(skippedTask); got != "unknown" {
		t.Fatalf("skipped evidence status=%q, want unknown", got)
	}
}

func TestVerifyFreshnessMembershipIndexAndSkip(t *testing.T) {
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
	put(t, dir, ".gitignore", []byte("ignored/\n*.tmp\n"))
	put(t, dir, "spec.md", []byte("# Spec\n"))
	put(t, dir, "app.txt", []byte("v1\n"))

	yamlCfg := fmt.Sprintf(`schema_version: 1
context_budget_bytes: 16384
stack_overrides: {}
checks:
  - id: pass-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "pass"]
    cwd: "."
    timeout_seconds: 10
  - id: other-check
    argv: [%q, "-test.run=^TestVerifyHelperProcess$", "--", "verify-helper", "fail"]
    cwd: "."
    timeout_seconds: 10
integrations: []
`, exe, exe)
	put(t, dir, ConfigPath, []byte(yamlCfg))
	runFixtureGit(t, dir, "add", ".")
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")

	if _, _, err := w.StartTask("t-fresh", "Freshness checks", "spec.md"); err != nil {
		t.Fatal(err)
	}

	// Passing check captures input_set_sha256 and index_sha256.
	res, err := w.Verify([]string{"pass-check"}, true)
	if err != nil || res.EvidenceStatus != "current" || len(res.Checks) != 1 || res.Checks[0].InputSetSHA256 == nil || res.Checks[0].IndexSHA256 == nil {
		t.Fatalf("initial pass: %+v %v", res, err)
	}

	// Ignored and sensitive files must NOT trigger false staleness.
	if err := os.MkdirAll(filepath.Join(dir, "ignored"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "ignored/cache.txt", []byte("ignored\n"))
	put(t, dir, ".env", []byte("SECRET=1\n"))
	if st, err := w.Status(); err != nil || st.EvidenceStatus != "current" {
		t.Fatalf("ignored/sensitive file caused false staleness: %+v %v", st, err)
	}

	// Adding a new eligible file flips evidence_status to stale!
	put(t, dir, "new_source.go", []byte("package main\n"))
	if st, err := w.Status(); err != nil || st.EvidenceStatus != "stale" {
		t.Fatalf("new eligible file did not trigger staleness: %+v %v", st, err)
	}
	if err := os.Remove(filepath.Join(dir, "new_source.go")); err != nil {
		t.Fatal(err)
	}
	if st, err := w.Status(); err != nil || st.EvidenceStatus != "current" {
		t.Fatalf("removing added file should restore current status: %+v %v", st, err)
	}

	// Git index-only edit (stage v2, restore worktree to v1) flips evidence_status to stale!
	put(t, dir, "app.txt", []byte("v2 staged only\n"))
	runFixtureGit(t, dir, "add", "app.txt")
	put(t, dir, "app.txt", []byte("v1\n"))
	if st, err := w.Status(); err != nil || st.EvidenceStatus != "stale" {
		t.Fatalf("Git index-only edit did not trigger staleness: %+v %v", st, err)
	}
	runFixtureGit(t, dir, "add", "app.txt")
	if st, err := w.Status(); err != nil || st.EvidenceStatus != "current" {
		t.Fatalf("restoring index should restore current status: %+v %v", st, err)
	}

	// Explicit --skip recording persists "skipped" without running process and returns ErrVerificationIncomplete.
	if _, err := w.VerifyWithOptions([]string{"pass-check"}, []string{"pass-check"}, true); !errors.Is(err, ErrArgument) {
		t.Fatalf("overlapping select and skip should return ErrArgument, got %v", err)
	}
	skipRes, err := w.VerifyWithOptions(nil, []string{"other-check"}, false)
	if !errors.Is(err, ErrVerificationIncomplete) || len(skipRes.Checks) != 1 || skipRes.Checks[0].Outcome != "skipped" || skipRes.EvidenceStatus != "unknown" {
		t.Fatalf("explicit skip recording: %+v %v", skipRes, err)
	}
}
