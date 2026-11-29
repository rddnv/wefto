package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

// TestOfflineMVPAcceptance exercises the complete Batch 08 offline MVP journey
// (T01-T08, T10, T12, T13) through the compiled wefto binary with no network.
func TestOfflineMVPAcceptance(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "wefto")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/wefto")
	build.Dir = repoRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build wefto: %v\n%s", err, out)
	}

	execBin := func(dir string, extraEnv []string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if extraEnv != nil {
			cmd.Env = extraEnv
		}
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

	t.Run("08.a fresh unicode non-git full journey", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "fresh mvp テスト")
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if _, _, exit := execBin(root, nil, "--json", "init", "--dry-run"); exit != 0 {
			t.Fatalf("init dry-run exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "init"); exit != 0 {
			t.Fatalf("init exit=%d", exit)
		}
		// Repeat init is idempotent.
		out, _, exit := execBin(root, nil, "--json", "init")
		if exit != 0 || !strings.Contains(out, `"created":[]`) {
			t.Fatalf("re-init: exit=%d out=%s", exit, out)
		}
		child := filepath.Join(root, "sub", "dir")
		if err := os.MkdirAll(child, 0700); err != nil {
			t.Fatal(err)
		}
		if _, _, exit := execBin(child, nil, "--json", "status"); exit != 0 {
			t.Fatalf("status from child exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "doctor"); exit != 0 {
			t.Fatalf("doctor exit=%d", exit)
		}
		cfg := fmt.Sprintf("schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks:\n  - id: self-ver\n    argv: [%q, \"--version\"]\n    cwd: \".\"\n    timeout_seconds: 10\nintegrations: []\n", bin)
		if err := os.WriteFile(filepath.Join(root, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, exit := execBin(root, nil, "--json", "task", "start", "--id", "mvp-1", "--objective", "Complete offline MVP", "--acceptance", "README.md"); exit != 0 {
			t.Fatalf("task start exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "task", "advance", "--step", "step-1", "--next", "Run verify and finish"); exit != 0 {
			t.Fatalf("task advance exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "checkpoint"); exit != 0 {
			t.Fatalf("checkpoint exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "resume"); exit != 0 {
			t.Fatalf("resume exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "context", "export"); exit != 0 {
			t.Fatalf("context export exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "verify"); exit != 4 {
			t.Fatalf("verify without allow-run exit=%d, want 4", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "verify", "--allow-run"); exit != 0 {
			t.Fatalf("verify allow-run exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "--json", "task", "finish"); exit != 0 {
			t.Fatalf("task finish exit=%d", exit)
		}
		out, _, exit = execBin(root, nil, "--json", "status")
		if exit != 0 || !strings.Contains(out, `"task_status":"complete"`) || !strings.Contains(out, `"evidence_status":"current"`) {
			t.Fatalf("final status: exit=%d out=%s", exit, out)
		}
	})

	t.Run("08.a empty PATH and unknown stack offline", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "notes.custom"), []byte("unknown stack artifact\n"), 0600); err != nil {
			t.Fatal(err)
		}
		// Empty PATH + dead proxy env simulates completely isolated offline execution.
		offlineEnv := []string{
			"PATH=",
			"HTTP_PROXY=http://127.0.0.1:0",
			"HTTPS_PROXY=http://127.0.0.1:0",
			"TMPDIR=" + os.TempDir(),
			"TEMP=" + os.TempDir(),
			"TMP=" + os.TempDir(),
		}
		if runtime.GOOS == "windows" {
			for _, k := range []string{"SYSTEMROOT", "WINDIR", "COMSPEC"} {
				if v, ok := os.LookupEnv(k); ok {
					offlineEnv = append(offlineEnv, k+"="+v)
				}
			}
		}
		out, _, exit := execBin(root, offlineEnv, "--json", "init")
		if exit != 0 || !strings.Contains(out, `"stack":[]`) {
			t.Fatalf("offline unknown-stack init: exit=%d out=%s", exit, out)
		}
		if _, _, exit := execBin(root, offlineEnv, "--json", "doctor"); exit != 0 {
			t.Fatalf("offline doctor exit=%d", exit)
		}
		if _, _, exit := execBin(root, offlineEnv, "--json", "task", "start", "--id", "offline-1", "--objective", "Work without PATH", "--acceptance", "README.md"); exit != 0 {
			t.Fatalf("offline task start exit=%d", exit)
		}
		if _, _, exit := execBin(root, offlineEnv, "--json", "checkpoint"); exit != 0 {
			t.Fatalf("offline checkpoint exit=%d", exit)
		}
		out, _, exit = execBin(root, offlineEnv, "--json", "resume")
		if exit != 0 || !strings.Contains(out, `"status":"unchanged"`) {
			t.Fatalf("offline resume: exit=%d out=%s", exit, out)
		}
		if _, _, exit := execBin(root, offlineEnv, "context", "export"); exit != 0 {
			t.Fatalf("offline context export exit=%d", exit)
		}
	})

	t.Run("08.b interrupt and switch clients offline preserving private edits", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "nested", ".wefto"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte("TOKEN=MVP_PRIVATE_SECRET_777\n"), 0600); err != nil {
			t.Fatal(err)
		}
		customReadme := []byte("# Existing Project\n\nCustom author notes.\n")
		readmePath := filepath.Join(root, "README.md")
		if err := os.WriteFile(readmePath, customReadme, 0400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(readmePath, 0600) })

		// Client A (JSON caller): adopts workspace, starts task, edits working file, checkpoints, exports packet.
		if _, _, exit := execBin(root, nil, "--json", "init"); exit != 0 {
			t.Fatalf("client A init exit=%d", exit)
		}
		cfg := fmt.Sprintf("schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks:\n  - id: ok\n    argv: [%q, \"--version\"]\n    cwd: \".\"\n    timeout_seconds: 10\nintegrations: []\n", bin)
		if err := os.WriteFile(filepath.Join(root, ".wefto", "config.yaml"), []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, exit := execBin(root, nil, "--json", "task", "start", "--id", "handoff-1", "--objective", "Switch agents offline", "--acceptance", "README.md"); exit != 0 {
			t.Fatalf("client A task start exit=%d", exit)
		}
		draftPath := filepath.Join(root, "draft.txt")
		draftBytes := []byte("uncommitted draft from client A\n")
		if err := os.WriteFile(draftPath, draftBytes, 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, exit := execBin(root, nil, "--json", "checkpoint", "--next", "Client B: verify and finish handoff-1"); exit != 0 {
			t.Fatalf("client A checkpoint exit=%d", exit)
		}
		packetOut, _, exit := execBin(root, nil, "context", "export", "--budget-bytes", "1400")
		if exit != 0 || len(packetOut) > 1400 || strings.Contains(packetOut, "MVP_PRIVATE_SECRET_777") || !strings.Contains(packetOut, "Client B: verify and finish handoff-1") {
			t.Fatalf("client A export: exit=%d len=%d out=%q", exit, len(packetOut), packetOut)
		}

		// Client B (fresh plain-text caller): resumes, verifies, finishes without touching draft.txt or read-only README.md.
		resumeOut, _, exit := execBin(root, nil, "resume")
		if exit != 0 || !strings.Contains(resumeOut, "Client B: verify and finish handoff-1") || strings.Contains(resumeOut, "MVP_PRIVATE_SECRET_777") {
			t.Fatalf("client B resume: exit=%d out=%q", exit, resumeOut)
		}
		if _, _, exit := execBin(root, nil, "verify", "--allow-run"); exit != 0 {
			t.Fatalf("client B verify exit=%d", exit)
		}
		if _, _, exit := execBin(root, nil, "task", "finish"); exit != 0 {
			t.Fatalf("client B task finish exit=%d", exit)
		}
		gotDraft, err := os.ReadFile(draftPath)
		if err != nil || !bytes.Equal(gotDraft, draftBytes) {
			t.Fatalf("client A draft altered: %q %v", gotDraft, err)
		}
		gotReadme, err := os.ReadFile(readmePath)
		if err != nil || !bytes.Equal(gotReadme, customReadme) {
			t.Fatalf("read-only README altered: %q %v", gotReadme, err)
		}
	})

	t.Run("08.c self-hosted read-only commands on Wefto repository", func(t *testing.T) {
		// Verify accepted read-only commands work directly on this Wefto checkout.
		out, stderr, exit := execBin(repoRoot, nil, "--json", "status")
		if exit != 0 || stderr != "" {
			t.Fatalf("self-hosted status: exit=%d out=%s stderr=%s", exit, out, stderr)
		}
		var st struct {
			OK   bool
			Data workspace.StatusResult
		}
		if err := json.Unmarshal([]byte(out), &st); err != nil || !st.OK || st.Data.Revision <= 0 || st.Data.ActiveTask == nil {
			t.Fatalf("self-hosted status json: %s %v", out, err)
		}

		out, stderr, exit = execBin(repoRoot, nil, "--json", "doctor")
		if exit != 0 || stderr != "" {
			t.Fatalf("self-hosted doctor: exit=%d out=%s stderr=%s", exit, out, stderr)
		}
		var doc struct {
			OK   bool
			Data workspace.DoctorResult
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil || !doc.OK ||
			!slices.ContainsFunc(doc.Data.Findings, func(f workspace.DoctorFinding) bool { return f.ID == "schemas" && f.Severity == "info" }) {
			t.Fatalf("self-hosted doctor json: %s %v", out, err)
		}

		out, stderr, exit = execBin(repoRoot, nil, "--json", "context", "export", "--budget-bytes", "4096")
		if exit != 0 || stderr != "" || !strings.Contains(out, `"ok":true`) {
			t.Fatalf("self-hosted context export: exit=%d out=%s stderr=%s", exit, out, stderr)
		}
	})
}
