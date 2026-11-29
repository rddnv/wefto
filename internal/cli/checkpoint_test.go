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

func testCheckpointAndResumeCLI(t *testing.T, bin string) {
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

	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	root := t.TempDir()
	git(root, "init", "--template=")
	workFile := filepath.Join(root, "work.txt")
	if err := os.WriteFile(workFile, []byte("initial\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(root, "add", "work.txt")
	git(root, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	baseHead := git(root, "rev-parse", "HEAD")

	if _, _, exit := execCmd(root, "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}

	// Checkpoint without active task returns exit 4 conflict.
	if _, _, exit := execCmd(root, "--json", "checkpoint"); exit != 4 {
		t.Fatalf("checkpoint without task exit=%d, want 4", exit)
	}
	// Blank --next returns exit 2 usage_error.
	if _, _, exit := execCmd(root, "--json", "checkpoint", "--next", "   "); exit != 2 {
		t.Fatalf("blank next exit=%d, want 2", exit)
	}

	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-cp", "--objective", "Test recovery", "--acceptance", "README.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	// Save checkpoint with updated next action.
	stdout, stderr, exit := execCmd(root, "--json", "checkpoint", "--next", "Review work.txt changes")
	if exit != 0 || stderr != "" {
		t.Fatalf("checkpoint: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var cpResp struct {
		Command string
		OK      bool
		Data    struct {
			Checkpoint workspace.Checkpoint `json:"checkpoint"`
			Revision   int                  `json:"revision"`
		}
	}
	if err := json.Unmarshal([]byte(stdout), &cpResp); err != nil || !cpResp.OK || cpResp.Command != "checkpoint" ||
		cpResp.Data.Checkpoint.TaskID != "t-cp" || cpResp.Data.Revision != 3 {
		t.Fatalf("checkpoint json: %s %v", stdout, err)
	}
	// Checkpoint must create no Git commit.
	if gotHead := git(root, "rev-parse", "HEAD"); gotHead != baseHead {
		t.Fatalf("checkpoint changed HEAD from %s to %s", baseHead, gotHead)
	}

	// Status reports empty non-null drift array right after checkpoint.
	stdout, stderr, exit = execCmd(root, "--json", "status")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"drift":[]`) {
		t.Fatalf("status after checkpoint: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// Edit working file and record exact Git index, HEAD, and working bytes before resume.
	edited := []byte("uncommitted edit\n")
	if err := os.WriteFile(workFile, edited, 0600); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, ".git", "index")
	headPath := filepath.Join(root, ".git", "HEAD")
	statePath := filepath.Join(root, ".wefto", "state.json")
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	headBefore, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	stateBefore, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}

	// Resume from a fresh process (JSON and plain text).
	stdout, stderr, exit = execCmd(root, "--json", "resume")
	if exit != 0 || stderr != "" {
		t.Fatalf("resume json: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var resResp struct {
		Command string
		OK      bool
		Data    workspace.ResumeResult
	}
	if err := json.Unmarshal([]byte(stdout), &resResp); err != nil || !resResp.OK || resResp.Command != "resume" ||
		resResp.Data.Task == nil || resResp.Data.Task.NextAction != "Review work.txt changes" ||
		resResp.Data.Comparison.Status != "changed" || !slices.Contains(resResp.Data.Comparison.Paths, "work.txt") {
		t.Fatalf("resume json mismatch: %s %v", stdout, err)
	}

	plainOut, plainErr, exit := execCmd(root, "resume")
	if exit != 0 || plainErr != "" || !strings.Contains(plainOut, "Review work.txt changes") || !strings.Contains(plainOut, "work.txt") {
		t.Fatalf("resume plain: exit=%d stdout=%q stderr=%q", exit, plainOut, plainErr)
	}

	// Verify resume modified zero bytes in index, HEAD, state, or working file.
	for name, check := range map[string]struct {
		path   string
		before []byte
	}{
		"index":    {indexPath, indexBefore},
		"HEAD":     {headPath, headBefore},
		"state":    {statePath, stateBefore},
		"work.txt": {workFile, edited},
	} {
		after, err := os.ReadFile(check.path)
		if err != nil || !bytes.Equal(after, check.before) {
			t.Fatalf("resume mutated %s: err=%v", name, err)
		}
	}
}
