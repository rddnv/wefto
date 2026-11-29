package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rddnv/wefto/internal/workspace"
)

func testContextExportCLI(t *testing.T, bin string) {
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
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n\nUnicode packet: 東京テスト.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("packet notes\nAPI_KEY=CLI_SYNTHETIC_SECRET_999\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-exp", "--objective", "Export packet", "--acceptance", "spec.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	// Plain and JSON exports match byte-for-byte, respect budget, and omit secrets.
	plainOut, plainErr, exit := execCmd(root, "context", "export", "--budget-bytes", "900")
	if exit != 0 || plainErr != "" || len(plainOut) > 900 || !utf8.ValidString(plainOut) || !strings.HasSuffix(plainOut, "\n") {
		t.Fatalf("plain export: exit=%d len=%d stderr=%q", exit, len(plainOut), plainErr)
	}
	jsonOut, jsonErr, exit := execCmd(root, "--json", "context", "export", "--budget-bytes", "900")
	if exit != 0 || jsonErr != "" {
		t.Fatalf("json export: exit=%d stdout=%q stderr=%q", exit, jsonOut, jsonErr)
	}
	var resp struct {
		Command string
		OK      bool
		Data    workspace.ContextExportResult
	}
	if err := json.Unmarshal([]byte(jsonOut), &resp); err != nil || !resp.OK || resp.Command != "context export" ||
		resp.Data.Text != plainOut || resp.Data.Bytes != len(plainOut) || resp.Data.BudgetBytes != 900 {
		t.Fatalf("json export mismatch: %s %v", jsonOut, err)
	}
	if strings.Contains(plainOut+jsonOut, "CLI_SYNTHETIC_SECRET_999") {
		t.Fatal("synthetic secret leaked in CLI export")
	}

	// Default export matches resume handoff identically.
	defaultJSON, _, exit := execCmd(root, "--json", "context", "export")
	if exit != 0 {
		t.Fatalf("default export exit=%d", exit)
	}
	var defResp struct{ Data workspace.ContextExportResult }
	if err := json.Unmarshal([]byte(defaultJSON), &defResp); err != nil {
		t.Fatal(err)
	}
	resumeJSON, _, exit := execCmd(root, "--json", "resume")
	if exit != 0 {
		t.Fatalf("resume exit=%d", exit)
	}
	var resResp struct{ Data workspace.ResumeResult }
	if err := json.Unmarshal([]byte(resumeJSON), &resResp); err != nil {
		t.Fatal(err)
	}
	if defResp.Data.Text != resResp.Data.Handoff {
		t.Fatal("context export and resume handoff diverged")
	}

	// Budget below minimum emits no partial packet and returns exit 2.
	smallOut, smallErr, exit := execCmd(root, "context", "export", "--budget-bytes", "20")
	if exit != 2 || smallOut != "" || smallErr == "" {
		t.Fatalf("small budget plain: exit=%d stdout=%q stderr=%q", exit, smallOut, smallErr)
	}
	smallJSON, _, exit := execCmd(root, "--json", "context", "export", "--budget-bytes", "20")
	if exit != 2 || !strings.Contains(smallJSON, `"code":"usage_error"`) || !strings.Contains(smallJSON, `"data":null`) {
		t.Fatalf("small budget json: exit=%d stdout=%q", exit, smallJSON)
	}
	if _, _, exit := execCmd(root, "--json", "context", "export", "--budget-bytes", "0"); exit != 2 {
		t.Fatalf("zero budget exit=%d, want 2", exit)
	}
}
