package parallel

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/rddnv/wefto/internal/workspace"
)

const ownerMarker = ".wefto/parallel-owner"

func reserveDirectory(parent, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return err
	}
	real, err := filepath.Abs(filepath.Join(realParent, filepath.Base(dst)))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(parent, real)
	if err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return ErrInvalidScope
	}
	if err := os.Mkdir(real, 0700); errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: worker directory already exists", ErrConflict)
	} else {
		return err
	}
}

func markerContents(a Assignment) string {
	return sha256Hex([]byte(a.ParentDir + "\x00" + a.WorkerID + "\x00" + a.IsolatedWorkspace + "\x00" + a.DirectoryID + "\x00" + a.IsolationMode))
}

func markOwned(w *workspace.Workspace, a Assignment) (Assignment, error) {
	id, err := w.DirectoryID()
	if err != nil {
		return Assignment{}, err
	}
	a.DirectoryID = id
	f, err := os.OpenFile(filepath.Join(w.Path(), ownerMarker), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return Assignment{}, err
	}
	_, err = f.WriteString(markerContents(a))
	return a, errors.Join(err, f.Close())
}

func verifyAt(a Assignment, path string) error {
	if a.DirectoryID == "" || a.IsolatedWorkspace == a.ParentDir || !filepath.IsAbs(a.IsolatedWorkspace) {
		return fmt.Errorf("%w: missing worker directory ownership or invalid path", ErrConflict)
	}
	w, err := workspace.Open(path)
	if err != nil {
		return err
	}
	defer w.Close()
	id, err := w.DirectoryID()
	if err != nil {
		return err
	}
	marker, err := w.ReadFile(ownerMarker)
	if err != nil || id != a.DirectoryID || w.Path() != path || string(marker) != markerContents(a) {
		return fmt.Errorf("%w: worker directory ownership changed", ErrConflict)
	}
	return nil
}
