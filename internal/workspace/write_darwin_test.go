package workspace

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDarwinExtendedPermissionRefusal(t *testing.T) {
	w, dir := newFixture(t)
	path := filepath.Join(dir, filepath.FromSlash(StatePath))
	if output, err := exec.Command("/bin/chmod", "+a", "everyone allow read", path).CombinedOutput(); err != nil {
		t.Fatalf("fixture ACL: %v %s", err, output)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	next.Revision++
	if err := w.WriteState(stamp, next.Revision-1, next); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ACL-bearing file must be preserved: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("ACL fixture changed: %v", err)
	}
}

func TestDirectorySwapBeforePublication(t *testing.T) {
	w, dir := newFixture(t)
	outside := t.TempDir()
	original := fixture(t, StatePath)
	put(t, outside, "state.json", original)
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	next.Revision++
	w.fault = func(name string) error {
		if name == "temporary file synced" {
			if err := os.Rename(filepath.Join(dir, ".wefto"), filepath.Join(dir, ".moved")); err != nil {
				return err
			}
			return os.Symlink(outside, filepath.Join(dir, ".wefto"))
		}
		return nil
	}
	if err := w.WriteState(stamp, next.Revision-1, next); !errors.Is(err, ErrConflict) {
		t.Fatalf("directory swap: %v", err)
	}
	for _, path := range []string{filepath.Join(dir, ".moved", "state.json"), filepath.Join(outside, "state.json")} {
		actual, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(actual, original) {
			t.Fatalf("redirected or original file changed: %v", err)
		}
	}
}
