package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUpdateCleanTemplateConflictAndIdempotence(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}

	// Already current workspace yields an empty plan.
	res, err := w.Update(false)
	if err != nil || len(res.Changes) != 0 || len(res.Conflicts) != 0 || res.Applied {
		t.Fatalf("current workspace preview: %+v %v", res, err)
	}

	// Seed an older clean managed AGENTS.md baseline.
	oldAgents := []byte("# Old project instructions\n\nLegacy template.\n")
	oldSum := digest(oldAgents)
	put(t, dir, "AGENTS.md", oldAgents)
	records, err := w.ReadRecords()
	if err != nil {
		t.Fatal(err)
	}
	records.Manifest.Files["AGENTS.md"] = Ownership{Kind: "managed", Baseline: &oldSum}
	manifestBytes, err := initialJSON(records.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, ManifestPath, manifestBytes)

	// Preview describes exact changes without mutating.
	preview, err := w.Update(false)
	if err != nil || preview.Applied || len(preview.Changes) != 2 || preview.Changes[0].Path != "AGENTS.md" || preview.Changes[1].Path != ManifestPath {
		t.Fatalf("template update preview: %+v %v", preview, err)
	}
	got, _ := w.ReadFile("AGENTS.md")
	if !bytes.Equal(got, oldAgents) {
		t.Fatal("preview mutated AGENTS.md")
	}

	// Apply updates AGENTS.md and manifest baseline cleanly.
	applied, err := w.Update(true)
	if err != nil || !applied.Applied || len(applied.Changes) != 2 {
		t.Fatalf("template update apply: %+v %v", applied, err)
	}
	got, _ = w.ReadFile("AGENTS.md")
	if string(got) != initialAgents {
		t.Fatalf("updated AGENTS.md mismatch: %q", got)
	}

	// Repeat update becomes a no-op.
	again, err := w.Update(true)
	if err != nil || again.Applied || len(again.Changes) != 0 || len(again.Conflicts) != 0 {
		t.Fatalf("repeat update should be no-op: %+v %v", again, err)
	}

	// Local user edit to a managed template causes ErrConflict and preserves edits byte-for-byte.
	userEdit := []byte("# Custom user instructions\n\nDo not overwrite.\n")
	put(t, dir, "AGENTS.md", userEdit)
	conflictRes, err := w.Update(true)
	if !errors.Is(err, ErrConflict) || !slices.Contains(conflictRes.Conflicts, "AGENTS.md") || conflictRes.Applied {
		t.Fatalf("user edit should conflict: %+v %v", conflictRes, err)
	}
	got, _ = w.ReadFile("AGENTS.md")
	if !bytes.Equal(got, userEdit) {
		t.Fatalf("user edit was overwritten: %q", got)
	}
}

func TestUpdateV0MigrationAndUnsupportedVersions(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, ".wefto"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "AGENTS.md", []byte("# Custom AGENTS\n"))
	put(t, dir, "README.md", []byte("# Custom README\n"))
	put(t, dir, MemoryPath, []byte("# Memory\n\n- **Verified fact · legacy.** Retained.\n"))
	put(t, dir, ConfigPath, []byte("schema_version: 0\ncontext_budget_bytes: 8192\nstack_overrides:\n  languages: [Go]\n"))
	put(t, dir, StatePath, []byte(`{"schema_version":0,"revision":3,"tasks":[]}`+"\n"))
	put(t, dir, ManifestPath, []byte(`{"schema_version":0,"formats":{"config":0,"state":0,"memory":0},"files":{"AGENTS.md":{"ownership":"project"},"README.md":{"ownership":"project"},".wefto/config.yaml":{"ownership":"project"},".wefto/state.json":{"ownership":"project"},".wefto/memory.md":{"ownership":"project"},".wefto/manifest.json":{"ownership":"project"}}}`+"\n"))

	// Preview plans v0 -> v1 migration without modifying files.
	preview, err := w.Update(false)
	if err != nil || preview.Applied || len(preview.Changes) != 3 {
		t.Fatalf("v0 preview: %+v %v", preview, err)
	}
	applied, err := w.Update(true)
	if err != nil || !applied.Applied || len(applied.Changes) != 3 {
		t.Fatalf("v0 apply: %+v %v", applied, err)
	}

	// Verify migrated v1 records preserved user config and revision.
	records, err := w.ReadRecords()
	if err != nil || records.Config.Version != 1 || records.Config.BudgetBytes != 8192 ||
		!slices.Equal(records.Config.Overrides["languages"], []string{"Go"}) || records.State.Revision != 3 {
		t.Fatalf("migrated records lost user data: %+v %v", records, err)
	}

	// Unsupported future schema version v2 fails with ErrVersion and preserves bytes untouched.
	v2Cfg := []byte("schema_version: 2\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations: []\n")
	put(t, dir, ConfigPath, v2Cfg)
	if _, err := w.Update(true); !errors.Is(err, ErrVersion) {
		t.Fatalf("expected ErrVersion on v2 config, got %v", err)
	}
	gotCfg, _ := w.ReadFile(ConfigPath)
	if !bytes.Equal(gotCfg, v2Cfg) {
		t.Fatal("v2 config bytes were altered")
	}
}

func TestUpdateInterruptionRecoveryAndUnknownJournal(t *testing.T) {
	// Interrupt update at multiple persistence boundaries, verify replay or rollback,
	// and verify repeat update finishes cleanly.
	for _, stopAt := range []string{"journal synced", "destination published", "step recorded"} {
		t.Run(stopAt, func(t *testing.T) {
			dir := t.TempDir()
			w := openFixture(t, dir)
			if _, err := w.Init(false); err != nil {
				t.Fatal(err)
			}
			oldAgents := []byte("# Old template\n")
			oldSum := digest(oldAgents)
			put(t, dir, "AGENTS.md", oldAgents)
			records, err := w.ReadRecords()
			if err != nil {
				t.Fatal(err)
			}
			records.Manifest.Files["AGENTS.md"] = Ownership{Kind: "managed", Baseline: &oldSum}
			mBytes, err := initialJSON(records.Manifest)
			if err != nil {
				t.Fatal(err)
			}
			put(t, dir, ManifestPath, mBytes)

			w.fault = func(boundary string) error {
				if boundary == stopAt {
					return interrupted
				}
				return nil
			}
			if _, err := w.Update(true); !errors.Is(err, interrupted) {
				t.Fatalf("expected fault at %s, got %v", stopAt, err)
			}

			// Preview refuses while journal is pending without mutating.
			reopen := openFixture(t, dir)
			if res, err := reopen.Update(false); !errors.Is(err, ErrRecovery) || !slices.Contains(res.Conflicts, transactionDir) {
				t.Fatalf("preview with pending journal: %+v %v", res, err)
			}

			// Apply recovers (either finishes or rolls back safely).
			res, err := reopen.Update(true)
			if errors.Is(err, ErrRolledBack) {
				// Rolled back safely -> retry apply succeeds!
				res, err = reopen.Update(true)
			}
			if err != nil || !res.Applied {
				t.Fatalf("recovery at %s failed: %+v %v", stopAt, res, err)
			}
			got, err := reopen.ReadFile("AGENTS.md")
			if err != nil || string(got) != initialAgents {
				t.Fatalf("recovered AGENTS.md mismatch: %q %v", got, err)
			}
			// Repeat update is now a no-op.
			again, err := reopen.Update(true)
			if err != nil || len(again.Changes) != 0 || again.Applied {
				t.Fatalf("post-recovery repeat update: %+v %v", again, err)
			}
		})
	}

	// Unrecognized foreign transaction directory is rejected with ErrRecovery and retained.
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, transactionDir), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, transactionDir+"/journal.json", []byte(`{"schema_version":1,"operation":"unknown-op","entries":[]}`+"\n"))
	if res, err := w.Update(true); !errors.Is(err, ErrRecovery) || !slices.Contains(res.Conflicts, transactionDir) {
		t.Fatalf("unknown journal should conflict: %+v %v", res, err)
	}
}
