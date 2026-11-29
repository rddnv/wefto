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

	"github.com/rddnv/wefto/internal/parallel"
)

func testParallelCLI(t *testing.T, bin string) {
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

	// 1. Non-Git workspace uses directory_copy mode end-to-end.
	nonGit := t.TempDir()
	if _, _, exit := execCmd(nonGit, "--json", "init"); exit != 0 {
		t.Fatalf("non-git init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(nonGit, "mod.txt"), []byte("v1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	nonGitWorker := filepath.Join(t.TempDir(), "ng-w1")
	stdout, stderr, exit := execCmd(nonGit, "--json", "parallel", "assign", "--worker", "w1", "--task", "t1", "--own", "mod.txt", "--dir", nonGitWorker)
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"isolation_mode":"directory_copy"`) {
		t.Fatalf("non-git parallel assign: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	if _, _, exit := execCmd(nonGit, "--json", "parallel", "cancel", "--worker", "w1"); exit != 0 {
		t.Fatalf("non-git parallel cancel exit=%d", exit)
	}

	// 2. Git workspace uses inert detached git_worktree mode end-to-end.
	gitRoot := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = gitRoot
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "--template=")
	if _, _, exit := execCmd(gitRoot, "--json", "init"); exit != 0 {
		t.Fatalf("git init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(gitRoot, "a.txt"), []byte("base-a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitRoot, "b.txt"), []byte("base-b\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")

	w1Dir := filepath.Join(t.TempDir(), "cli-wt1")
	stdout, stderr, exit = execCmd(gitRoot, "--json", "parallel", "assign", "--worker", "wt1", "--task", "t-a", "--own", "a.txt", "--dir", w1Dir)
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"isolation_mode":"git_worktree"`) {
		t.Fatalf("git parallel assign: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	// Overlapping path refused with exit 4.
	if _, _, exit := execCmd(gitRoot, "--json", "parallel", "assign", "--worker", "wt2", "--task", "t-b", "--own", "a.txt"); exit != 4 {
		t.Fatalf("overlapping parallel assign exit=%d, want 4", exit)
	}

	// Parallel list shows wt1.
	stdout, stderr, exit = execCmd(gitRoot, "--json", "parallel", "list")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"wt1"`) {
		t.Fatalf("parallel list: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Clean edit -> reconcile exit 0.
	if err := os.WriteFile(filepath.Join(w1Dir, "a.txt"), []byte("wt1-a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(gitRoot, "--json", "parallel", "reconcile", "--worker", "wt1")
	if exit != 0 || stderr != "" {
		t.Fatalf("clean parallel reconcile: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var recResp struct {
		OK   bool
		Data parallel.Reconciliation
	}
	if err := json.Unmarshal([]byte(stdout), &recResp); err != nil || !recResp.OK || len(recResp.Data.Accepted) != 1 || len(recResp.Data.Conflicts) != 0 {
		t.Fatalf("clean reconcile json: %s %v", stdout, err)
	}

	// Overlapping parent edit on a.txt -> reconcile returns exit 4 conflict and preserves parent bytes!
	parentDirty := []byte("parent-dirty-a\n")
	if err := os.WriteFile(filepath.Join(gitRoot, "a.txt"), parentDirty, 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(gitRoot, "--json", "parallel", "reconcile", "--worker", "wt1")
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"code":"conflict"`) {
		t.Fatalf("overlapping reconcile: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Cancel preserves dirty parent file and cleans up wt1.
	stdout, stderr, exit = execCmd(gitRoot, "--json", "parallel", "cancel", "--worker", "wt1")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"cancelled":true`) {
		t.Fatalf("parallel cancel: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	gotParent, err := os.ReadFile(filepath.Join(gitRoot, "a.txt"))
	if err != nil || !bytes.Equal(gotParent, parentDirty) {
		t.Fatalf("dirty parent edit lost on cancel: %q %v", gotParent, err)
	}
}
