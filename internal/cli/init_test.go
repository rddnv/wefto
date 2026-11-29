package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func testInitAdoption(t *testing.T, bin string) {
	root := t.TempDir()
	// Build a disposable repository with a staged file and a later working
	// tree edit. The invocation must leave both representations intact.
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture git %v: %v %s", args, err, out)
		}
	}
	git("init", "--template=")
	doc := filepath.Join(root, "README.md")
	if err := os.WriteFile(doc, []byte("staged copy\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "--", "README.md")
	working := []byte("# Local unstaged edits\n")
	if err := os.WriteFile(doc, working, 0600); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, ".git", "index")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}

	child := filepath.Join(root, "selected from here 世界")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) workspace.InitResult {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"--workspace", root, "--json", "init"}, args...)...)
		cmd.Dir = child
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		output, err := cmd.Output()
		if err != nil || stderr.Len() != 0 {
			t.Fatalf("init %v: %v\n%s\n%s", args, err, output, &stderr)
		}
		var r struct {
			Command string
			OK      bool
			Data    workspace.InitResult
		}
		if err := json.Unmarshal(output, &r); err != nil || r.Command != "init" || !r.OK {
			t.Fatalf("init result: %s %v", output, err)
		}
		return r.Data
	}
	preview := run("--dry-run")
	if !preview.DryRun || len(preview.Created) != 5 || !slices.Equal(preview.Preserved, []string{"README.md"}) {
		t.Fatalf("preview: %+v", preview)
	}
	if _, err := os.Lstat(filepath.Join(root, ".wefto")); !os.IsNotExist(err) {
		t.Fatalf("preview created metadata: %v", err)
	}
	applied := run()
	preview.DryRun = false
	if !reflect.DeepEqual(preview, applied) {
		t.Fatalf("apply: %+v", applied)
	}
	if out := run(); len(out.Created) != 0 || len(out.Preserved) != 6 {
		t.Fatalf("idempotent run: %+v", out)
	}
	current, err := os.ReadFile(doc)
	if err != nil || !bytes.Equal(current, working) {
		t.Fatalf("uncommitted edits changed: %q %v", current, err)
	}
	current, err = os.ReadFile(indexPath)
	if err != nil || !bytes.Equal(current, index) {
		t.Fatalf("Git index changed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(child, ".wefto")); !os.IsNotExist(err) {
		t.Fatalf("init used the working directory over --workspace: %v", err)
	}
}

func testInitCLIContracts(t *testing.T, bin string) {
	execInit := func(args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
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

	t.Run("plain text and unknown stack", func(t *testing.T) {
		dir := t.TempDir()
		stdout, stderr, exit := execInit("--workspace", dir, "init", "--dry-run")
		if exit != 0 || stderr != "" || !strings.Contains(stdout, "Would create .wefto/config.yaml") {
			t.Fatalf("plain dry-run: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
		stdout, stderr, exit = execInit("--workspace", dir, "init")
		if exit != 0 || stderr != "" || !strings.Contains(stdout, "Created .wefto/config.yaml") {
			t.Fatalf("plain apply: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
		stdout, stderr, exit = execInit("--workspace", dir, "--json", "init")
		if exit != 0 || stderr != "" || !strings.Contains(stdout, `"stack":[]`) {
			t.Fatalf("json unknown stack rerun: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
	})

	t.Run("foreign metadata conflict", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".wefto"), 0700); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, exit := execInit("--workspace", dir, "--json", "init")
		if exit != 4 || stderr != "" {
			t.Fatalf("conflict exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
		var r struct {
			Command string
			OK      bool
			Data    workspace.InitResult
			Error   *failure
		}
		if err := json.Unmarshal([]byte(stdout), &r); err != nil || r.Command != "init" || r.OK ||
			r.Error == nil || r.Error.Code != "conflict" || len(r.Data.Created) != 0 || !slices.Contains(r.Data.Conflicts, ".wefto") {
			t.Fatalf("conflict json: %s %v", stdout, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("partial adoption after conflict: %v %v", entries, err)
		}
	})

	t.Run("missing directory", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		stdout, stderr, exit := execInit("--workspace", missing, "--json", "init")
		if exit != 3 || stderr != "" || !strings.Contains(stdout, `"code":"workspace_error"`) {
			t.Fatalf("missing dir: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
	})

	t.Run("unsupported schema version", func(t *testing.T) {
		dir := t.TempDir()
		if _, _, exit := execInit("--workspace", dir, "init"); exit != 0 {
			t.Fatalf("initial init failed: %d", exit)
		}
		cfg := filepath.Join(dir, ".wefto", "config.yaml")
		if err := os.WriteFile(cfg, []byte("schema_version: 2\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations: []\n"), 0600); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, exit := execInit("--workspace", dir, "--json", "init")
		if exit != 3 || stderr != "" || !strings.Contains(stdout, `"code":"workspace_error"`) {
			t.Fatalf("unsupported schema: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
		}
	})
}
