package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestContextExportDeterminismBudgetUnicodeAndSecrets(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "ext.txt", []byte("ranking budget unicode SYNTHETIC_LINK_SECRET\n"))

	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"docs", "ignored", "nested/.git"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(sub)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put(t, dir, ".gitignore", []byte("ignored/\n"))
	put(t, dir, "docs/spec.md", []byte("# Spec\n\n## Criteria\n\nUnicode line: 日本語テスト🚀✨ alpha beta gamma delta epsilon zeta eta theta.\n"))
	put(t, dir, "docs/decisions.md", []byte("# Decisions\n\nADR-001: Keep exports offline and deterministic.\n"))
	put(t, dir, "a_low.txt", []byte("Contains only ranking once.\n"))
	put(t, dir, "b_high.txt", []byte("Implements ranking and budget carefully.\nAPI_KEY=SYNTHETIC_SECRET_INLINE_12345\n-----BEGIN RSA PRIVATE KEY-----\nSECRET_KEY_BODY\n-----END RSA PRIVATE KEY-----\nSafe trailing line.\n"))
	put(t, dir, "c_tie.txt", []byte("Also discusses ranking and budget tie-breaking.\n"))
	put(t, dir, ".env", []byte("ranking budget SYNTHETIC_ENV_SECRET\n"))
	put(t, dir, "ignored/secret.txt", []byte("ranking budget SYNTHETIC_IGNORED_SECRET\n"))
	put(t, dir, "bin.dat", append([]byte("ranking budget SYNTHETIC_BIN_SECRET"), 0x00, 0x01))
	put(t, dir, "nested/match.txt", []byte("ranking budget SYNTHETIC_NESTED_SECRET\n"))
	if err := os.Symlink(filepath.Join(outside, "ext.txt"), filepath.Join(dir, "linked.txt")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := w.StartTask("t-ctx", "Build deterministic ranking and budget export", "docs/spec.md#criteria"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.AdvanceTask("06.a", "Verify UTF-8 boundary trimming and secret exclusion"); err != nil {
		t.Fatal(err)
	}

	// 1. Generous budget: check tier ordering, tie-breaking, and secret exclusion.
	full, err := w.ExportContext(nil)
	if err != nil {
		t.Fatal(err)
	}
	if full.Bytes != len(full.Text) || full.Bytes > full.BudgetBytes || !utf8.ValidString(full.Text) || !strings.HasSuffix(full.Text, "\n") {
		t.Fatalf("invalid full export metadata: bytes=%d len=%d budget=%d", full.Bytes, len(full.Text), full.BudgetBytes)
	}
	for _, secret := range []string{
		"SYNTHETIC_SECRET_INLINE_12345",
		"SECRET_KEY_BODY",
		"SYNTHETIC_ENV_SECRET",
		"SYNTHETIC_IGNORED_SECRET",
		"SYNTHETIC_BIN_SECRET",
		"SYNTHETIC_LINK_SECRET",
		"SYNTHETIC_NESTED_SECRET",
	} {
		if strings.Contains(full.Text, secret) {
			t.Fatalf("synthetic secret leaked into export: %s", secret)
		}
	}
	// Verify ranking order: docs/spec.md (tier 1) < b_high.txt (tier 3, 2 words) < c_tie.txt (tier 3, 2 words, later path) < a_low.txt (tier 3, 1 word).
	idxSpec := strings.Index(full.Text, "### `docs/spec.md`")
	idxHigh := strings.Index(full.Text, "### `b_high.txt`")
	idxTie := strings.Index(full.Text, "### `c_tie.txt`")
	idxLow := strings.Index(full.Text, "### `a_low.txt`")
	if idxSpec < 0 || idxHigh < 0 || idxTie < 0 || idxLow < 0 || !(idxSpec < idxHigh && idxHigh < idxTie && idxTie < idxLow) {
		t.Fatalf("unexpected ranking order: spec=%d high=%d tie=%d low=%d\n%s", idxSpec, idxHigh, idxTie, idxLow, full.Text)
	}

	// 2. Tight small budget: export twice and verify byte-for-byte determinism,
	// valid UTF-8 truncation, preserved objective/next action, and omission count.
	tight := idxSpec + 115 // cuts right into the Unicode excerpt
	first, err := w.ExportContext(&tight)
	if err != nil {
		t.Fatalf("tight export (%d): %v", tight, err)
	}
	second, err := w.ExportContext(&tight)
	if err != nil {
		t.Fatalf("second tight export: %v", err)
	}
	if first != second {
		t.Fatalf("exports were not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", first.Text, second.Text)
	}
	if first.Bytes != len(first.Text) || first.Bytes > tight || !utf8.ValidString(first.Text) || !strings.HasSuffix(first.Text, "\n") {
		t.Fatalf("tight budget violated: bytes=%d budget=%d validUTF8=%v", first.Bytes, tight, utf8.ValidString(first.Text))
	}
	if first.OmittedCount == 0 || !strings.Contains(first.Text, fmt.Sprintf("Omitted excerpts: %d\n", first.OmittedCount)) {
		t.Fatalf("expected non-zero omission count in footer: omitted=%d\n%s", first.OmittedCount, first.Text)
	}
	if !strings.Contains(first.Text, "Build deterministic ranking and budget export") ||
		!strings.Contains(first.Text, "Verify UTF-8 boundary trimming and secret exclusion") {
		t.Fatalf("required objective or next action missing:\n%s", first.Text)
	}

	// 3. Impossible minimum budget returns ErrBudgetTooSmall.
	tiny := 32
	if _, err := w.ExportContext(&tiny); !errors.Is(err, ErrBudgetTooSmall) {
		t.Fatalf("expected ErrBudgetTooSmall for %d bytes, got %v", tiny, err)
	}
}

func TestContextExportSharedWithResumeAndNonGit(t *testing.T) {
	for _, withGit := range []bool{false, true} {
		name := "non-git"
		if withGit {
			name = "git"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if withGit {
				runFixtureGit(t, dir, "init", "--template=")
			}
			w := openFixture(t, dir)
			if _, err := w.Init(false); err != nil {
				t.Fatal(err)
			}
			put(t, dir, "spec.md", []byte("# Spec\n\nOffline handoff criteria.\n"))
			put(t, dir, "work.go", []byte("package work\n// handoff implementation\n"))
			if withGit {
				runFixtureGit(t, dir, "add", "spec.md", "work.go")
				runFixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "init")
			}
			if _, _, err := w.StartTask("t-handoff", "Offline handoff test", "spec.md"); err != nil {
				t.Fatal(err)
			}
			next := "Continue offline in a fresh session"
			if _, _, err := w.SaveCheckpoint(&next); err != nil {
				t.Fatal(err)
			}
			put(t, dir, "work.go", []byte("package work\n// modified offline\n"))

			// Reopen fresh handle to simulate a fresh session / agent switch.
			fresh := openFixture(t, dir)
			exp, err := fresh.ExportContext(nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := fresh.Resume()
			if err != nil {
				t.Fatal(err)
			}
			if exp.Text != res.Handoff {
				t.Fatalf("resume handoff differs from context export:\n--- export ---\n%s\n--- resume ---\n%s", exp.Text, res.Handoff)
			}
			if !strings.Contains(exp.Text, "Continue offline in a fresh session") || !strings.Contains(exp.Text, "### `spec.md`") {
				t.Fatalf("missing required handoff content:\n%s", exp.Text)
			}
			if withGit && !strings.Contains(exp.Text, "### `work.go`") {
				t.Fatalf("modified git file missing from handoff:\n%s", exp.Text)
			}
		})
	}
}
