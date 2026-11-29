package workspace

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestInitFreshPreviewAndRerun(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	preview, err := w.Init(true)
	want := []string{ConfigPath, ManifestPath, MemoryPath, StatePath, "AGENTS.md", "README.md"}
	if err != nil || !preview.DryRun || !slices.Equal(preview.Created, want) || len(preview.Stack) != 0 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("preview mutated workspace: %v %v", entries, err)
	}
	applied, err := w.Init(false)
	preview.DryRun = false
	if err != nil || !reflect.DeepEqual(applied, preview) {
		t.Fatalf("apply differs from preview: %+v %v", applied, err)
	}
	records, err := w.ReadRecords()
	if err != nil || records.State.Revision != 1 || len(records.State.Tasks) != 0 || records.State.ActiveTask != nil {
		t.Fatalf("initial records: %+v %v", records, err)
	}
	var paths []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		paths = append(paths, filepath.ToSlash(rel))
		return err
	})
	if err != nil || !slices.Equal(paths, want) {
		t.Fatalf("persistent files: %v %v", paths, err)
	}
	before := map[string]Stamp{}
	for _, path := range want {
		stamp, err := w.Inspect(path)
		if err != nil || stamp.info == nil {
			t.Fatalf("inspect %s: %v", path, err)
		}
		before[path] = stamp
		owner := records.Manifest.Files[path]
		if slices.Contains(projectDocs, path) {
			if owner.Kind != "managed" || owner.Baseline == nil || *owner.Baseline != stamp.SHA256() {
				t.Errorf("template ownership for %s: %+v", path, owner)
			}
		} else if owner.Kind != "project" {
			t.Errorf("record ownership for %s: %+v", path, owner)
		}
	}
	result, err := w.Init(false)
	if err != nil || len(result.Created) != 0 || !slices.Equal(result.Preserved, want) {
		t.Fatalf("rerun: %+v %v", result, err)
	}
	for path, expected := range before {
		stamp, err := w.Inspect(path)
		if err != nil || !expected.matches(stamp) {
			t.Errorf("rerun changed %s: %v", path, err)
		}
	}
}

func TestInitAdoptsReadOnlyDocs(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	for _, path := range projectDocs {
		name := filepath.Join(dir, path)
		put(t, dir, path, []byte("Original "+path+"\r\n"))
		if err := os.Chmod(name, 0400); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(name, 0600) })
	}
	before := map[string]Stamp{}
	for _, path := range projectDocs {
		stamp, err := w.Inspect(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = stamp
	}
	out, err := w.Init(false)
	if err != nil || len(out.Created) != 4 || !slices.Equal(out.Preserved, projectDocs) || len(out.Advice) != 2 {
		t.Fatalf("adoption: %+v %v", out, err)
	}
	records, err := w.ReadRecords()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range projectDocs {
		stamp, err := w.Inspect(path)
		owner := records.Manifest.Files[path]
		if err != nil || !before[path].matches(stamp) || owner.Kind != "project" || owner.Baseline != nil {
			t.Fatalf("user document %s affected: %+v %v", path, owner, err)
		}
	}
}

func TestInitRefusesCollisions(t *testing.T) {
	for _, path := range []string{".wefto", "README.md", "AGENTS.md", transactionDir} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			w := openFixture(t, dir)
			if err := os.Mkdir(filepath.Join(dir, path), 0700); err != nil {
				t.Fatal(err)
			}
			put(t, dir, path+"/foreign", []byte("retain"))
			for _, dryRun := range []bool{true, false} {
				r, err := w.Init(dryRun)
				if (!errors.Is(err, ErrConflict) && !errors.Is(err, ErrRecovery)) || len(r.Created) != 0 || !slices.Contains(r.Conflicts, path) {
					t.Fatalf("conflict %s: %+v %v", path, r, err)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != path {
				t.Fatalf("partial adoption: %v %v", entries, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, path, "foreign"))
			if err != nil || string(got) != "retain" {
				t.Fatalf("existing file affected: %q %v", got, err)
			}
		})
	}
}

func TestInitRejectsLinkedReservedPaths(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "README.md", []byte("outside"))
	for _, path := range []string{".wefto", "README.md", "AGENTS.md"} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			w := openFixture(t, dir)
			target := filepath.Join(outside, "README.md")
			if path == ".wefto" {
				target = outside
			}
			if err := os.Symlink(target, filepath.Join(dir, path)); err != nil {
				t.Fatal(err)
			}
			r, err := w.Init(false)
			if !errors.Is(err, ErrConflict) || !slices.Contains(r.Conflicts, path) || len(r.Created) != 0 {
				t.Fatalf("linked path: %+v %v", r, err)
			}
		})
	}
	got, err := os.ReadFile(filepath.Join(outside, "README.md"))
	if err != nil || string(got) != "outside" {
		t.Fatalf("link target changed: %q %v", got, err)
	}
}

func TestInitRecognizesOnlyItsOwnInterruptedBootstrap(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	put(t, dir, "README.md", []byte("preserve"))
	w.fault = func(boundary string) error {
		if boundary == "step recorded" {
			return interrupted
		}
		return nil
	}
	if _, err := w.Init(false); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		reopen := openFixture(t, dir)
		r, err := reopen.Init(dryRun)
		if err != nil || len(r.Created) != 5 || !slices.Equal(r.Preserved, []string{"README.md"}) {
			t.Fatalf("recovery dry-run=%v: %+v %v", dryRun, r, err)
		}
		if dryRun {
			if _, err := reopen.ReadFile(ManifestPath); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal("preview advanced the journal", err)
			}
		}
	}
	original, err := w.ReadFile("README.md")
	if err != nil || !bytes.Equal(original, []byte("preserve")) {
		t.Fatalf("existing README: %q %v", original, err)
	}
}

func TestInitMixedStacksAndOverrides(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	for _, child := range []string{"apps/web", "skip/sub", "nested", "node_modules/pkg", "apps/private", "overrides", ".git/info"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(child)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		"go.mod": "module mixed\n", "feature_test.go": "",
		"apps/web/package.json":   `{"scripts":{"prepare":"touch EXECUTED"},"devDependencies":{"vitest":"*"},"dependencies":{"react":"*"}}`,
		"apps/web/pnpm-lock.yaml": "", ".editorconfig": "root = true",
		".gitignore":              "/skip/\napps/**/Cargo.toml\noverrides/**\n!overrides/pytest.ini\n",
		".git/info/exclude":       "secret.Gemfile\n/Gemfile\n",
		"skip/sub/pyproject.toml": "", "apps/private/Cargo.toml": "",
		"nested/.git": "gitdir: /unused\n", "nested/pom.xml": "",
		"node_modules/pkg/package.json": `{"dependencies":{"next":"*"}}`,
		"overrides/pytest.ini":          "", "overrides/composer.json": "{}",
		"Gemfile": "",
	} {
		put(t, dir, path, []byte(data))
	}
	r, err := w.Init(false)
	want := []Finding{
		{"conventions", "EditorConfig", ".editorconfig"},
		{"frameworks", "React", "apps/web/package.json"},
		{"languages", "Go", "go.mod"}, {"languages", "JavaScript", "apps/web/package.json"},
		{"packages", "Go modules", "go.mod"}, {"packages", "pnpm", "apps/web/pnpm-lock.yaml"},
		{"tests", "Go test", "feature_test.go"}, {"tests", "Vitest", "apps/web/package.json"}, {"tests", "pytest", "overrides/pytest.ini"},
	}
	if err != nil || !slices.Equal(r.Stack, want) {
		t.Fatalf("stack: %+v %v", r.Stack, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "apps", "web", "EXECUTED")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("package script executed: %v", err)
	}
	override := bytes.Replace([]byte(initialConfig), []byte("stack_overrides: {}"), []byte("stack_overrides: {languages: [Custom], packages: []}"), 1)
	put(t, dir, ConfigPath, override)
	r, err = w.Init(true)
	if err != nil || len(r.Created) != 0 || !slices.Contains(r.Stack, Finding{"languages", "Custom", "override"}) ||
		slices.ContainsFunc(r.Stack, func(f Finding) bool {
			return f.Category == "packages" || f.Category == "languages" && f.Source != "override"
		}) {
		t.Fatalf("overrides: %+v %v", r, err)
	}
	config, err := w.ReadFile(ConfigPath)
	if err != nil || !bytes.Equal(config, override) {
		t.Fatal("configuration changed on rerun", err)
	}
}

func TestInitRecoveryRefusesRollbackWithoutMetadataIdentity(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	w.fault = func(boundary string) error {
		if boundary == "step recorded" {
			return interrupted
		}
		return nil
	}
	if _, err := w.Init(false); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	for _, name := range []string{"metadata-created", "new-001"} {
		if err := os.Remove(filepath.Join(dir, transactionDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	reopened := openFixture(t, dir)
	if _, err := reopened.Init(false); !errors.Is(err, ErrConflict) {
		t.Fatalf("unrecognized bootstrap metadata allowed rollback: %v", err)
	}
	agents, err := reopened.ReadFile("AGENTS.md")
	if err != nil || string(agents) != initialAgents {
		t.Fatalf("rollback removed a file before authenticating the metadata directory: %v", err)
	}
}

func TestInitStackBoundsLinksAndNestedWorkspaces(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "go.mod", []byte("module outside\n"))
	put(t, outside, "Cargo.toml", []byte("[package]\n"))
	put(t, outside, "ignore", []byte("*.tmp\n"))

	dir := t.TempDir()
	w := openFixture(t, dir)
	for _, child := range []string{
		"app", "nested-wefto/.wefto", "badignore", "good",
		"d1/d2/d3/d4/d5/d6/d7/d8/d9",
	} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(child)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, data := range map[string]string{
		"go.work":                            "go 1.24\n",
		"app/package.json":                   `{"packageManager":"yarn@4.1.0"}`,
		"app/tsconfig.json":                  `{}`,
		"nested-wefto/pom.xml":               "<project/>",
		"badignore/Cargo.toml":               "[package]\n",
		"good/pytest.ini":                    "[pytest]\n",
		"d1/d2/d3/d4/d5/d6/d7/d8/Makefile":   "all:\n",
		"d1/d2/d3/d4/d5/d6/d7/d8/d9/Gemfile": "source 'https://example.invalid'\n",
	} {
		put(t, dir, path, []byte(data))
	}
	if err := os.Symlink(filepath.Join(outside, "go.mod"), filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "ignore"), filepath.Join(dir, "badignore", ".gitignore")); err != nil {
		t.Fatal(err)
	}

	r, err := w.Init(true)
	want := []Finding{
		{"conventions", "Make", "d1/d2/d3/d4/d5/d6/d7/d8/Makefile"},
		{"languages", "JavaScript", "app/package.json"},
		{"languages", "TypeScript", "app/tsconfig.json"},
		{"packages", "Go workspaces", "go.work"},
		{"packages", "yarn", "app/package.json"},
		{"tests", "pytest", "good/pytest.ini"},
	}
	if err != nil || !slices.Equal(r.Stack, want) {
		t.Fatalf("stack bounds/links: got %+v, want %+v, err=%v", r.Stack, want, err)
	}
}

func TestInitUnknownStackRemainsUsable(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	put(t, dir, "notes.txt", []byte("plain project notes\n"))
	r, err := w.Init(false)
	if err != nil || r.Stack == nil || len(r.Stack) != 0 || len(r.Created) != 6 {
		t.Fatalf("unknown stack init: %+v %v", r, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "notes.txt")); err != nil || string(got) != "plain project notes\n" {
		t.Fatalf("existing user file changed: %q %v", got, err)
	}
}
