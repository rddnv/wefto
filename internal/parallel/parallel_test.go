package parallel

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rddnv/wefto/internal/workspace"
)

func TestParallelWorkersIsolationConflictsCrashAndCancellation(t *testing.T) {
	parentDir := t.TempDir()
	parent, err := workspace.Open(parentDir)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if _, err := parent.Init(false); err != nil {
		t.Fatal(err)
	}
	aFile := filepath.Join(parentDir, "a.txt")
	bFile := filepath.Join(parentDir, "b.txt")
	if err := os.WriteFile(aFile, []byte("base-a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bFile, []byte("base-b\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Provision two disjoint workers with separate isolated workspaces/locks.
	w1Dir := filepath.Join(t.TempDir(), "worker-1")
	w2Dir := filepath.Join(t.TempDir(), "worker-2")
	a1, err := CreateAssignment(parent, "w1", "task-a", w1Dir, []string{"a.txt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a2, err := CreateAssignment(parent, "w2", "task-b", w2Dir, []string{"b.txt"}, []Assignment{a1})
	if err != nil {
		t.Fatal(err)
	}

	// Reject overlapping ownership on a third worker.
	if _, err := CreateAssignment(parent, "w3", "task-c", filepath.Join(t.TempDir(), "w3"), []string{"a.txt"}, []Assignment{a1, a2}); !errors.Is(err, ErrConflict) {
		t.Fatalf("overlapping ownership allowed: %v", err)
	}

	// Worker 1 edits its owned file cleanly -> Reconcile accepts without mutating parent.
	if err := os.WriteFile(filepath.Join(w1Dir, "a.txt"), []byte("worker1-a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec1, err := Reconcile(parent, a1)
	if err != nil || len(rec1.Accepted) != 1 || rec1.Accepted[0].Path != "a.txt" || len(rec1.Conflicts) != 0 {
		t.Fatalf("clean worker 1 reconcile: %+v %v", rec1, err)
	}
	// Parent file remains untouched until explicit human merge.
	gotParentA, _ := os.ReadFile(aFile)
	if !bytes.Equal(gotParentA, []byte("base-a\n")) {
		t.Fatal("reconcile modified parent file automatically")
	}

	// Overlapping edit: parent edits b.txt AND worker 2 edits b.txt + out-of-scope c.txt -> explicit conflicts!
	parentEditB := []byte("parent-dirty-b\n")
	if err := os.WriteFile(bFile, parentEditB, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w2Dir, "b.txt"), []byte("worker2-b\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w2Dir, "c.txt"), []byte("out-of-scope\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rec2, err := Reconcile(parent, a2)
	if !errors.Is(err, ErrConflict) || len(rec2.Conflicts) != 2 {
		t.Fatalf("expected 2 conflicts (overlap + out-of-scope), got %+v %v", rec2, err)
	}

	// Simulate crashed worker with leftover .wefto-transaction -> ErrWorkerRecovery.
	if err := os.Mkdir(filepath.Join(w2Dir, ".wefto-transaction"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Reconcile(parent, a2); !errors.Is(err, ErrWorkerRecovery) {
		t.Fatalf("crashed worker not caught: %v", err)
	}

	// Cancellation cleans up worker directory while preserving dirty parent edits.
	if err := CancelAssignment(a2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w2Dir); !os.IsNotExist(err) {
		t.Fatal("cancelled worker directory still exists")
	}
	gotParentB, _ := os.ReadFile(bFile)
	if !bytes.Equal(gotParentB, parentEditB) {
		t.Fatal("cancellation affected parent dirty edits")
	}

	// Advancing parent state revision makes worker 1 base stale -> ErrStaleBase!
	if _, _, err := parent.StartTask("parent-t", "Advance revision", "README.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := Reconcile(parent, a1); !errors.Is(err, ErrStaleBase) {
		t.Fatalf("expected ErrStaleBase after parent state advance, got %v", err)
	}
}

func TestWorkerDirectoryOwnership(t *testing.T) {
	parent, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if _, err := parent.Init(false); err != nil {
		t.Fatal(err)
	}

	existing := t.TempDir()
	keep := filepath.Join(existing, "README.md")
	if err := os.WriteFile(keep, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Provision(parent, "w", "task", existing, []string{"README.md"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("existing destination: %v", err)
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "original" {
		t.Fatalf("existing file changed: %q %v", got, err)
	}

	dst := filepath.Join(t.TempDir(), "worker")
	a, err := Provision(parent, "w", "task", dst, []string{"README.md"})
	if err != nil {
		t.Fatal(err)
	}
	legacy := a
	legacy.DirectoryID = ""
	if err := CancelAssignment(legacy); !errors.Is(err, ErrConflict) {
		t.Fatalf("legacy cancellation: %v", err)
	}
	saved := dst + "-saved"
	if err := os.Rename(dst, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, ".wefto"), 0700); err != nil {
		t.Fatal(err)
	}
	// A copy of the original marker alone does not establish directory identity.
	if err := os.WriteFile(filepath.Join(dst, ownerMarker), []byte(markerContents(a)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := CancelByID(parent, "w"); !errors.Is(err, ErrConflict) {
		t.Fatalf("replacement cancellation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, ownerMarker)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAssignment(parent, "w"); err != nil {
		t.Fatal(err)
	}
}
