package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTaskLifecycleAndReplay(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	spec := "# Spec\n\n```sh\n# Fake Heading\n```\n\n## Real Criteria\n\nMust pass.\n"
	put(t, dir, "docs/spec.md", []byte(spec))
	put(t, dir, "src/app.txt", []byte("v1\n"))

	st, err := w.Status()
	if err != nil || st.ActiveTask != nil || st.TaskStatus != nil || st.Revision != 1 || st.Drift != nil || st.EvidenceStatus != "absent" {
		t.Fatalf("initial status: %+v %v", st, err)
	}

	// Reject missing file, missing heading, heading inside code fence, and escaping path.
	for _, badRef := range []string{"docs/missing.md", "docs/spec.md#missing", "docs/spec.md#fake-heading"} {
		if _, _, err := w.StartTask("t1", "Objective", badRef); !errors.Is(err, ErrAcceptance) {
			t.Fatalf("expected ErrAcceptance for %q, got %v", badRef, err)
		}
	}
	if _, _, err := w.StartTask("t1", "Objective", "../outside.md"); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("expected ErrUnsafePath for traversal, got %v", err)
	}
	if _, _, err := w.StartTask("bad id!", "Objective", "docs/spec.md#real-criteria"); !errors.Is(err, ErrArgument) {
		t.Fatalf("expected ErrArgument for bad id, got %v", err)
	}

	// Start task.
	task, rev, err := w.StartTask("task-01", "Implement feature", "docs/spec.md#real-criteria")
	if err != nil || rev != 2 || task.Status != "in_progress" || task.Acceptance != "docs/spec.md#real-criteria" || task.AcceptanceSHA256 == nil || len(*task.AcceptanceSHA256) != 64 {
		t.Fatalf("start task: %+v rev=%d err=%v", task, rev, err)
	}

	// Reject duplicate ID and competing open active task.
	if _, _, err := w.StartTask("task-01", "Dup", "docs/spec.md#real-criteria"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate task ID allowed: %v", err)
	}
	if _, _, err := w.StartTask("task-02", "Competing", "docs/spec.md#real-criteria"); !errors.Is(err, ErrConflict) {
		t.Fatalf("competing active task allowed: %v", err)
	}

	// Advance and idempotent replay.
	task, rev, err = w.AdvanceTask("step-1", "Run tests")
	if err != nil || rev != 3 || !slices.Equal(task.Completed, []string{"step-1"}) || task.NextAction != "Run tests" {
		t.Fatalf("advance: %+v rev=%d err=%v", task, rev, err)
	}
	replay, replayRev, err := w.AdvanceTask("step-1", "Run tests")
	if err != nil || replayRev != 3 || !slices.Equal(replay.Completed, []string{"step-1"}) {
		t.Fatalf("idempotent replay: %+v rev=%d err=%v", replay, replayRev, err)
	}
	if _, _, err := w.AdvanceTask("step-1", "Different next"); !errors.Is(err, ErrConflict) {
		t.Fatalf("incompatible replay allowed: %v", err)
	}
	if _, _, err := w.AdvanceTask("step-2", "Verify"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.AdvanceTask("step-1", "Verify"); !errors.Is(err, ErrConflict) {
		t.Fatalf("earlier step replay allowed: %v", err)
	}

	// Block and unblock.
	task, rev, err = w.BlockTask("Waiting on API schema")
	if err != nil || rev != 5 || task.Status != "blocked" || !slices.Equal(task.Blockers, []string{"Waiting on API schema"}) {
		t.Fatalf("block: %+v rev=%d err=%v", task, rev, err)
	}
	if _, _, err := w.BlockTask("Second blocker"); !errors.Is(err, ErrConflict) {
		t.Fatalf("blocking already-blocked task allowed: %v", err)
	}
	if _, _, err := w.AdvanceTask("step-3", "Blocked"); !errors.Is(err, ErrConflict) {
		t.Fatalf("advancing blocked task allowed: %v", err)
	}
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrConflict) {
		t.Fatalf("finishing blocked task allowed: %v", err)
	}
	task, rev, err = w.UnblockTask("Record evidence and finish")
	if err != nil || rev != 6 || task.Status != "in_progress" || len(task.Blockers) != 0 || task.NextAction != "Record evidence and finish" {
		t.Fatalf("unblock: %+v rev=%d err=%v", task, rev, err)
	}
	if _, _, err := w.UnblockTask("Again"); !errors.Is(err, ErrConflict) {
		t.Fatalf("unblocking in-progress task allowed: %v", err)
	}

	// Finish requires current attributable passing evidence and readable acceptance.
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrConflict) {
		t.Fatalf("finish without evidence allowed: %v", err)
	}

	// Record manual passing evidence bound to src/app.txt.
	appStamp, err := w.Inspect("src/app.txt")
	if err != nil {
		t.Fatal(err)
	}
	state, stateStamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	state.Tasks[0].Evidence = append(state.Tasks[0].Evidence, Evidence{
		ID:       "manual-check",
		Command:  "go test ./...",
		Outcome:  "passed",
		TestedAt: "2026-11-29T19:30:00Z",
		Inputs:   []Input{{Path: "src/app.txt", SHA256: appStamp.SHA256()}},
		Summary:  "All checks passed on src/app.txt.",
	})
	state.Revision++
	if err := w.WriteState(stateStamp, state.Revision-1, state); err != nil {
		t.Fatal(err)
	}

	// Mutating tested input makes evidence stale and blocks finish.
	put(t, dir, "src/app.txt", []byte("v2\n"))
	st, err = w.Status()
	if err != nil || st.EvidenceStatus != "stale" {
		t.Fatalf("expected stale evidence, got %+v %v", st, err)
	}
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrConflict) {
		t.Fatalf("finish with stale evidence allowed: %v", err)
	}

	// Restore tested input; modifying acceptance file content blocks finish with ErrAcceptanceModified.
	put(t, dir, "src/app.txt", []byte("v1\n"))
	put(t, dir, "docs/spec.md", []byte("# Spec\n\n## Real Criteria\n\nWeakened requirement.\n"))
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrAcceptanceModified) || !errors.Is(err, ErrConflict) {
		t.Fatalf("finish with modified acceptance allowed: %v", err)
	}

	// Deleting acceptance file also blocks finish.
	if err := os.Remove(filepath.Join(dir, "docs", "spec.md")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.FinishTask(); !errors.Is(err, ErrConflict) {
		t.Fatalf("finish with missing acceptance allowed: %v", err)
	}
	put(t, dir, "docs/spec.md", []byte(spec))

	// Now finish succeeds and preserves acceptance and evidence.
	st, err = w.Status()
	if err != nil || st.EvidenceStatus != "current" {
		t.Fatalf("expected current evidence, got %+v %v", st, err)
	}
	done, rev, err := w.FinishTask()
	if err != nil || rev != 8 || done.Status != "complete" || done.Acceptance != "docs/spec.md#real-criteria" || len(done.Evidence) != 1 {
		t.Fatalf("finish: %+v rev=%d err=%v", done, rev, err)
	}

	// Reopening in a fresh handle sees completed task and allows starting a new task.
	fresh := openFixture(t, dir)
	st, err = fresh.Status()
	if err != nil || st.ActiveTask == nil || *st.ActiveTask != "task-01" || st.TaskStatus == nil || *st.TaskStatus != "complete" || st.Revision != 8 {
		t.Fatalf("fresh status: %+v %v", st, err)
	}
	nextTask, rev, err := fresh.StartTask("task-02", "Follow-up", "docs/spec.md")
	if err != nil || rev != 9 || nextTask.ID != "task-02" {
		t.Fatalf("start after complete: %+v rev=%d err=%v", nextTask, rev, err)
	}
}

func TestTaskStaleRevisionRejected(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "docs/spec.md", []byte("# Spec\n"))
	if _, _, err := w.StartTask("t1", "Objective", "docs/spec.md"); err != nil {
		t.Fatal(err)
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.AdvanceTask("s1", "Updated concurrently"); err != nil {
		t.Fatal(err)
	}
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision write succeeded: %v", err)
	}
}

func TestMemoryRoundTrip(t *testing.T) {
	entry := MemoryEntry{
		Classification: "Lesson",
		Topic:          "task replay",
		Claim:          "Repeating the last step with the same next action is a no-op",
		Source:         "docs/contracts/continuity.md",
		ReviewTrigger:  "Recheck when task transitions change",
	}
	formatted, err := FormatMemoryEntry(entry)
	if err != nil {
		t.Fatal(err)
	}
	parsed := ParseMemoryEntries("# Project memory\n\n" + formatted + "\n")
	if len(parsed) != 1 || parsed[0].Classification != "Lesson" || parsed[0].Topic != "task replay" ||
		parsed[0].Source != "docs/contracts/continuity.md." || parsed[0].ReviewTrigger != "Recheck when task transitions change." {
		t.Fatalf("round-trip mismatch: %+v", parsed)
	}
	if _, err := FormatMemoryEntry(MemoryEntry{Classification: "Note", Topic: "x", Claim: "y", Source: "z", ReviewTrigger: "r"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid classification accepted: %v", err)
	}

	// Verify this repository's own .wefto/memory.md parses cleanly.
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, MemoryPath))
	if err != nil {
		t.Fatal(err)
	}
	repoEntries := ParseMemoryEntries(string(raw))
	if len(repoEntries) < 3 {
		t.Fatalf("expected repository memory entries, got %d", len(repoEntries))
	}
}

func TestLegacyStateWithoutAcceptanceDigestRemainsCompatible(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "spec.md", []byte("# Spec\n"))
	put(t, dir, "app.txt", []byte("v1\n"))
	appStamp, err := w.Inspect("app.txt")
	if err != nil {
		t.Fatal(err)
	}
	legacyState := `{
  "schema_version": 1,
  "revision": 2,
  "active_task": "legacy-task",
  "tasks": [
    {
      "id": "legacy-task",
      "batch": null,
      "objective": "Legacy task without acceptance_sha256",
      "acceptance": "spec.md",
      "status": "in_progress",
      "completed": [],
      "next_action": "Finish",
      "blockers": [],
      "references": ["spec.md"],
      "evidence": [
        {
          "id": "manual",
          "command": "go test",
          "outcome": "passed",
          "tested_at": "2026-11-29T20:00:00Z",
          "inputs": [{"path": "app.txt", "sha256": "` + appStamp.SHA256() + `"}],
          "summary": "passed"
        }
      ]
    }
  ],
  "checkpoint": null,
  "next_batch": null
}
`
	put(t, dir, StatePath, []byte(legacyState))
	done, rev, err := w.FinishTask()
	if err != nil || rev != 3 || done.Status != "complete" || done.AcceptanceSHA256 != nil {
		t.Fatalf("legacy finish failed: %+v rev=%d err=%v", done, rev, err)
	}
}

func TestTaskArchiveAndHistoryDuplicateGuard(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "spec.md", []byte("# Spec\n"))
	if _, _, err := w.StartTask("t1", "First task", "spec.md"); err != nil {
		t.Fatal(err)
	}
	// Attach passing evidence and finish t1.
	st, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	specStamp, err := w.Inspect("spec.md")
	if err != nil {
		t.Fatal(err)
	}
	st.Tasks[0].Evidence = []Evidence{{
		ID:       "ev1",
		Command:  "check",
		Outcome:  "passed",
		TestedAt: "2026-11-30T12:00:00Z",
		Inputs:   []Input{{Path: "spec.md", SHA256: specStamp.SHA256()}},
		Summary:  "ok",
	}}
	st.Revision++
	if err := w.WriteState(stamp, st.Revision-1, st); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.FinishTask(); err != nil {
		t.Fatal(err)
	}

	// Starting t2 auto-archives completed t1 into .wefto/history/t1.json.
	if _, _, err := w.StartTask("t2", "Second task", "spec.md"); err != nil {
		t.Fatal(err)
	}
	stAfter, _, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if len(stAfter.Tasks) != 1 || stAfter.Tasks[0].ID != "t2" {
		t.Fatalf("expected only t2 in state.Tasks, got %+v", stAfter.Tasks)
	}
	if _, err := os.Stat(filepath.Join(dir, ".wefto", "history", "t1.json")); err != nil {
		t.Fatalf("expected archived t1.json: %v", err)
	}

	// Duplicate ID check still rejects archived task ID t1.
	stAfter.Tasks[0].Evidence = []Evidence{{
		ID:       "ev2",
		Command:  "check",
		Outcome:  "passed",
		TestedAt: "2026-11-30T12:01:00Z",
		Inputs:   []Input{{Path: "spec.md", SHA256: specStamp.SHA256()}},
		Summary:  "ok",
	}}
	stAfter.Revision++
	_, stamp2, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.WriteState(stamp2, stAfter.Revision-1, stAfter); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.FinishTask(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.StartTask("t1", "Duplicate archived ID", "spec.md"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for archived task ID, got %v", err)
	}

	// Explicit ArchiveCompletedTasks is an idempotent no-op when only active task remains.
	archived, _, err := w.ArchiveCompletedTasks()
	if err != nil || len(archived) != 0 {
		t.Fatalf("expected 0 archived when t2 is active, got %v err=%v", archived, err)
	}
}
