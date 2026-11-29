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

func testSkillsAndMemoryConsolidationCLI(t *testing.T, bin string) {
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
	skillDir := filepath.Join(root, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: demo-skill\ndescription: Demo skill\n---\nDemo instructions.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, exit := execCmd(root, "--json", "skill", "list")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"demo-skill"`) {
		t.Fatalf("skill list: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	stdout, stderr, exit = execCmd(root, "--json", "skill", "activate", "--name", "demo-skill")
	if exit != 0 || stderr != "" {
		t.Fatalf("skill activate: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var actResp struct {
		Command string
		OK      bool
		Data    workspace.SkillActivation
	}
	if err := json.Unmarshal([]byte(stdout), &actResp); err != nil || !actResp.OK || actResp.Command != "skill activate" ||
		actResp.Data.TrustLevel != "untrusted" || !strings.Contains(actResp.Data.Instructions, "> Demo instructions.") {
		t.Fatalf("skill activate json mismatch: %s %v", stdout, err)
	}

	mem := "# Project memory\n\n- **Lesson · topic.** Claim one. Source: A. Review: R.\n- **Lesson · topic.** Claim one. Source: B. Review: R.\n"
	if err := os.WriteFile(filepath.Join(root, ".wefto", "memory.md"), []byte(mem), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(root, "--json", "memory", "consolidate")
	if exit != 0 || stderr != "" {
		t.Fatalf("memory consolidate: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var resp struct {
		Command string
		OK      bool
		Data    workspace.MemoryConsolidationPreview
	}
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil || !resp.OK || resp.Command != "memory consolidate" || len(resp.Data.Proposals) != 1 || resp.Data.Proposals[0].Kind != "duplicate" || resp.Data.Applied {
		t.Fatalf("memory consolidate json mismatch: %s %v", stdout, err)
	}

	// Apply safe consolidation via CLI and add a new durable lesson via memory add.
	stdout, stderr, exit = execCmd(root, "--json", "memory", "consolidate", "--apply")
	if exit != 0 || stderr != "" {
		t.Fatalf("memory consolidate --apply: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &resp); err != nil || !resp.OK || !resp.Data.Applied || resp.Data.AppliedCount != 1 {
		t.Fatalf("memory consolidate --apply json mismatch: %s %v", stdout, err)
	}

	stdout, stderr, exit = execCmd(root, "--json", "memory", "add",
		"--class", "Lesson",
		"--topic", "cli memory",
		"--claim", "Memory add persists atomically",
		"--source", "internal/cli/skills.go",
		"--review", "When memory CLI changes")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"command":"memory add"`) || !strings.Contains(stdout, "cli memory") {
		t.Fatalf("memory add: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	if _, _, exit := execCmd(root, "--json", "memory", "add", "--class", "Invalid", "--topic", "x", "--claim", "y", "--source", "z", "--review", "r"); exit != 2 {
		t.Fatalf("invalid memory add class exit=%d, want 2", exit)
	}

	// Context export and resume surface discovered skill metadata without full instructions.
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-sk-cli", "--objective", "Skills context", "--acceptance", "spec.md", "--batch", "18", "--ref", "README.md"); exit != 0 {
		t.Fatalf("task start with --batch/--ref exit=%d", exit)
	}
	stdout, stderr, exit = execCmd(root, "--json", "context", "export")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, "demo-skill") || strings.Contains(stdout, "Demo instructions.") {
		t.Fatalf("context export skill index: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	stdout, stderr, exit = execCmd(root, "--json", "resume")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, "demo-skill") || strings.Contains(stdout, "Demo instructions.") {
		t.Fatalf("resume skill index: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
}
