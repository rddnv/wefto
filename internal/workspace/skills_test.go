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

	// Apply safe consolidation: merges duplicate + supersession preserving sources & prose,
	// while leaving conflict entries untouched!
	applied, err := w.ConsolidateMemory(true)
	if err != nil || !applied.Applied || applied.AppliedCount != 2 || applied.SkippedConflicts != 1 {
		t.Fatalf("consolidate apply mismatch: %+v %v", applied, err)
	}
	appliedBytes, err := w.ReadFile(MemoryPath)
	if err != nil {
		t.Fatal(err)
	}
	appliedText := string(appliedBytes)
	if !strings.Contains(appliedText, "# Project memory") ||
		!strings.Contains(appliedText, "Source: Batch 02 test A; Batch 03 test B.") ||
		!strings.Contains(appliedText, "Source: initial design note; docs/product.md#R04.") ||
		!strings.Contains(appliedText, "Prefer strategy A for retries.") ||
		!strings.Contains(appliedText, "Prefer strategy B for retries.") {
		t.Fatalf("consolidated memory lost prose, provenance, or conflict entries:\n%s", appliedText)
	}
	if len(ParseMemoryEntries(appliedText)) != 5 {
		t.Fatalf("expected 5 entries after consolidating 2 dup + 2 supersession (7 -> 5), got %d:\n%s", len(ParseMemoryEntries(appliedText)), appliedText)
	}

	// Atomic memory add appends formatted bullet preserving existing text and rejects invalid class.
	if _, err := w.AddMemoryEntry(MemoryEntry{Classification: "Bogus", Topic: "t", Claim: "c", Source: "s", ReviewTrigger: "r"}); !errors.Is(err, ErrArgument) {
		t.Fatalf("invalid memory class accepted: %v", err)
	}
	added, err := w.AddMemoryEntry(MemoryEntry{
		Classification: "lesson",
		Topic:          "atomic writes",
		Claim:          "WriteMemory uses the workspace lock",
		Source:         "internal/workspace/write.go",
		ReviewTrigger:  "When storage lock changes",
	})
	if err != nil || added.Entry.Classification != "Lesson" || !strings.Contains(added.Line, "Source: internal/workspace/write.go.") {
		t.Fatalf("AddMemoryEntry failed: %+v %v", added, err)
	}
	finalMem, err := w.ReadFile(MemoryPath)
	if err != nil || !strings.Contains(string(finalMem), added.Line) || !strings.Contains(string(finalMem), "Prefer strategy B for retries.") {
		t.Fatalf("AddMemoryEntry did not preserve existing memory:\n%s", finalMem)
	}
}

func TestContextAndResumeIncludeBudgetedSkillsIndex(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"skills/guide", "skills/secret-desc", "skills/broken"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, dir, "spec.md", []byte("# Spec\n"))
	put(t, dir, "skills/guide/SKILL.md", []byte("---\nname: guide-skill\ndescription: Short guidance metadata\n---\nSECRET_BODY_SHOULD_NOT_BE_IN_INDEX\n"))
	put(t, dir, "skills/secret-desc/SKILL.md", []byte("---\nname: secret-skill\ndescription: API_KEY=SYNTHETIC_SKILL_DESC_SECRET\n---\nBody.\n"))
	put(t, dir, "skills/broken/SKILL.md", []byte("no frontmatter\n"))

	if _, _, err := w.StartTask("t-sk", "Use skills", "spec.md"); err != nil {
		t.Fatal(err)
	}

	exp, err := w.ExportContext(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exp.Text, "## Available skills") ||
		!strings.Contains(exp.Text, "`guide-skill` (`skills/guide/SKILL.md`): Short guidance metadata") ||
		strings.Contains(exp.Text, "SECRET_BODY_SHOULD_NOT_BE_IN_INDEX") ||
		strings.Contains(exp.Text, "SYNTHETIC_SKILL_DESC_SECRET") ||
		!strings.Contains(exp.Text, "[REDACTED]") ||
		strings.Contains(exp.Text, "broken") {
		t.Fatalf("unexpected context skills section:\n%s", exp.Text)
	}

	res, err := w.Resume()
	if err != nil || !strings.Contains(res.Handoff, "`guide-skill`") || strings.Contains(res.Handoff, "SECRET_BODY_SHOULD_NOT_BE_IN_INDEX") {
		t.Fatalf("resume handoff missing progressive skill metadata: %v\n%s", err, res.Handoff)
	}

	// Tight budget must still be strictly respected (omits skills section cleanly if needed).
	tight := len(exp.Text) - 80
	if tight < 420 {
		tight = 420
	}
	tightExp, err := w.ExportContext(&tight)
	if err != nil && !errors.Is(err, ErrBudgetTooSmall) {
		t.Fatalf("tight budget unexpected error: %v", err)
	}
	if err == nil && tightExp.Bytes > tight {
		t.Fatalf("tight budget exceeded: %d > %d", tightExp.Bytes, tight)
	}
}
