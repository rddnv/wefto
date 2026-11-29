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

	"wefto/internal/workspace"
)

func testVerifyAndDoctorCLI(t *testing.T, bin string) {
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
	// Doctor outside workspace -> exit 3 with findings.
	stdout, stderr, exit := execCmd(root, "--json", "doctor")
	if exit != 3 || stderr != "" || !strings.Contains(stdout, `"findings"`) || !strings.Contains(stdout, `"code":"workspace_error"`) {
		t.Fatalf("doctor outside workspace: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	if _, _, exit := execCmd(root, "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-cli-ver", "--objective", "Verify via CLI", "--acceptance", "spec.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	// Doctor on healthy workspace -> exit 0.
	stdout, stderr, exit = execCmd(root, "--json", "doctor")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"schemas"`) {
		t.Fatalf("doctor healthy: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Verify with empty checks -> exit 5 verification_incomplete.
	stdout, stderr, exit = execCmd(root, "--json", "verify")
	if exit != 5 || stderr != "" || !strings.Contains(stdout, `"code":"verification_incomplete"`) {
		t.Fatalf("empty verify: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Configure cross-platform checks using the built wefto binary itself.
	cfg := fmt.Sprintf(`schema_version: 1
context_budget_bytes: 16384
stack_overrides: {}
checks:
  - id: version-ok
    argv: [%q, "--version"]
    cwd: "."
    timeout_seconds: 10
  - id: bad-flag
    argv: [%q, "--unknown"]
    cwd: "."
    timeout_seconds: 10
integrations: []
`, bin, bin)
	if err := os.WriteFile(filepath.Join(root, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}

	// Unknown check ID -> exit 2.
	if _, _, exit := execCmd(root, "--json", "verify", "--check", "missing-id"); exit != 2 {
		t.Fatalf("unknown check exit=%d, want 2", exit)
	}

	// Without --allow-run -> exit 4 with data.plan populated.
	stdout, stderr, exit = execCmd(root, "--json", "verify", "--check", "version-ok")
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"plan"`) || !strings.Contains(stdout, `"version-ok"`) {
		t.Fatalf("verify plan: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// With --allow-run on passing check -> exit 0, evidence_status current, task finish succeeds!
	stdout, stderr, exit = execCmd(root, "--json", "verify", "--check", "version-ok", "--allow-run")
	if exit != 0 || stderr != "" {
		t.Fatalf("verify pass: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var vr struct {
		Command string
		OK      bool
		Data    workspace.VerifyResult
	}
	if err := json.Unmarshal([]byte(stdout), &vr); err != nil || !vr.OK || vr.Command != "verify" || vr.Data.EvidenceStatus != "current" || len(vr.Data.Checks) != 1 {
		t.Fatalf("verify json mismatch: %s %v", stdout, err)
	}

	// Failing check -> exit 5 verification_incomplete with partial check outcomes returned!
	stdout, stderr, exit = execCmd(root, "--json", "verify", "--check", "bad-flag", "--allow-run")
	if exit != 5 || stderr != "" || !strings.Contains(stdout, `"outcome":"failed"`) || !strings.Contains(stdout, `"code":"verification_incomplete"`) {
		t.Fatalf("verify fail: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
}
