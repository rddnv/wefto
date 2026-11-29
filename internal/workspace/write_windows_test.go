package workspace

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsLockedDestination(t *testing.T) {
	w, dir := newFixture(t)
	next, stamp, err := w.ReadState()
	if err != nil {
		t.Fatal(err)
	}
	next.Revision++
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(StatePath)))
	if err != nil {
		t.Fatal(err)
	}
	target, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeErr := w.WriteState(stamp, next.Revision-1, next)
	if err := windows.CloseHandle(target); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(writeErr, ErrConflict) {
		t.Fatalf("expected a conflict while the target is held open: %v", writeErr)
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(StatePath)))
	if err != nil || !bytes.Equal(b, fixture(t, StatePath)) {
		t.Fatalf("locked target changed: %v", err)
	}
	if err := w.WriteState(stamp, next.Revision-1, next); err != nil {
		t.Fatalf("retry after the handle closed: %v", err)
	}
}
