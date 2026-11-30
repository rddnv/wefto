package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"
)

type Change struct {
	Path   string
	Before Stamp
	After  []byte
}

// ReadState supplies a revision and byte/object precondition for WriteState.
func (w *Workspace) ReadState() (State, Stamp, error) {
	unlock, err := lockRoot(w.root)
	if err != nil {
		return State{}, Stamp{}, err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return State{}, Stamp{}, err
	}
	return w.readStateLocked()
}

func (w *Workspace) readStateLocked() (State, Stamp, error) {
	data, stamp, err := w.inspect(StatePath)
	if err != nil {
		return State{}, Stamp{}, err
	}
	state, err := ParseState(data)
	return state, stamp, err
}

// WriteState writes a single revision after rechecking the caller's snapshot.
func (w *Workspace) WriteState(before Stamp, revision int, next State) error {
	if before.info == nil || revision <= 0 || next.Revision <= revision || next.Revision-1 != revision {
		return fmt.Errorf("%w: state must advance by one revision", ErrConflict)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	change := Change{Path: StatePath, Before: before, After: append(data, '\n')}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return err
	}
	_, manifestStamp, err := w.writeManifest()
	if err != nil {
		return err
	}
	current, stamp, err := w.inspect(StatePath)
	if err != nil {
		return err
	}
	if !before.matches(stamp) {
		return fmt.Errorf("%w: state changed", ErrConflict)
	}
	state, err := parseState(current, true)
	if err != nil {
		return err
	}
	if state.Revision != revision {
		return fmt.Errorf("%w: stale state revision", ErrConflict)
	}
	if _, err := parseState(change.After, true); err != nil {
		return err
	}
	return w.replace(change, newFileMode(), w.manifestGuard(manifestStamp))
}

// WriteMemory writes .wefto/memory.md atomically under the workspace lock after
// rechecking the caller's snapshot and validating UTF-8 text constraints.
func (w *Workspace) WriteMemory(before Stamp, next []byte) error {
	if before.info == nil {
		return fmt.Errorf("%w: memory snapshot is required", ErrConflict)
	}
	if err := textRecord(next); err != nil {
		return err
	}
	change := Change{Path: MemoryPath, Before: before, After: next}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return err
	}
	_, manifestStamp, err := w.writeManifest()
	if err != nil {
		return err
	}
	_, stamp, err := w.inspect(MemoryPath)
	if err != nil {
		return err
	}
	if !before.matches(stamp) {
		return fmt.Errorf("%w: memory file changed concurrently", ErrConflict)
	}
	mode := newFileMode()
	if stamp.info != nil {
		mode = stamp.info.Mode().Perm()
	}
	return w.replace(change, mode, w.manifestGuard(manifestStamp))
}

func (w *Workspace) beginWrite() (func(), error) {
	if err := localVolume(w.root); err != nil {
		return nil, err
	}
	unlock, err := lockRoot(w.root)
	if err != nil {
		return nil, err
	}
	if err := w.rootStillSelected(); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func (w *Workspace) rootStillSelected() error {
	current, err := openRoot(w.path)
	if err != nil {
		return errors.Join(ErrConflict, err)
	}
	defer current.Close()
	return sameDirectory(w.root, current)
}

func sameDirectory(a, b *os.File) error {
	first, err := a.Stat()
	if err != nil {
		return err
	}
	second, err := b.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(first, second) {
		return fmt.Errorf("%w: workspace directory changed", ErrConflict)
	}
	return nil
}

func (w *Workspace) writeManifest() (Manifest, Stamp, error) {
	data, stamp, err := w.inspect(ManifestPath)
	if err != nil {
		return Manifest{}, Stamp{}, err
	}
	m, err := parseManifest(data, true)
	if err == nil && m.Migration != nil {
		err = fmt.Errorf("%w: manifest has an active migration", ErrRecovery)
	}
	return m, stamp, err
}

func validatePayload(path string, data []byte) error {
	if len(data) > maxRecord || !utf8.Valid(data) {
		return invalid("file exceeds storage limit or is not UTF-8")
	}
	switch path {
	case ConfigPath:
		_, err := parseConfig(data, true)
		return err
	case StatePath:
		_, err := parseState(data, true)
		return err
	case ManifestPath:
		_, err := parseManifest(data, true)
		return err
	}
	return nil
}

func (w *Workspace) manifestGuard(expected Stamp) func() error {
	return func() error {
		stamp, err := w.Inspect(ManifestPath)
		if err != nil {
			return err
		}
		if !expected.matches(stamp) {
			return fmt.Errorf("%w: manifest changed", ErrConflict)
		}
		return nil
	}
}

func (w *Workspace) replace(change Change, newMode os.FileMode, confirm func() error) error {
	dir, name, done, err := w.parent(change.Path)
	if err != nil {
		return err
	}
	defer done()
	if err := checkVolume(w.root, dir); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	temp := ".wefto-tmp-" + hex.EncodeToString(random[:])
	file, err := createAt(dir, temp, 0600)
	if err != nil {
		return err
	}

	created, statErr := file.Stat()
	defer func() {
		file.Close()
		if statErr != nil {
			return
		}
		current, err := openAt(dir, temp, false)
		if err == nil {
			info, err := current.Stat()
			current.Close()
			if err == nil && os.SameFile(created, info) {
				removeAt(dir, temp, false)
			}
		}
	}()
	if statErr != nil {
		return statErr
	}
	if _, err := file.Write(change.After); err != nil {
		return err
	}
	mode := newMode
	if change.Before.info != nil {
		mode = change.Before.info.Mode()
		original, err := openAt(dir, name, false)
		if err != nil {
			return errors.Join(ErrConflict, err)
		}
		err = copyAccess(original, file)
		original.Close()
		if err != nil {
			return err
		}
	}
	if err := setMode(file, mode); err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if err := syncFile(file); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := w.boundary("temporary file synced"); err != nil {
		return err
	}
	// Check the live path again after preparing the replacement. This detects
	// changes by other writers and parent swaps before the publication syscall.
	if err := w.rootStillSelected(); err != nil {
		return err
	}
	parent, _, closeParent, err := w.parent(change.Path)
	if err != nil {
		return errors.Join(ErrConflict, err)
	}
	defer closeParent()
	if err := sameDirectory(dir, parent); err != nil {
		return err
	}
	_, existing, err := readAt(dir, name, maxRecord)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if !change.Before.matches(existing) {
		return fmt.Errorf("%w: destination changed", ErrConflict)
	}
	_, staged, err := readAt(dir, temp, maxRecord)
	if err != nil || !os.SameFile(info, staged.info) || staged.SHA256() != digest(change.After) {
		return errors.Join(ErrConflict, err)
	}
	if confirm != nil {
		if err := confirm(); err != nil {
			return err
		}
	}
	if err := publishAt(dir, temp, dir, name, change.Before.info != nil); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errors.Join(ErrConflict, err)
		}
		return err
	}
	if err := w.boundary("destination published"); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	return w.boundary("destination directory synced")
}

func reservedPath(path string) bool {
	for _, component := range strings.Split(path, "/") {
		name := strings.ToLower(component)
		if name == ".git" || name == transactionDir || strings.HasPrefix(name, ".wefto-tmp-") {
			return true
		}
	}
	return false
}
