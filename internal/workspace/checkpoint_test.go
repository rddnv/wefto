package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func runFixtureGit(t *testing.T, dir string, args ...string) string {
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

func TestCheckpointAndResumeGitDriftMatrix(t *testing.T) {
	dir := t.TempDir()
	runFixtureGit(t, dir, "init", "--template=")
	w := openFixture(t, dir)
	fixed := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return fixed }

	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "docs/spec.md", []byte("# Spec\n"))
	put(t, dir, "tracked.txt", []byte("v1\n"))
	put(t, dir, "untracked.txt", []byte("u1\n"))

	if _, _, err := w.StartTask("t-git", "Verify Git checkpoints", "docs/spec.md"); err != nil {
		t.Fatal(err)
	}

	// Unborn branch: head is nil, branch is non-nil.
	cp, rev, err := w.SaveCheckpoint(nil)
	if err != nil || rev != 3 || cp.Git == nil || cp.Git.Head != nil || cp.Git.Branch == nil {
		t.Fatalf("unborn checkpoint: %+v rev=%d err=%v", cp, rev, err)
	}
	res, err := w.Resume()
	if err != nil || res.Comparison.Status != "unchanged" || len(res.Comparison.Paths) != 0 {
		t.Fatalf("unchanged unborn resume: %+v %v", res.Comparison, err)
	}

	// Edit untracked file -> drift detected.
	put(t, dir, "untracked.txt", []byte("u2\n"))
	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !slices.Contains(res.Comparison.Paths, "untracked.txt") {
		t.Fatalf("untracked edit drift: %+v %v", res.Comparison, err)
	}

	// Commit baseline files so HEAD is born.
	runFixtureGit(t, dir, "add", "docs/spec.md", "tracked.txt")
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "initial")

	next := "Check staged-only edits"
	cp, _, err = w.SaveCheckpoint(&next)
	if err != nil || cp.Git == nil || cp.Git.Head == nil || cp.Git.Branch == nil {
		t.Fatalf("born checkpoint: %+v %v", cp, err)
	}

	// Staged-only edit: modify tracked.txt, stage it, then restore working tree bytes to v1.
	put(t, dir, "tracked.txt", []byte("staged-v2\n"))
	runFixtureGit(t, dir, "add", "tracked.txt")
	put(t, dir, "tracked.txt", []byte("v1\n"))

	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !slices.Contains(res.Comparison.Paths, "tracked.txt") {
		t.Fatalf("staged-only drift not detected: %+v %v", res.Comparison, err)
	}
	st, err := w.Status()
	if err != nil || !slices.Contains(st.Drift, "tracked.txt") {
		t.Fatalf("status drift missing staged-only path: %+v %v", st, err)
	}

	// Checkpoint while dirty, then commit so tracked.txt becomes clean -> drift still detected!
	if _, _, err := w.SaveCheckpoint(nil); err != nil {
		t.Fatal(err)
	}
	runFixtureGit(t, dir, "add", "tracked.txt")
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", "clean")
	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !slices.Contains(res.Comparison.Paths, "tracked.txt") {
		t.Fatalf("dirty-to-clean drift not detected: %+v %v", res.Comparison, err)
	}

	// Rename tracked.txt -> renamed.txt: both paths appear separately as D and A.
	runFixtureGit(t, dir, "mv", "tracked.txt", "renamed.txt")
	cp, _, err = w.SaveCheckpoint(nil)
	if err != nil {
		t.Fatal(err)
	}
	var sawOld, sawNew bool
	for _, e := range cp.Inventory {
		if e.Path == "tracked.txt" && e.IndexStatus != nil && *e.IndexStatus == "D" {
			sawOld = true
		}
		if e.Path == "renamed.txt" && e.IndexStatus != nil && *e.IndexStatus == "A" {
			sawNew = true
		}
	}
	if !sawOld || !sawNew {
		t.Fatalf("rename not split into deletion and addition: %+v", cp.Inventory)
	}

	// Delete saved untracked file -> drift detected.
	if err := os.Remove(filepath.Join(dir, "untracked.txt")); err != nil {
		t.Fatal(err)
	}
	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !slices.Contains(res.Comparison.Paths, "untracked.txt") {
		t.Fatalf("deleted saved path drift: %+v %v", res.Comparison, err)
	}

	// Commit rename and detach HEAD -> branch is nil, head switch detected.
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "rename")
	if _, _, err := w.SaveCheckpoint(nil); err != nil {
		t.Fatal(err)
	}
	runFixtureGit(t, dir, "checkout", "--detach", "HEAD")
	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !strings.Contains(res.Handoff, "branch=detached") {
		t.Fatalf("detached HEAD switch not reported: %+v\n%s\nerr=%v", res.Comparison, res.Handoff, err)
	}
}

func TestCheckpointNonGitAndUnavailableGitFallback(t *testing.T) {
	// 1. Non-Git workspace.
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "docs/spec.md", []byte("# Non-Git Spec\n"))
	if _, _, err := w.StartTask("t-nongit", "Non-Git task", "docs/spec.md"); err != nil {
		t.Fatal(err)
	}
	cp, _, err := w.SaveCheckpoint(nil)
	if err != nil || cp.Git != nil || len(cp.Limitations) == 0 {
		t.Fatalf("non-Git checkpoint: %+v %v", cp, err)
	}
	res, err := w.Resume()
	if err != nil || res.Comparison.Status != "unchanged" || len(res.Comparison.Limitations) == 0 {
		t.Fatalf("non-Git unchanged resume: %+v %v", res.Comparison, err)
	}
	put(t, dir, "docs/spec.md", []byte("# Modified Spec\n"))
	res, err = w.Resume()
	if err != nil || res.Comparison.Status != "changed" || !slices.Contains(res.Comparison.Paths, "docs/spec.md") {
		t.Fatalf("non-Git drift: %+v %v", res.Comparison, err)
	}

	// 2. Git repo where git executable is unavailable.
	gitDir := t.TempDir()
	runFixtureGit(t, gitDir, "init", "--template=")
	gw := openFixture(t, gitDir)
	gw.gitLookup = func() (string, error) { return "", exec.ErrNotFound }
	if _, err := gw.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(gitDir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, gitDir, "docs/spec.md", []byte("# Spec\n"))
	if _, _, err := gw.StartTask("t-nogitbin", "Fallback task", "docs/spec.md"); err != nil {
		t.Fatal(err)
	}
	cp, _, err = gw.SaveCheckpoint(nil)
	if err != nil || cp.Git != nil || len(cp.Limitations) == 0 {
		t.Fatalf("unavailable git fallback: %+v %v", cp, err)
	}
}

func TestInventoryDisablesHostileGitHelpersAndFiltersSensitivePaths(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "secret.txt", []byte("outside\n"))

	dir := t.TempDir()
	runFixtureGit(t, dir, "init", "--template=")
	put(t, dir, ".gitattributes", []byte("* filter=evil diff=evildiff\n"))
	put(t, dir, "a.txt", []byte("v1\n"))
	runFixtureGit(t, dir, "add", "a.txt")
	runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "init")
	put(t, dir, "a.txt", []byte("v2\n"))

	// Arm hostile repository-local hooks, filters, and diff drivers.
	runFixtureGit(t, dir, "config", "core.fsmonitor", "touch '"+filepath.Join(dir, "FSMON_RAN")+"'")
	runFixtureGit(t, dir, "config", "filter.evil.clean", "touch '"+filepath.Join(dir, "CLEAN_RAN")+"'")
	runFixtureGit(t, dir, "config", "filter.evil.process", "touch '"+filepath.Join(dir, "PROC_RAN")+"'")
	runFixtureGit(t, dir, "config", "filter.evil.required", "true")
	runFixtureGit(t, dir, "config", "diff.evildiff.textconv", "touch '"+filepath.Join(dir, "TEXTCONV_RAN")+"'")
	runFixtureGit(t, dir, "config", "diff.evildiff.command", "touch '"+filepath.Join(dir, "DIFFCMD_RAN")+"'")
	runFixtureGit(t, dir, "config", "diff.external", "touch '"+filepath.Join(dir, "DIFFEXT_RAN")+"'")

	// Seed sensitive, binary, and symlinked paths.
	put(t, dir, ".env", []byte("API_KEY=SYNTHETIC_SECRET\n"))
	put(t, dir, "blob.bin", []byte{0x00, 0x01, 0x02, 0x03})
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.StartTask("t-sec", "Security test", "README.md"); err != nil {
		t.Fatal(err)
	}
	cp, _, err := w.SaveCheckpoint(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Resume(); err != nil {
		t.Fatal(err)
	}

	for _, sentinel := range []string{"FSMON_RAN", "CLEAN_RAN", "PROC_RAN", "TEXTCONV_RAN", "DIFFCMD_RAN", "DIFFEXT_RAN"} {
		if _, err := os.Stat(filepath.Join(dir, sentinel)); !os.IsNotExist(err) {
			t.Fatalf("hostile Git helper executed: %s", sentinel)
		}
	}
	for _, entry := range cp.Inventory {
		switch entry.Path {
		case ".env", "blob.bin", "escape.txt":
			if entry.SHA256 != nil {
				t.Fatalf("excluded path %s was hashed: %v", entry.Path, *entry.SHA256)
			}
		case "a.txt":
			if entry.SHA256 == nil {
				t.Fatalf("normal modified file a.txt was not hashed")
			}
		}
	}
	if len(cp.Limitations) == 0 {
		t.Fatalf("expected limitations for excluded sensitive/binary/linked paths")
	}
}

func TestCheckpointConcurrentEditAndFaultInjection(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "spec.md", []byte("# Spec v1\n"))
	if _, _, err := w.StartTask("t-conc", "Concurrent test", "spec.md"); err != nil {
		t.Fatal(err)
	}

	// Simulate concurrent edit between inventory pass 1 and pass 2.
	w.fault = func(boundary string) error {
		if boundary == "inventory first pass" {
			put(t, dir, "spec.md", []byte("# Spec v2 concurrent\n"))
		}
		return nil
	}
	cp, rev, err := w.SaveCheckpoint(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(cp.Limitations, func(s string) bool { return strings.Contains(s, "concurrently") }) {
		t.Fatalf("concurrent modification was not flagged: %+v", cp.Limitations)
	}

	// Inject crash before publication -> prior checkpoint and state stay intact.
	w.fault = func(boundary string) error {
		if boundary == "temporary file synced" {
			return interrupted
		}
		return nil
	}
	next := "Should not persist"
	if _, _, err := w.SaveCheckpoint(&next); !errors.Is(err, interrupted) {
		t.Fatalf("expected interrupted error, got %v", err)
	}
	fresh := openFixture(t, dir)
	st, _, err := fresh.ReadState()
	if err != nil || st.Revision != rev || st.Tasks[0].NextAction == next {
		t.Fatalf("interrupted checkpoint corrupted state: rev=%d state=%+v err=%v", rev, st, err)
	}
}

func TestResumeNoActiveTaskAndMissingCheckpoint(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}

	// No active task.
	res, err := w.Resume()
	if err != nil || res.Task != nil || res.Comparison.Status != "unknown" || !strings.Contains(res.Handoff, "wefto task start") {
		t.Fatalf("resume without task: %+v %v", res, err)
	}

	// Active task with no checkpoint yet.
	if _, _, err := w.StartTask("t-nocp", "No checkpoint yet", "README.md"); err != nil {
		t.Fatal(err)
	}
	res, err = w.Resume()
	if err != nil || res.Task == nil || res.Task.ID != "t-nocp" || res.Comparison.Status != "unknown" || !strings.Contains(res.Handoff, res.Task.NextAction) {
		t.Fatalf("resume without checkpoint: %+v %v", res, err)
	}
}
