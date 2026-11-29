package parallel

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func runGitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestGitWorktreeProvisionReconcileAndCancel(t *testing.T) {
	parentDir := t.TempDir()
	runGitFixture(t, parentDir, "init", "--template=")
	parent, err := workspace.Open(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if _, err := parent.Init(false); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"a.txt":     "base-a\n",
		"b.txt":     "base-b\n",
		"other.txt": "committed-other\n",
	} {
		if err := os.WriteFile(filepath.Join(parentDir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	runGitFixture(t, parentDir, "add", ".")
	runGitFixture(t, parentDir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")

	// Dirty parent uncommitted edit on other.txt must survive worktree lifecycle untouched.
	dirtyParentOther := []byte("dirty-parent-other\n")
	if err := os.WriteFile(filepath.Join(parentDir, "other.txt"), dirtyParentOther, 0600); err != nil {
		t.Fatal(err)
	}

	w1Dir := filepath.Join(t.TempDir(), "wt-1")
	w2Dir := filepath.Join(t.TempDir(), "wt-2")
	a1, err := Provision(parent, "wt1", "task-1", w1Dir, []string{"a.txt"})
	if err != nil || a1.IsolationMode != ModeGitWorktree || a1.BaseHead == "" {
		t.Fatalf("provision wt1: %+v %v", a1, err)
	}
	a2, err := Provision(parent, "wt2", "task-2", w2Dir, []string{"b.txt"})
	if err != nil || a2.IsolationMode != ModeGitWorktree {
		t.Fatalf("provision wt2: %+v %v", a2, err)
	}

	// Overlapping ownership rejected.
	if _, err := Provision(parent, "wt3", "task-3", filepath.Join(t.TempDir(), "wt-3"), []string{"a.txt"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("overlapping worktree ownership allowed: %v", err)
	}

	// ListAssignments persists both workers.
	list, err := ListAssignments(parent)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListAssignments: %+v %v", list, err)
	}

	// Worker 1 edits owned a.txt cleanly -> ReconcileByID accepts with 0 conflicts even though repo has other.txt!
	if err := os.WriteFile(filepath.Join(w1Dir, "a.txt"), []byte("wt1-a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec1, err := ReconcileByID(parent, "wt1")
	if err != nil || len(rec1.Accepted) != 1 || rec1.Accepted[0].Path != "a.txt" || len(rec1.Conflicts) != 0 {
		t.Fatalf("clean worktree reconcile: %+v %v", rec1, err)
	}

	// Worker 2 edits out-of-scope other.txt -> caught as conflict!
	if err := os.WriteFile(filepath.Join(w2Dir, "other.txt"), []byte("illegal-worker-edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec2, err := ReconcileByID(parent, "wt2")
	if !errors.Is(err, ErrConflict) || len(rec2.Conflicts) != 1 || rec2.Conflicts[0].Path != "other.txt" {
		t.Fatalf("out-of-scope worktree edit not caught: %+v %v", rec2, err)
	}

	runGitFixture(t, w2Dir, "add", "other.txt")
	runGitFixture(t, w2Dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "worker change")
	rec2, err = ReconcileByID(parent, "wt2")
	if !errors.Is(err, ErrConflict) || len(rec2.Conflicts) != 1 || rec2.Conflicts[0].Path != "other.txt" {
		t.Fatalf("committed scope violation: %+v %v", rec2, err)
	}

	// Cancel both worktrees -> directories and metadata removed, dirty parent edit untouched!
	if _, err := CancelByID(parent, "wt1"); err != nil {
		t.Fatal(err)
	}
	if _, err := CancelByID(parent, "wt2"); err != nil {
		t.Fatal(err)
	}
	remaining, err := ListAssignments(parent)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 remaining assignments after cancel, got %+v %v", remaining, err)
	}
	gotParentOther, err := os.ReadFile(filepath.Join(parentDir, "other.txt"))
	if err != nil || !bytes.Equal(gotParentOther, dirtyParentOther) {
		t.Fatalf("parent dirty edit was altered after worktree cancel: %q %v", gotParentOther, err)
	}
}
