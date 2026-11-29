package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"wefto/internal/workspace"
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
