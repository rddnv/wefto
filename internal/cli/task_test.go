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

func testTaskAndStatusCLI(t *testing.T, bin string) {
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

	// Status outside any workspace returns exit 3 workspace_error.
	outside := t.TempDir()
	stdout, stderr, exit := execCmd(outside, "--json", "status")
	if exit != 3 || stderr != "" || !strings.Contains(stdout, `"code":"workspace_error"`) {
		t.Fatalf("status outside workspace: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// T01: init in empty directory, then run status from a nested child directory.
	root := t.TempDir()
	if _, _, exit := execCmd(root, "--json", "init"); exit != 0 {
		t.Fatalf("init failed: %d", exit)
	}
	child := filepath.Join(root, "nested", "dir")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(child, "--json", "status")
	if exit != 0 || stderr != "" {
		t.Fatalf("status from child: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var statusResp struct {
		Command string
		OK      bool
		Data    workspace.StatusResult
	}
	if err := json.Unmarshal([]byte(stdout), &statusResp); err != nil || !statusResp.OK || statusResp.Command != "status" ||
		statusResp.Data.ActiveTask != nil || statusResp.Data.Revision != 1 || statusResp.Data.Drift != nil || statusResp.Data.EvidenceStatus != "absent" {
		t.Fatalf("status json: %s %v", stdout, err)
	}

	// Seed an acceptance document and input file.
	docsDir := filepath.Join(root, "docs")
	if err := os.MkdirAll(docsDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "plan.md"), []byte("# Plan\n\n## Acceptance\n\nPass.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.txt"), []byte("hello\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Missing acceptance returns exit 2; escaping path returns exit 4.
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t1", "--objective", "Build", "--acceptance", "docs/missing.md"); exit != 2 {
		t.Fatalf("missing acceptance exit=%d, want 2", exit)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t1", "--objective", "Build", "--acceptance", "../outside.md"); exit != 4 {
		t.Fatalf("escaping acceptance exit=%d, want 4", exit)
	}

	// Start -> advance -> idempotent replay -> incompatible replay -> block -> unblock -> finish.
	type taskResp struct {
		Command string
		OK      bool
		Data    struct {
			Task     workspace.Task `json:"task"`
			Revision int            `json:"revision"`
		}
		Error *failure
	}
	decodeTask := func(out string) taskResp {
		t.Helper()
		var r taskResp
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("decode task response: %v\n%s", err, out)
		}
		return r
	}

	stdout, stderr, exit = execCmd(child, "--json", "task", "start", "--id", "t1", "--objective", "Ship MVP", "--acceptance", "docs/plan.md#acceptance")
	if exit != 0 || stderr != "" {
		t.Fatalf("task start: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	tr := decodeTask(stdout)
	if !tr.OK || tr.Command != "task start" || tr.Data.Revision != 2 || tr.Data.Task.ID != "t1" {
		t.Fatalf("unexpected start resp: %+v", tr)
	}

	stdout, stderr, exit = execCmd(root, "--json", "task", "advance", "--step", "s1", "--next", "Write tests", "--batch", "18", "--ref", "app.txt")
	if exit != 0 || stderr != "" {
		t.Fatalf("task advance: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	tr = decodeTask(stdout)
	if !tr.OK || tr.Command != "task advance" || tr.Data.Revision != 3 || !slices.Equal(tr.Data.Task.Completed, []string{"s1"}) ||
		tr.Data.Task.Batch == nil || *tr.Data.Task.Batch != "18" || !slices.Contains(tr.Data.Task.References, "app.txt") {
		t.Fatalf("unexpected advance resp: %+v", tr)
	}

	// Idempotent replay keeps revision 3.
	stdout, _, exit = execCmd(root, "--json", "task", "advance", "--step", "s1", "--next", "Write tests", "--batch", "18", "--ref", "app.txt")
	if exit != 0 || decodeTask(stdout).Data.Revision != 3 {
		t.Fatalf("idempotent replay: exit=%d stdout=%q", exit, stdout)
	}
	// Incompatible replay returns exit 4.
	if _, _, exit := execCmd(root, "--json", "task", "advance", "--step", "s1", "--next", "Other"); exit != 4 {
		t.Fatalf("incompatible replay exit=%d, want 4", exit)
	}

	// Block and unblock.
	stdout, _, exit = execCmd(root, "--json", "task", "block", "--reason", "Waiting for spec")
	if exit != 0 || decodeTask(stdout).Data.Task.Status != "blocked" {
		t.Fatalf("task block: exit=%d stdout=%q", exit, stdout)
	}
	stdout, _, exit = execCmd(root, "--json", "task", "unblock", "--next", "Add evidence")
	if exit != 0 || decodeTask(stdout).Data.Task.Status != "in_progress" {
		t.Fatalf("task unblock: exit=%d stdout=%q", exit, stdout)
	}

	// Finish without evidence fails with exit 4.
	if _, _, exit := execCmd(root, "--json", "task", "finish"); exit != 4 {
		t.Fatalf("finish without evidence exit=%d, want 4", exit)
	}

	// Manually add attributable passing evidence via workspace API.
	w, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	appStamp, err := w.Inspect("app.txt")
	if err != nil {
		t.Fatal(err)
	}
	st, stateStamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	st.Tasks[0].Evidence = []workspace.Evidence{{
		ID:       "manual-unit",
		Command:  "go test ./...",
		Outcome:  "passed",
		TestedAt: "2026-11-29T19:35:00Z",
		Inputs:   []workspace.Input{{Path: "app.txt", SHA256: appStamp.SHA256()}},
		Summary:  "Verified app.txt.",
	}}
	st.Revision++
	if err := w.WriteState(stateStamp, st.Revision-1, st); err != nil {
		t.Fatal(err)
	}

	// Modifying acceptance criteria after task start blocks finish with exit 4.
	if err := os.WriteFile(filepath.Join(docsDir, "plan.md"), []byte("# Plan\n\n## Acceptance\n\nWeakened.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(root, "--json", "task", "finish")
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"code":"conflict"`) {
		t.Fatalf("modified acceptance finish: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	// Restore original acceptance criteria so finish succeeds.
	if err := os.WriteFile(filepath.Join(docsDir, "plan.md"), []byte("# Plan\n\n## Acceptance\n\nPass.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Finish now succeeds and status reflects complete + current evidence.
	stdout, stderr, exit = execCmd(root, "--json", "task", "finish")
	if exit != 0 || stderr != "" {
		t.Fatalf("task finish: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	tr = decodeTask(stdout)
	if !tr.OK || tr.Command != "task finish" || tr.Data.Task.Status != "complete" {
		t.Fatalf("unexpected finish resp: %+v", tr)
	}
	stdout, stderr, exit = execCmd(root, "status")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, "Active task: t1 (complete)") || !strings.Contains(stdout, "Evidence status: current") {
		t.Fatalf("plain status: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
}
