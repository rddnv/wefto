package workspace

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

var interrupted = errors.New("injected interruption")

func TestConcurrentStateWriters(t *testing.T) {
	w, dir := newFixture(t)
	other := openFixture(t, dir)
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	revision := next.Revision
	next.Revision++
	results := make(chan error, 2)
	for _, writer := range []*Workspace{w, other} {
		go func() { results <- writer.WriteState(stamp, revision, next) }()
	}
	passed, conflicts := 0, 0
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			passed++
		case errors.Is(err, ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected write error: %v", err)
		}
	}
	actual, _, err := w.ReadState()
	if passed != 1 || conflicts != 1 || err != nil || actual.Revision != revision+1 {
		t.Fatalf("passed %d conflicts %d revision %d error %v", passed, conflicts, actual.Revision, err)
	}
}

func TestStateWriteRefusesExternalEdit(t *testing.T) {
	w, dir := newFixture(t)
	state, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	state.Revision++
	external := append(fixture(t, StatePath), ' ')
	w.fault = func(step string) error {
		if step == "temporary file synced" {
			put(t, dir, StatePath, external)
		}
		return nil
	}
	if err := w.WriteState(stamp, state.Revision-1, state); !errors.Is(err, ErrConflict) {
		t.Fatalf("write over external edit: %v", err)
	}
	actual, err := w.ReadFile(StatePath)
	if err != nil || !bytes.Equal(actual, external) {
		t.Fatalf("external edit lost: %v", err)
	}
}

func TestUnknownRecordsRemainUntouched(t *testing.T) {
	w, dir := newFixture(t)
	external := bytes.Replace(fixture(t, StatePath), []byte("{"), []byte("{\"unknown\": 123,"), 1)
	put(t, dir, StatePath, external)
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	next.Revision++
	if err := w.WriteState(stamp, next.Revision-1, next); !errors.Is(err, ErrUnknown) {
		t.Fatalf("write of unknown fields: %v", err)
	}
	actual, err := w.ReadFile(StatePath)
	if err != nil || !bytes.Equal(actual, external) {
		t.Fatalf("unknown fields lost: %v", err)
	}
}

func updatePlan(t *testing.T, w *Workspace) []Change {
	t.Helper()
	data := fixture(t, ConfigPath)
	newData := bytes.Replace(data, []byte("16384"), []byte("2048"), 1)
	stamp, err := w.Inspect(ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	return []Change{{ConfigPath, stamp, newData}, {".wefto/new.md", Stamp{}, []byte("new document\n")}}
}

func TestTransactionPersistenceBoundaries(t *testing.T) {
	stepCount := 0
	{
		w, _ := newFixture(t)
		w.fault = func(string) error { stepCount++; return nil }
		if err := w.Apply("test-update", updatePlan(t, w)); err != nil {
			t.Fatal(err)
		}
	}
	for index := 1; index <= stepCount; index++ {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			w, dir := newFixture(t)
			changes := updatePlan(t, w)
			steps, boundary := 0, ""
			w.fault = func(name string) error {
				steps++
				if steps == index {
					boundary = name
					return interrupted
				}
				return nil
			}
			if err := w.Apply("test-update", changes); !errors.Is(err, interrupted) {
				t.Fatalf("boundary %d %q: %v", steps, boundary, err)
			}
			reopened := openFixture(t, dir)
			pending, err := reopened.Pending()
			switch {
			case errors.Is(err, fs.ErrNotExist) && !errors.Is(err, ErrRecovery):
				// Failure reported after cleanup. Both files must be present.
			case errors.Is(err, ErrRecovery):
				// Before a complete journal, no publication is permitted.
				actual, readErr := reopened.ReadFile(ConfigPath)
				if readErr != nil || !bytes.Equal(actual, fixture(t, ConfigPath)) {
					t.Fatalf("original lost at %q: %v", boundary, readErr)
				}
				if _, err := reopened.ReadFile(".wefto/new.md"); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("uncommitted file appeared at %q: %v", boundary, err)
				}
				return
			case err != nil:
				t.Fatalf("pending at %q: %v", boundary, err)
			default:
				if !sameIntent(pending, PlanIntent("test-update", changes)) {
					t.Fatalf("unexpected journal intent at %q", boundary)
				}
				if err := reopened.Recover(PlanIntent("test-update", changes)); err != nil {
					t.Fatalf("recover %q: %v", boundary, err)
				}
			}
			for _, c := range changes {
				actual, err := reopened.ReadFile(c.Path)
				if err != nil || !bytes.Equal(actual, c.After) {
					t.Errorf("%s at %q: %v", c.Path, boundary, err)
				}
			}
		})
	}
}

func TestRollbackAndConflictingRecovery(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "rollback"
		if external {
			name = "external change"
		}
		t.Run(name, func(t *testing.T) {
			w, dir := newFixture(t)
			changes := updatePlan(t, w)
			w.fault = func(name string) error {
				if name == "step recorded" {
					return interrupted
				}
				return nil
			}
			if err := w.Apply("test-update", changes); !errors.Is(err, interrupted) {
				t.Fatal(err)
			}
			intent := PlanIntent("test-update", changes)
			reopened := openFixture(t, dir)
			wrong := intent
			wrong.Operation = "different"
			if err := reopened.Recover(wrong); !errors.Is(err, ErrConflict) {
				t.Fatalf("unexpected recovery authorization: %v", err)
			}
			if err := os.Remove(filepath.Join(dir, transactionDir, "new-001")); err != nil {
				t.Fatal(err)
			}
			want := fixture(t, ConfigPath)
			result := ErrRolledBack
			if external {
				want = []byte("external change")
				put(t, dir, ConfigPath, want)
				result = ErrConflict
			}
			if err := reopened.Recover(intent); !errors.Is(err, result) {
				t.Fatalf("expected %v: %v", result, err)
			}
			config, err := reopened.ReadFile(ConfigPath)
			if err != nil || !bytes.Equal(want, config) {
				t.Fatalf("config not preserved: %v", err)
			}
			if external {
				if _, err := reopened.Pending(); err != nil {
					t.Fatalf("conflicting journal not retained: %v", err)
				}
			}
		})
	}
}

func TestBootstrapNoClobberAndManifestLast(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	put(t, dir, "README.md", []byte("user content\n"))
	manifest := fixture(t, ManifestPath)
	state := []byte("{\"schema_version\":1,\"revision\":1,\"active_task\":null,\"tasks\":[],\"checkpoint\":null,\"next_batch\":null}")
	batch := []Change{
		{ManifestPath, Stamp{}, manifest},
		{ConfigPath, Stamp{}, fixture(t, ConfigPath)},
		{StatePath, Stamp{}, state},
		{MemoryPath, Stamp{}, fixture(t, MemoryPath)},
		{"AGENTS.md", Stamp{}, []byte("agent navigation\n")},
	}
	collision := append(append([]Change{}, batch...), Change{"README.md", Stamp{}, []byte("clobber")})
	if err := w.Apply("bootstrap", collision); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected collision: %v", err)
	}
	if _, err := w.ReadFile(ManifestPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("partial bootstrap: %v", err)
	}
	w.fault = func(name string) error {
		if name == "step recorded" {
			return interrupted
		}
		return nil
	}
	if err := w.Apply("bootstrap", batch); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	if _, err := w.ReadFile(ManifestPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("manifest published too early: %v", err)
	}
	reopened := openFixture(t, dir)
	if err := reopened.Recover(PlanIntent("bootstrap", batch)); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ReadRecords(); err != nil {
		t.Fatal(err)
	}
	readme, err := reopened.ReadFile("README.md")
	if err != nil || string(readme) != "user content\n" {
		t.Fatalf("user content lost: %v", err)
	}
}

func TestProcessInterruptionReleasesLock(t *testing.T) {
	w, dir := newFixture(t)
	changes := updatePlan(t, w)
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkspaceChild$")
	cmd.Env = append(os.Environ(), "WEFTO_CRASH_FIXTURE="+dir)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 37 {
		t.Fatalf("child did not reach crash boundary: %v %s", err, output)
	}
	if err := w.Recover(PlanIntent("test-update", changes)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.ReadState(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceChild(t *testing.T) {
	dir := os.Getenv("WEFTO_CRASH_FIXTURE")
	if dir == "" {
		return
	}
	w := openFixture(t, dir)
	w.fault = func(name string) error {
		if name == "destination published" {
			os.Exit(37)
		}
		return nil
	}
	t.Fatal(w.Apply("test-update", updatePlan(t, w)))
}

func TestWritePreservesPermissionsAndHardLink(t *testing.T) {
	w, dir := newFixture(t)
	original := filepath.Join(dir, filepath.FromSlash(StatePath))
	alias := filepath.Join(dir, "original-state-copy")
	if err := os.Link(original, alias); err != nil {
		t.Fatal(err)
	}
	beforeInfo, err := os.Stat(original)
	if err != nil {
		t.Fatal(err)
	}
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	next.Revision++
	if err := w.WriteState(stamp, next.Revision-1, next); err != nil {
		t.Fatal(err)
	}
	currentInfo, err := os.Stat(original)
	if err != nil || currentInfo.Mode().Perm() != beforeInfo.Mode().Perm() || os.SameFile(beforeInfo, currentInfo) {
		t.Fatalf("replacement or permissions are wrong: %v", err)
	}
	current, err := os.ReadFile(alias)
	if err != nil || !bytes.Equal(current, fixture(t, StatePath)) {
		t.Fatalf("hard link was edited in place: %v", err)
	}
}

func TestTransactionRefusesProjectOwnedFiles(t *testing.T) {
	w, dir := newFixture(t)
	owned := []byte("existing user instructions")
	put(t, dir, "AGENTS.md", owned)
	before, err := w.Inspect("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Apply("test-update", []Change{{"AGENTS.md", before, []byte("replacement")}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("project-owned file overwritten: %v", err)
	}
	data, err := w.ReadFile("AGENTS.md")
	if err != nil || !bytes.Equal(data, owned) {
		t.Fatalf("project-owned file changed: %v", err)
	}
	if _, err := w.Pending(); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("refused plan left artifacts: %v", err)
	}
}
