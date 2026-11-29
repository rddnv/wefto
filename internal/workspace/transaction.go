package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
)

const (
	maxChanges          = 128
	maxTransactionBytes = 32 << 20
)

var ErrRolledBack = errors.New("workspace transaction rolled back")

// Intent names the exact operation and pre/post bytes that may be recovered.
// Callers must authorize it independently of the repository's journal.
type Intent struct {
	Operation string
	Changes   []IntentChange
}

type IntentChange struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type journal struct {
	Version   int     `json:"schema_version"`
	Operation string  `json:"operation"`
	Entries   []entry `json:"entries"`
}

type entry struct {
	Mode   uint32 `json:"mode"`
	Target string `json:"target"`
	Old    string `json:"old"`
	New    string `json:"new"`
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// PlanIntent is the precondition a caller can retain for a later recovery.
func PlanIntent(operation string, changes []Change) Intent {
	intent := Intent{Operation: operation}
	for _, change := range changes {
		intent.Changes = append(intent.Changes, IntentChange{change.Path, change.Before.SHA256(), digest(change.After)})
	}
	return intent
}

func (j journal) intent() Intent {
	intent := Intent{Operation: j.Operation}
	for _, entry := range j.Entries {
		intent.Changes = append(intent.Changes, IntentChange{entry.Target, entry.Old, entry.New})
	}
	return intent
}

func validateIntent(intent Intent) error {
	if !idPattern.MatchString(intent.Operation) || len(intent.Changes) == 0 || len(intent.Changes) > maxChanges {
		return invalid("invalid transaction operation or number of files")
	}
	for i, c := range intent.Changes {
		if validatePath(c.Path) != nil || reservedPath(c.Path) {
			return ErrUnsafePath
		}
		if (c.Before != "" && !shaPattern.MatchString(c.Before)) || !shaPattern.MatchString(c.After) || c.Before == c.After {
			return invalid("invalid transaction precondition or resulting digest")
		}
		for _, other := range intent.Changes[:i] {
			a, b := strings.ToLower(c.Path), strings.ToLower(other.Path)
			if a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
				return fmt.Errorf("%w: overlapping transaction targets", ErrUnsafePath)
			}
		}
	}
	return nil
}

func bootstrapPath(path string) bool {
	switch path {
	case "README.md", "AGENTS.md", ConfigPath, StatePath, ManifestPath, MemoryPath:
		return true
	}
	return false
}

// Apply stages a complete plan, snapshots originals, and publishes the manifest last.
// Each change's zero stamp means exclusive creation. All paths are relative to w.
func (w *Workspace) Apply(operation string, changes []Change) error {
	return w.apply(operation, changes, nil)
}

func (w *Workspace) apply(operation string, changes []Change, checkPreserved func() error) error {
	return w.applyWithManifest(operation, changes, nil, checkPreserved)
}

func (w *Workspace) applyWithManifest(operation string, changes []Change, customManifest func() (Manifest, Stamp, error), checkPreserved func() error) error {
	if err := validateIntent(PlanIntent(operation, changes)); err != nil {
		return err
	}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return err
	}
	var (
		manifest      Manifest
		manifestStamp Stamp
	)
	if customManifest != nil {
		manifest, manifestStamp, err = customManifest()
	} else {
		manifest, manifestStamp, err = w.writeManifest()
	}
	bootstrap := customManifest == nil && errors.Is(err, fs.ErrNotExist)
	if err != nil && !bootstrap {
		return err
	}
	if bootstrap {
		foreign, err := existsAt(w.root, ".wefto")
		if err != nil {
			return err
		}
		if foreign {
			return fmt.Errorf("%w: existing workspace metadata has no manifest", ErrConflict)
		}
	}
	changes = append([]Change(nil), changes...)
	sort.SliceStable(changes, func(i, k int) bool {
		return changes[i].Path != ManifestPath && changes[k].Path == ManifestPath
	})
	j := journal{Version: 1, Operation: operation, Entries: make([]entry, 0, len(changes))}
	old := make([][]byte, len(changes))
	totalBytes := 0
	installed := false
	for i, change := range changes {
		data, stamp, err := w.inspect(change.Path)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		if err != nil {
			return err
		}
		if !change.Before.matches(stamp) {
			return fmt.Errorf("%w: stale transaction plan", ErrConflict)
		}
		if err := w.checkTarget(change.Path, bootstrap); err != nil {
			return err
		}
		if err := authorizeChange(manifest, bootstrap, customManifest != nil, change, data); err != nil {
			return err
		}
		mode := newFileMode()
		if stamp.info != nil {
			mode = stamp.info.Mode().Perm()
		}
		totalBytes += len(data) + len(change.After)
		if totalBytes > maxTransactionBytes {
			return invalid("transaction exceeds byte limit")
		}
		old[i] = data
		j.Entries = append(j.Entries, entry{Target: change.Path, Old: stamp.SHA256(), New: digest(change.After), Mode: uint32(mode)})
		installed = installed || change.Path == ManifestPath
	}
	if bootstrap && !installed {
		return invalid("first transaction must publish a manifest")
	}
	if checkPreserved != nil {
		if err := checkPreserved(); err != nil {
			return err
		}
	}
	if err := mkdirAt(w.root, transactionDir); err != nil {
		return err
	}
	if err := syncDir(w.root); err != nil {
		return err
	}
	if err := w.boundary("transaction claimed"); err != nil {
		return err
	}
	confirmManifest := w.manifestGuard(manifestStamp)
	return w.stageAndApply(j, changes, old, bootstrap, func() error {
		if checkPreserved != nil {
			if err := checkPreserved(); err != nil {
				return err
			}
		}
		return confirmManifest()
	})
}

func authorizeChange(manifest Manifest, bootstrap, migrating bool, change Change, old []byte) error {
	if err := validatePayload(change.Path, change.After); err != nil {
		return err
	}
	if bootstrap {
		if !bootstrapPath(change.Path) || change.Before.info != nil {
			return fmt.Errorf("%w: bootstrap may only create workspace files", ErrConflict)
		}
	} else if change.Path != StatePath && change.Path != ConfigPath && change.Path != ManifestPath {
		if change.Before.info != nil {
			owner := manifest.Files[change.Path]
			if owner.Kind != "managed" || owner.Baseline == nil || *owner.Baseline != change.Before.SHA256() {
				return fmt.Errorf("%w: file is project-owned or has been edited", ErrConflict)
			}
		}
	}
	if old != nil && !migrating {
		if err := validatePayload(change.Path, old); err != nil {
			return err
		}
	}
	if change.Path == StatePath && !migrating {
		after, _ := parseState(change.After, true)
		if change.Before.info == nil {
			if after.Revision != 1 {
				return invalid("initial state must have revision 1")
			}
		} else {
			before, _ := parseState(old, true)
			if after.Revision <= before.Revision || after.Revision-1 != before.Revision {
				return fmt.Errorf("%w: state must advance by one revision", ErrConflict)
			}
		}
	}
	return nil
}

func (w *Workspace) checkTarget(path string, bootstrap bool) error {
	dir, _, done, err := w.parent(path)
	if errors.Is(err, fs.ErrNotExist) && bootstrap && strings.HasPrefix(path, ".wefto/") {
		return nil
	}
	if err != nil {
		return err
	}
	defer done()
	if err := checkVolume(w.root, dir); err != nil {
		return err
	}
	return syncDir(dir)
}

func (w *Workspace) stageAndApply(j journal, changes []Change, old [][]byte, bootstrap bool, confirm func() error) error {
	txn, err := w.openTransaction()
	if err != nil {
		return err
	}
	defer func() { txn.Close() }()
	for i := range j.Entries {
		if err := writeStage(txn, stageName("new", i), changes[i].After); err != nil {
			return err
		}
		if err := w.boundary("new bytes staged"); err != nil {
			return err
		}
		if j.Entries[i].Old == "" {
			continue
		}
		if err := writeStage(txn, stageName("old", i), old[i]); err != nil {
			return err
		}
		if err := w.boundary("original bytes staged"); err != nil {
			return err
		}
	}
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err := writeStage(txn, "journal.json", data); err != nil {
		return err
	}
	if err := w.boundary("journal synced"); err != nil {
		return err
	}
	if err := w.prepareBootstrap(bootstrap, j); err != nil {
		return err
	}
	if bootstrap {
		if err := w.recordMetadata(txn); err != nil {
			return err
		}
	}
	for i, change := range changes {
		if err := w.replace(change, os.FileMode(j.Entries[i].Mode), confirm); err != nil {
			return err
		}
		if err := w.mark(txn, stageName("applied", i), "step recorded"); err != nil {
			return err
		}
	}
	return w.finish(txn, j, "committed")
}

func (w *Workspace) openTransaction() (*os.File, error) {
	txn, err := openAt(w.root, transactionDir, true)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(privateDir(txn), checkVolume(w.root, txn)); err != nil {
		txn.Close()
		return nil, err
	}
	return txn, nil
}

func stageName(kind string, index int) string { return fmt.Sprintf("%s-%03d", kind, index) }

func writeStage(dir *os.File, name string, data []byte) error {
	f, err := createAt(dir, name, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	var syncErr error
	if writeErr == nil {
		syncErr = syncFile(f)
	}
	if err := errors.Join(writeErr, syncErr, f.Close()); err != nil {
		return err
	}
	return syncDir(dir)
}

func (w *Workspace) mark(txn *os.File, name, boundary string) error {
	_, _, err := readAt(txn, name, 1)
	if errors.Is(err, fs.ErrNotExist) {
		err = writeStage(txn, name, nil)
	}
	if err != nil {
		return err
	}
	return w.boundary(boundary)
}

func (w *Workspace) prepareBootstrap(bootstrap bool, j journal) error {
	if !bootstrap {
		return nil
	}
	for _, e := range j.Entries {
		if !strings.HasPrefix(e.Target, ".wefto/") {
			continue
		}
		// mkdir is exclusive. An existing directory is accepted only during
		// recovery after its contents are checked against the journal.
		if err := mkdirAt(w.root, ".wefto"); err != nil {
			return err
		}
		if err := syncDir(w.root); err != nil {
			return err
		}
		return w.boundary("metadata directory created")
	}
	return nil
}

// Record actual directory identity before writing into a newly created .wefto.
func (w *Workspace) recordMetadata(txn *os.File) error {
	dir, err := openAt(w.root, ".wefto", true)
	if err != nil {
		return err
	}
	defer dir.Close()
	identity, err := directoryIdentity(dir)
	if err != nil {
		return err
	}
	if err := writeStage(txn, "metadata-created", []byte(identity)); err != nil {
		return err
	}
	return w.boundary("metadata creation recorded")
}

func (w *Workspace) verifyMetadata(txn *os.File) error {
	expected, _, err := readAt(txn, "metadata-created", 128)
	if err != nil {
		return errors.Join(ErrConflict, err)
	}
	dir, err := openAt(w.root, ".wefto", true)
	if err != nil {
		return err
	}
	defer dir.Close()
	identity, err := directoryIdentity(dir)
	if err != nil {
		return err
	}
	if identity != string(expected) {
		return fmt.Errorf("%w: metadata directory changed", ErrConflict)
	}
	return nil
}
