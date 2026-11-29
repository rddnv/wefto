package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCompatSyncOwnershipSymlinksAndUpdateIntegration(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)

	// 1. Default init remains strictly 6 files with zero compatibility pointers.
	initRes, err := w.Init(false)
	if err != nil || len(initRes.Created) != 6 {
		t.Fatalf("default init should create strictly 6 files: %+v %v", initRes, err)
	}
	for _, p := range []string{"CLAUDE.md", ".github/copilot-instructions.md", ".cursor/rules/wefto.mdc"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("default init unexpectedly created %s", p)
		}
	}

	// 2. Reject unknown tool names.
	if _, err := w.SyncCompat([]string{"unknown-agent"}, false); !errors.Is(err, ErrArgument) {
		t.Fatalf("unknown tool accepted: %v", err)
	}

	// 3. Pre-existing custom CLAUDE.md is preserved byte-for-byte with project ownership.
	customClaude := []byte("# Custom Claude instructions\nKeep my text.\n")
	put(t, dir, "CLAUDE.md", customClaude)

	// Dry-run previews without creating directories or files.
	dryRes, err := w.SyncCompat([]string{"claude", "copilot", "cursor"}, true)
	if err != nil || !dryRes.DryRun || !slices.Equal(dryRes.Preserved, []string{"CLAUDE.md"}) ||
		!slices.Equal(dryRes.Created, []string{".cursor/rules/wefto.mdc", ".github/copilot-instructions.md"}) {
		t.Fatalf("compat dry-run mismatch: %+v %v", dryRes, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run created .github directory")
	}

	// Apply sync creates copilot and cursor pointers as managed and marks CLAUDE.md project-owned.
	res, err := w.SyncCompat([]string{"claude", "copilot", "cursor"}, false)
	if err != nil || res.DryRun || !slices.Equal(res.Preserved, []string{"CLAUDE.md"}) ||
		!slices.Equal(res.Created, []string{".cursor/rules/wefto.mdc", ".github/copilot-instructions.md"}) {
		t.Fatalf("compat apply mismatch: %+v %v", res, err)
	}
	gotClaude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil || string(gotClaude) != string(customClaude) {
		t.Fatalf("custom CLAUDE.md was altered: %q %v", gotClaude, err)
	}
	gotCopilot, err := os.ReadFile(filepath.Join(dir, ".github", "copilot-instructions.md"))
	if err != nil || !strings.Contains(string(gotCopilot), "../AGENTS.md") || !strings.Contains(string(gotCopilot), "../.wefto/state.json") {
		t.Fatalf("copilot pointer missing canonical refs: %q %v", gotCopilot, err)
	}
	records, err := w.ReadRecords()
	if err != nil {
		t.Fatal(err)
	}
	if records.Manifest.Files["CLAUDE.md"].Kind != "project" ||
		records.Manifest.Files[".github/copilot-instructions.md"].Kind != "managed" ||
		records.Manifest.Files[".cursor/rules/wefto.mdc"].Kind != "managed" {
		t.Fatalf("unexpected manifest ownership: %+v", records.Manifest.Files)
	}

	// Doctor passes cleanly on workspace with managed compatibility pointers.
	if _, err := w.Doctor(); err != nil {
		t.Fatalf("doctor failed after compat sync: %v", err)
	}

	// 4. Update safely upgrades an older clean managed pointer, and flags a user-edited pointer as conflict.
	oldPtr := []byte("# Old Copilot pointer\n")
	put(t, dir, ".github/copilot-instructions.md", oldPtr)
	oldSum := digest(oldPtr)
	records.Manifest.Files[".github/copilot-instructions.md"] = Ownership{Kind: "managed", Baseline: &oldSum}
	rawManifest, err := json.MarshalIndent(records.Manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, ManifestPath, append(rawManifest, '\n'))

	updPreview, err := w.Update(false)
	if err != nil || updPreview.Applied || len(updPreview.Changes) == 0 {
		t.Fatalf("update preview for managed pointer: %+v %v", updPreview, err)
	}
	updApplied, err := w.Update(true)
	if err != nil || !updApplied.Applied {
		t.Fatalf("update apply for managed pointer: %+v %v", updApplied, err)
	}
	refreshed, err := os.ReadFile(filepath.Join(dir, ".github", "copilot-instructions.md"))
	if err != nil || !strings.Contains(string(refreshed), "../AGENTS.md") {
		t.Fatalf("managed pointer was not refreshed by update: %q %v", refreshed, err)
	}

	// User-edited managed pointer -> update reports conflict and preserves user edit.
	editedCursor := []byte("# User customized cursor rule\n")
	put(t, dir, ".cursor/rules/wefto.mdc", editedCursor)
	updConflict, err := w.Update(true)
	if !errors.Is(err, ErrConflict) || !slices.Contains(updConflict.Conflicts, ".cursor/rules/wefto.mdc") {
		t.Fatalf("expected update conflict on edited managed pointer: %+v %v", updConflict, err)
	}
	afterCursor, err := os.ReadFile(filepath.Join(dir, ".cursor/rules/wefto.mdc"))
	if err != nil || string(afterCursor) != string(editedCursor) {
		t.Fatalf("edited managed pointer was overwritten: %q %v", afterCursor, err)
	}

	// 5. Symlinked parent directory is refused safely.
	if runtime.GOOS != "windows" {
		symDir := t.TempDir()
		outside := t.TempDir()
		ws := openFixture(t, symDir)
		if _, err := ws.Init(false); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(symDir, ".github")); err != nil {
			t.Fatal(err)
		}
		symRes, err := ws.SyncCompat([]string{"copilot"}, false)
		if !errors.Is(err, ErrUnsafePath) || !slices.Contains(symRes.Conflicts, ".github/copilot-instructions.md") {
			t.Fatalf("symlink parent was not refused: %+v %v", symRes, err)
		}
	}
}
