package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func testCompatCLI(t *testing.T, bin string) {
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

	// 1. Default init stays strictly 6 files; init --dry-run --compat previews pointers without writes.
	dryRoot := t.TempDir()
	stdout, stderr, exit := execCmd(dryRoot, "--json", "init", "--dry-run", "--compat", "claude")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"CLAUDE.md"`) {
		t.Fatalf("init --dry-run --compat: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(dryRoot, "CLAUDE.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run init --compat created CLAUDE.md")
	}

	// Unknown tool on init --compat or compat sync -> exit 2.
	if _, _, exit := execCmd(dryRoot, "--json", "init", "--compat", "bogus"); exit != 2 {
		t.Fatalf("unknown init --compat exit=%d, want 2", exit)
	}
	if _, _, exit := execCmd(dryRoot, "--json", "compat", "sync", "--tool", "bogus"); exit != 2 {
		t.Fatalf("unknown compat sync --tool exit=%d, want 2", exit)
	}

	// 2. Real init --compat claude + compat sync --tool copilot --tool cursor.
	root := t.TempDir()
	stdout, stderr, exit = execCmd(root, "--json", "init", "--compat", "claude")
	if exit != 0 || stderr != "" {
		t.Fatalf("init --compat claude: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var initResp struct {
		OK   bool
		Data workspace.InitResult
	}
	if err := json.Unmarshal([]byte(stdout), &initResp); err != nil || !initResp.OK || !slices.Contains(initResp.Data.Created, "CLAUDE.md") {
		t.Fatalf("init --compat json: %s %v", stdout, err)
	}

	stdout, stderr, exit = execCmd(root, "--json", "compat", "sync", "--tool", "copilot", "--tool", "cursor")
	if exit != 0 || stderr != "" {
		t.Fatalf("compat sync: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var compatResp struct {
		Command string
		OK      bool
		Data    workspace.CompatResult
	}
	if err := json.Unmarshal([]byte(stdout), &compatResp); err != nil || !compatResp.OK || compatResp.Command != "compat sync" ||
		!slices.Equal(compatResp.Data.Created, []string{".cursor/rules/wefto.mdc", ".github/copilot-instructions.md"}) {
		t.Fatalf("compat sync json: %s %v", stdout, err)
	}

	// Idempotent replay preserves existing pointers without modifying them.
	stdout, stderr, exit = execCmd(root, "--json", "compat", "sync", "--tool", "claude", "--tool", "copilot")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"preserved":[".github/copilot-instructions.md","CLAUDE.md"]`) {
		t.Fatalf("compat sync replay: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Doctor succeeds cleanly with managed compatibility pointers present.
	if _, _, exit := execCmd(root, "--json", "doctor"); exit != 0 {
		t.Fatalf("doctor after compat sync exit=%d, want 0", exit)
	}
}
