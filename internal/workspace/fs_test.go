package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func newFixture(t *testing.T) (*Workspace, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".wefto"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{ConfigPath, StatePath, ManifestPath, MemoryPath} {
		put(t, dir, name, fixture(t, name))
	}
	return openFixture(t, dir), dir
}

func openFixture(t *testing.T, dir string) *Workspace {
	t.Helper()
	w, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w
}

func put(t *testing.T, dir, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(path)), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDiscovery(t *testing.T) {
	w, dir := newFixture(t)
	if _, err := w.ReadRecords(); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(dir, "project with spaces 日本語")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	found, err := Discover(nested, false)
	if err != nil {
		t.Fatal(err)
	}
	defer found.Close()
	if found.Path() != w.Path() {
		t.Fatalf("discovered %q", found.Path())
	}
	if _, err := Discover(nested, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("explicit discovery: %v", err)
	}
	put(t, nested, ".git", []byte("gitdir: /untrusted/never-opened"))
	if _, err := Discover(nested, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nested worktree boundary: %v", err)
	}
	data, heading, err := w.ReadReference(MemoryPath + "#durable-engineering-memory")
	if err != nil || heading != "durable-engineering-memory" || len(data) == 0 {
		t.Fatalf("unexpected reference: %v %q", err, heading)
	}
}

func TestUnsafePaths(t *testing.T) {
	w, dir := newFixture(t)
	for _, path := range []string{"", "/tmp/a", "../a", "folder/../a", "a//b", "a/./b", "C:a", "a:stream", "a\\b", "a. ", "NUL.txt", "conout$", "LPT²", "a\x00b"} {
		if _, err := w.ReadFile(path); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("%q: got %v", path, err)
		}
	}
	put(t, dir, "Canonical", []byte("preserved"))
	if _, err := w.ReadFile("canonical"); !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("case alias accepted: %v", err)
	}
}

func TestLinkedPaths(t *testing.T) {
	w, dir := newFixture(t)
	outside := t.TempDir()
	put(t, outside, "secret", []byte("private"))
	if err := os.Symlink(outside, filepath.Join(dir, "redirected")); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, fs.ErrPermission) {
			t.Skipf("Windows symlink privilege is unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("Canonical", filepath.Join(dir, "internal")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "Canonical", []byte("still linked"))
	for _, path := range []string{"redirected/secret", "dangling", "internal"} {
		if _, err := w.Inspect(path); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("%s: %v", path, err)
		}
	}
}
