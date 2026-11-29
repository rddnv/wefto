package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func testPolicyCLI(t *testing.T, bin string) {
	execCmd := func(dir string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err == nil {
			return stdout.String(), stderr.String(), 0
		}
		var failure *exec.ExitError
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		return stdout.String(), stderr.String(), failure.ExitCode()
	}

	root := t.TempDir()
	if _, _, exit := execCmd(root, "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := fmt.Sprintf("schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks:\n  - id: ok\n    argv: [%q, \"--version\"]\n    cwd: \".\"\n    timeout_seconds: 10\nintegrations: []\n", bin)
	if err := os.WriteFile(filepath.Join(root, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	pol := "schema_version: 1\nprotected_paths: []\nrules:\n  - id: r1\n    source: spec.md\n    enforcement: documented_only\n    min_risk: low\n  - id: r2\n    source: spec.md\n    enforcement: executable\n    check_id: ok\n    min_risk: low\n"
	if err := os.WriteFile(filepath.Join(root, ".wefto", "policies.yaml"), []byte(pol), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-pol-cli", "--objective", "Policy CLI", "--acceptance", "spec.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	// Without --allow-run -> exit 4 with plan.
	stdout, stderr, exit := execCmd(root, "--json", "policy", "evaluate")
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"plan"`) {
		t.Fatalf("policy plan: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// With --allow-run -> exit 0.
	stdout, stderr, exit = execCmd(root, "--json", "policy", "evaluate", "--allow-run")
	if exit != 0 || stderr != "" {
		t.Fatalf("policy evaluate: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var resp struct {
		Command string
		OK      bool
		Data    workspace.PolicyEvaluation
	}
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil || !resp.OK || resp.Command != "policy evaluate" || len(resp.Data.Rules) != 2 {
		t.Fatalf("policy json mismatch: %s %v", stdout, err)
	}

	// Invalid risk flag -> exit 2.
	if _, _, exit := execCmd(root, "--json", "policy", "evaluate", "--risk", "extreme"); exit != 2 {
		t.Fatalf("invalid risk exit=%d, want 2", exit)
	}

	// Modifying acceptance file in non-Git workspace surfaces criteria_changed and acceptance_pin diff note.
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n\nChanged.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(root, "--json", "policy", "evaluate", "--allow-run")
	if exit != 0 || stderr != "" {
		t.Fatalf("policy evaluate after criteria change: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var changedResp struct {
		OK   bool
		Data workspace.PolicyEvaluation
	}
	if err := json.Unmarshal([]byte(stdout), &changedResp); err != nil || !changedResp.OK || !changedResp.Data.CriteriaChanged || len(changedResp.Data.Diffs) == 0 || changedResp.Data.Diffs[0].BaseSource != "acceptance_pin" {
		t.Fatalf("expected criteria diff note in JSON: %s %v", stdout, err)
	}
	plainOut, plainErr, exit := execCmd(root, "policy", "evaluate", "--allow-run")
	if exit != 0 || plainErr != "" || !strings.Contains(plainOut, "Diff spec.md (acceptance_pin):") {
		t.Fatalf("expected diff section in text output: exit=%d stdout=%q stderr=%q", exit, plainOut, plainErr)
	}
}
