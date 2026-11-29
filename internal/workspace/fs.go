package workspace

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const transactionDir = ".wefto-transaction"

var ErrNotFound = errors.New("workspace not found")

// Workspace holds an open directory handle for the selected real root.
type Workspace struct {
	root      *os.File
	path      string
	fault     func(string) error     // injected only by storage fault tests
	gitLookup func() (string, error) // overridden only by tests simulating missing git
	now       func() time.Time       // overridden only by deterministic tests
}

// Open selects exactly this existing directory, including an uninitialized root.
func Open(dir string) (*Workspace, error) {
	real, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err = filepath.EvalSymlinks(real)
	if err != nil {
		return nil, err
	}
	root, err := openRoot(real)
	if err != nil {
		return nil, err
	}
	return &Workspace{path: real, root: root}, nil
}

// Discover selects the nearest workspace without running Git or repository code.
// With an explicit selection it never falls back to an ancestor.
func Discover(start string, explicit bool) (*Workspace, error) {
	candidate, err := Open(start)
	if err != nil {
		return nil, err
	}
	for {
		path := candidate.path
		_, err = candidate.ReadFile(ManifestPath)
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			candidate.Close()
			return nil, err
		}
		boundary, boundaryErr := existsAt(candidate.root, ".git")
		pending, pendingErr := existsAt(candidate.root, transactionDir)
		candidate.Close()
		if err := errors.Join(boundaryErr, pendingErr); err != nil {
			return nil, err
		}
		if pending {
			return nil, ErrRecovery
		}
		parent := filepath.Dir(path)
		if explicit || boundary || parent == path {
			return nil, ErrNotFound
		}
		candidate, err = Open(parent)
		if err != nil {
			return nil, err
		}
	}
}

func (w *Workspace) Close() error { return w.root.Close() }
func (w *Workspace) Path() string { return w.path }

// DirectoryID identifies the filesystem object held by this workspace handle.
func (w *Workspace) DirectoryID() (string, error) { return directoryIdentity(w.root) }

// Stamp identifies both the bytes and filesystem object observed by a caller.
// A zero Stamp is a precondition that the destination does not exist.
type Stamp struct {
	sum  [sha256.Size]byte
	info fs.FileInfo
}

func (s Stamp) SHA256() string {
	if s.info == nil {
		return ""
	}
	return fmt.Sprintf("%x", s.sum)
}

func (s Stamp) matches(current Stamp) bool {
	if s.info == nil || current.info == nil {
		return s.info == nil && current.info == nil
	}
	return s.sum == current.sum && s.info.Mode() == current.info.Mode() && os.SameFile(s.info, current.info)
}

func (w *Workspace) ReadFile(path string) ([]byte, error) {
	data, _, err := w.inspect(path)
	return data, err
}

func (w *Workspace) Inspect(path string) (Stamp, error) {
	_, stamp, err := w.inspect(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Stamp{}, nil
	}
	return stamp, err
}

func (w *Workspace) inspect(path string) ([]byte, Stamp, error) {
	parent, name, done, err := w.parent(path)
	if err != nil {
		return nil, Stamp{}, err
	}
	defer done()
	return readAt(parent, name, maxRecord)
}

func (w *Workspace) parent(path string) (*os.File, string, func(), error) {
	if err := validatePath(path); err != nil {
		return nil, "", nil, err
	}
	parts := strings.Split(path, "/")
	dir := w.root
	var opened []*os.File
	closeAll := func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].Close()
		}
	}
	for _, component := range parts[:len(parts)-1] {
		child, err := openAt(dir, component, true)
		if err != nil {
			closeAll()
			return nil, "", nil, pathError("open workspace directory", err)
		}
		opened = append(opened, child)
		dir = child
	}
	return dir, parts[len(parts)-1], closeAll, nil
}

func readAt(dir *os.File, name string, limit int64) ([]byte, Stamp, error) {
	file, err := openAt(dir, name, false)
	if err != nil {
		return nil, Stamp{}, pathError("open workspace file", err)
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil {
		return nil, Stamp{}, err
	}
	if !before.Mode().IsRegular() {
		return nil, Stamp{}, ErrUnsafePath
	}
	if before.Size() > limit {
		return nil, Stamp{}, invalid("file exceeds storage limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, Stamp{}, err
	}
	after, err := file.Stat()
	if err != nil {
		return nil, Stamp{}, err
	}
	if int64(len(data)) > limit || int64(len(data)) != after.Size() ||
		before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || before.Mode() != after.Mode() {
		return nil, Stamp{}, fmt.Errorf("%w: file changed during read or exceeds limit", ErrConflict)
	}
	return data, Stamp{sum: sha256.Sum256(data), info: after}, nil
}

// ReadReference opens the contained file and returns its optional heading
// fragment for the document consumer to interpret.
func (w *Workspace) ReadReference(ref string) ([]byte, string, error) {
	if !localReference(ref) {
		return nil, "", ErrUnsafePath
	}
	path, heading, _ := strings.Cut(ref, "#")
	data, err := w.ReadFile(path)
	return data, heading, err
}

type Records struct {
	Config   Config
	State    State
	Manifest Manifest
	Memory   string
}

// ReadRecords takes the writer lock to avoid a mixed multi-file snapshot.
func (w *Workspace) ReadRecords() (Records, error) {
	var records Records
	unlock, err := lockRoot(w.root)
	if err != nil {
		return records, err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return records, err
	}
	config, err := w.ReadFile(ConfigPath)
	if err != nil {
		return records, err
	}
	records.Config, err = ParseConfig(config)
	if err != nil {
		return records, err
	}
	state, err := w.ReadFile(StatePath)
	if err != nil {
		return records, err
	}
	records.State, err = ParseState(state)
	if err != nil {
		return records, err
	}
	manifest, err := w.ReadFile(ManifestPath)
	if err != nil {
		return records, err
	}
	records.Manifest, err = ParseManifest(manifest)
	if err != nil {
		return records, err
	}
	memory, err := w.ReadFile(MemoryPath)
	if err == nil && !utf8.Valid(memory) {
		err = invalid("memory must be UTF-8")
	}
	records.Memory = string(memory)
	return records, err
}

func (w *Workspace) requireIdle() error {
	pending, err := existsAt(w.root, transactionDir)
	if err != nil {
		return err
	}
	if pending {
		return ErrRecovery
	}
	return nil
}

func (w *Workspace) boundary(name string) error {
	if w.fault != nil {
		return w.fault(name)
	}
	return nil
}
