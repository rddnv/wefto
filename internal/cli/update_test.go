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

	"github.com/rddnv/wefto/internal/workspace"
)

func testUpdateCLI(t *testing.T, bin string) {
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

	// Current workspace returns empty changes and exit 0.
	stdout, stderr, exit := execCmd(root, "--json", "update")
	if exit != 0 || stderr != "" {
		t.Fatalf("current update: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var resp struct {
		Command string
		OK      bool
		Data    workspace.UpdateResult
	}
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil || !resp.OK || resp.Command != "update" || len(resp.Data.Changes) != 0 || resp.Data.Applied {
		t.Fatalf("current update json: %s %v", stdout, err)
	}

	// Local edit to managed AGENTS.md returns exit 4 conflict and preserves file.
	custom := []byte("# User edited AGENTS\n")
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), custom, 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(root, "--json", "update", "--apply")
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"AGENTS.md"`) || !strings.Contains(stdout, `"code":"conflict"`) {
		t.Fatalf("conflict update: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	got, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil || !bytes.Equal(got, custom) {
		t.Fatalf("user edit overwritten: %q %v", got, err)
	}
}
