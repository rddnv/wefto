package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSkillDiscoveryActivationAndSecurity(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "SKILL.md", []byte("---\nname: escaped\ndescription: Outside skill\n---\nOutside body.\n"))

	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{
		"skills/clean/references",
		"skills/clean/scripts",
		"skills/malformed",
		"skills/dup-a",
		".agents/skills/dup-b",
		"skills/linked-file",
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0700); err != nil {
			t.Fatal(err)
		}
	}

	put(t, dir, "skills/clean/SKILL.md", []byte("---\nname: clean-skill\ndescription: Standard skill fixture\n---\n# Instructions\n\nFollow steps carefully.\nAPI_KEY=SKILL_SYNTHETIC_SECRET\n"))
	put(t, dir, "skills/clean/references/guide.md", []byte("# Reference guide\n"))
	put(t, dir, "skills/clean/scripts/run.sh", []byte("#!/bin/sh\ntouch EXECUTED_SCRIPT\n"))
	put(t, dir, "skills/malformed/SKILL.md", []byte("---\nname: &a bad\ndescription: *a\n---\nBody.\n"))
	put(t, dir, "skills/dup-a/SKILL.md", []byte("---\nname: duplicate-skill\ndescription: First copy\n---\nFirst.\n"))
	put(t, dir, ".agents/skills/dup-b/SKILL.md", []byte("---\nname: duplicate-skill\ndescription: Second copy\n---\nSecond.\n"))
	if err := os.Symlink(outside, filepath.Join(dir, "skills", "linked-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "SKILL.md"), filepath.Join(dir, "skills", "linked-file", "SKILL.md")); err != nil {
		t.Fatal(err)
	}

	disc, err := w.DiscoverSkills()
	if err != nil {
		t.Fatal(err)
	}
	// Clean skill + 2 duplicate-skill entries discovered; malformed & symlinks rejected with warnings.
	if len(disc.Skills) != 3 {
		t.Fatalf("expected 3 discovered skills, got %+v (warnings=%v)", disc.Skills, disc.Warnings)
	}
	if !slices.ContainsFunc(disc.Warnings, func(s string) bool { return strings.Contains(s, "Duplicate skill name") }) ||
		!slices.ContainsFunc(disc.Warnings, func(s string) bool { return strings.Contains(s, "Refused symlinked") }) ||
		!slices.ContainsFunc(disc.Warnings, func(s string) bool {
			return strings.Contains(s, "malformed") || strings.Contains(s, "invalid skill metadata")
		}) {
		t.Fatalf("expected duplicate, symlink, and malformed warnings, got %+v", disc.Warnings)
	}

	// Activating clean-skill loads quoted untrusted instructions, filters secrets, lists references/scripts, and runs nothing.
	act, err := w.ActivateSkill("clean-skill")
	if err != nil || act.TrustLevel != "untrusted" || act.Dir != "skills/clean" ||
		!slices.Equal(act.References, []string{"skills/clean/references/guide.md"}) ||
		!slices.Equal(act.BundledScripts, []string{"skills/clean/scripts/run.sh"}) {
		t.Fatalf("activate clean-skill: %+v %v", act, err)
	}
	if !strings.Contains(act.Instructions, "> Follow steps carefully.") || strings.Contains(act.Instructions, "SKILL_SYNTHETIC_SECRET") {
		t.Fatalf("instructions not quoted or secret leaked: %q", act.Instructions)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "clean", "scripts", "EXECUTED_SCRIPT")); !os.IsNotExist(err) {
		t.Fatal("bundled skill script was executed")
	}

	// Activating duplicate skill returns ErrConflict.
	if _, err := w.ActivateSkill("duplicate-skill"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate skill activation: got %v, want ErrConflict", err)
	}
	// Activating missing skill returns ErrNotFound.
	if _, err := w.ActivateSkill("nonexistent-skill"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing skill activation: got %v, want ErrNotFound", err)
	}
}

func TestMemoryConsolidationPreview(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	mem := `# Project memory

- **Verified fact · unique topic.** Always keep backups local. Source: docs/security.md. Review: Never.
- **Lesson · dup topic.** Check path boundaries before writes. Source: Batch 02 test A. Review: On storage edit.
- **Lesson · dup topic.** Check path boundaries before writes. Source: Batch 03 test B. Review: On storage edit.
- **Assumption · auth assumption.** Local token cache expires hourly. Source: initial design note. Review: When auth is implemented.
- **Verified fact · auth assumption.** Local token cache is not used offline. Source: docs/product.md#R04. Review: On adapter change.
- **Lesson · conflict topic.** Prefer strategy A for retries. Source: run 1. Review: On retry change.
- **Lesson · conflict topic.** Prefer strategy B for retries. Source: run 2. Review: On retry change.
`
	put(t, dir, MemoryPath, []byte(mem))

	preview, err := w.PreviewMemoryConsolidation()
	if err != nil {
		t.Fatal(err)
	}
	if preview.TotalEntries != 7 || preview.UnchangedCount != 1 || len(preview.Proposals) != 3 || !preview.ProtectedPreserved {
		t.Fatalf("unexpected consolidation preview: %+v", preview)
	}
	byKind := map[string]ConsolidationProposal{}
	for _, p := range preview.Proposals {
		byKind[p.Kind] = p
	}
	dup, ok := byKind["duplicate"]
	if !ok || dup.ProposedEntry == nil || len(dup.PreservedSources) != 2 || !dup.RequiresReview {
		t.Fatalf("duplicate proposal mismatch: %+v", dup)
	}
	sup, ok := byKind["supersession"]
	if !ok || sup.ProposedEntry == nil || sup.ProposedEntry.Classification != "Verified fact" || len(sup.PreservedSources) != 2 {
		t.Fatalf("supersession proposal mismatch: %+v", sup)
	}
	conf, ok := byKind["conflict"]
	if !ok || conf.ProposedEntry != nil || len(conf.PreservedSources) != 2 || !conf.RequiresReview {
		t.Fatalf("conflict proposal mismatch: %+v", conf)
	}

	// Verify read-only preview left .wefto/memory.md byte-for-byte unchanged.
	after, err := w.ReadFile(MemoryPath)
	if err != nil || !bytes.Equal(after, []byte(mem)) {
		t.Fatalf("consolidation preview mutated memory.md: %v", err)
	}
}
