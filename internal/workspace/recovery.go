package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
)

// Pending validates and describes a journal for inspection. Its contents do
// not authorize recovery. An incomplete or unfamiliar claim is preserved.
func (w *Workspace) Pending() (Intent, error) {
	unlock, err := lockRoot(w.root)
	if err != nil {
		return Intent{}, err
	}
	defer unlock()
	txn, err := w.openTransaction()
	if err != nil {
		return Intent{}, err
	}
	defer txn.Close()
	j, err := loadJournal(txn)
	return j.intent(), err
}

func loadJournal(txn *os.File) (journal, error) {
	var j journal
	data, _, err := readAt(txn, "journal.json", maxRecord)
	if err == nil {
		err = parseJSONRecord(data, &j, true)
	}
	if err == nil {
		err = validateIntent(j.intent())
	}
	if err != nil {
		return j, errors.Join(ErrRecovery, ErrConflict, err)
	}
	for i, e := range j.Entries {
		if e.Mode > 0777 || (e.Target == ManifestPath && i != len(j.Entries)-1) {
			return j, errors.Join(ErrRecovery, invalid("invalid journal metadata or manifest order"))
		}
	}
	return j, nil
}

// Recover replays or rolls back a pending operation authorized by exact
// original and resulting digests. It never applies an unexpected journal.
func (w *Workspace) Recover(expected Intent) error {
	if err := validateIntent(expected); err != nil {
		return err
	}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	txn, err := w.openTransaction()
	if err != nil {
		return err
	}
	defer txn.Close()
	j, err := loadJournal(txn)
	if err != nil {
		return err
	}
	if !sameIntent(expected, j.intent()) {
		return fmt.Errorf("%w: recovery intent does not match journal", ErrConflict)
	}
	return w.reconcile(txn, j)
}

func sameIntent(a, b Intent) bool {
	if a.Operation != b.Operation || len(a.Changes) != len(b.Changes) {
		return false
	}
	for _, change := range a.Changes {
		if !slices.Contains(b.Changes, change) {
			return false
		}
	}
	return true
}

type recoveryFile struct {
	stamp Stamp
	after []byte
	old   []byte
}

func (w *Workspace) reconcile(txn *os.File, j journal) error {
	state := make([]recoveryFile, len(j.Entries))
	bootstrap := false
	allOld, allNew := true, true
	for i, e := range j.Entries {
		stamp, err := w.Inspect(e.Target)
		if err != nil {
			return err
		}
		if stamp.SHA256() != e.Old && stamp.SHA256() != e.New {
			return fmt.Errorf("%w: destination differs from both journal digests", ErrConflict)
		}
		if stamp.info != nil && stamp.info.Mode().Perm() != os.FileMode(e.Mode) {
			return fmt.Errorf("%w: destination permissions changed", ErrConflict)
		}
		state[i].stamp = stamp
		allOld = allOld && stamp.SHA256() == e.Old
		allNew = allNew && stamp.SHA256() == e.New
		bootstrap = bootstrap || (e.Target == ManifestPath && e.Old == "")
	}
	committed, err := hasMarker(txn, "committed")
	if err != nil {
		return err
	}
	rollingBack, err := hasMarker(txn, "rolling-back")
	if err != nil {
		return err
	}
	rolledBack, err := hasMarker(txn, "rolled-back")
	if err != nil {
		return err
	}
	if (committed && (rollingBack || rolledBack || !allNew)) || (rolledBack && (!rollingBack || !allOld)) {
		return fmt.Errorf("%w: inconsistent final journal state", ErrConflict)
	}
	if committed || rolledBack {
		if committed {
			return w.finish(txn, j, "committed")
		}
		if err := w.finish(txn, j, "rolled-back"); err != nil {
			return err
		}
		return ErrRolledBack
	}
	if bootstrap {
		for _, e := range j.Entries {
			if !bootstrapPath(e.Target) || e.Old != "" {
				return fmt.Errorf("%w: bootstrap journal authorizes creation only", ErrConflict)
			}
		}
	}
	// Check every payload before publishing or restoring anything.
	totalBytes := 0
	for i, e := range j.Entries {
		if state[i].stamp.SHA256() == e.New {
			continue
		}
		data, err := verifyStage(txn, stageName("new", i), e.New)
		if err == nil {
			err = validatePayload(e.Target, data)
		}
		if err != nil {
			rollingBack = true
		}
		totalBytes += len(data)
		if totalBytes > maxTransactionBytes {
			return invalid("transaction exceeds byte limit")
		}
		state[i].after = data
	}
	if rollingBack {
		if bootstrap {
			exists, err := existsAt(w.root, ".wefto")
			if err != nil {
				return err
			}
			if exists {
				if err := w.verifyMetadata(txn); err != nil {
					return err
				}
			} else if !allOld {
				return fmt.Errorf("%w: bootstrap metadata directory is missing", ErrConflict)
			}
		}
		for i, e := range j.Entries {
			if e.Old == "" || state[i].stamp.SHA256() == e.Old {
				continue
			}
			data, err := verifyStage(txn, stageName("old", i), e.Old)
			if err != nil {
				return errors.Join(ErrRecovery, ErrConflict, err)
			}
			totalBytes += len(data)
			if totalBytes > maxTransactionBytes {
				return invalid("transaction exceeds byte limit")
			}
			state[i].old = data
		}
		if err := w.mark(txn, "rolling-back", "rollback recorded"); err != nil {
			return err
		}
		// Reverse publication order, so a manifest never describes a
		// transaction whose files are still being restored.
		for i := len(j.Entries) - 1; i >= 0; i-- {
			e, current := j.Entries[i], state[i]
			if current.stamp.SHA256() == e.Old {
				continue
			}
			var err error
			if e.Old == "" {
				err = w.removePublished(e.Target, current.stamp)
			} else {
				err = w.replace(Change{e.Target, current.stamp, current.old}, os.FileMode(e.Mode), nil)
			}
			if err != nil {
				return err
			}
			if err := w.boundary("step rolled back"); err != nil {
				return err
			}
		}
		if bootstrap {
			// Never remove unrelated contents. Empty metadata is safe
			// to retire only if this transaction recorded creating it.
			if err := w.retireBootstrap(txn); err != nil {
				return err
			}
		}
		if err := w.finish(txn, j, "rolled-back"); err != nil {
			return err
		}
		return ErrRolledBack
	}
	if bootstrap && !allNew {
		exists, err := existsAt(w.root, ".wefto")
		if err != nil {
			return err
		}
		if !exists {
			if err := w.prepareBootstrap(true, j); err != nil {
				return err
			}
			if err := w.recordMetadata(txn); err != nil {
				return err
			}
		} else {
			// A recovery never adds to a foreign .wefto created between
			// the transaction claim and our exclusive mkdir.
			if err := w.verifyMetadata(txn); err != nil {
				return err
			}
		}
	}

	var confirm func() error
	if !allNew && !bootstrap {
		manifest, stamp, err := w.writeManifest()
		if err != nil {
			return err
		}
		for i, e := range j.Entries {
			if state[i].stamp.SHA256() == e.New || e.Old == "" || e.Target == ManifestPath || e.Target == StatePath || e.Target == ConfigPath {
				continue
			}
			owner := manifest.Files[e.Target]
			if owner.Kind != "managed" || owner.Baseline == nil || *owner.Baseline != e.Old {
				return fmt.Errorf("%w: target ownership changed", ErrConflict)
			}
		}
		confirm = w.manifestGuard(stamp)
	}
	for i, e := range j.Entries {
		current := state[i]
		if current.stamp.SHA256() != e.New {
			if err := w.replace(Change{e.Target, current.stamp, current.after}, os.FileMode(e.Mode), confirm); err != nil {
				return err
			}
		}
		if err := w.mark(txn, stageName("applied", i), "step recorded"); err != nil {
			return err
		}
	}
	return w.finish(txn, j, "committed")
}

func verifyStage(txn *os.File, name, expected string) ([]byte, error) {
	data, stamp, err := readAt(txn, name, maxRecord)
	if err != nil {
		return nil, err
	}
	if stamp.SHA256() != expected {
		return nil, invalid("staged data digest does not match the journal")
	}
	return data, nil
}

func hasMarker(txn *os.File, name string) (bool, error) {
	data, _, err := readAt(txn, name, 1)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err == nil && len(data) != 0 {
		return false, invalid("invalid journal marker")
	}
	return err == nil, err
}

func (w *Workspace) retireBootstrap(txn *os.File) error {
	exists, err := existsAt(w.root, ".wefto")
	if err != nil || !exists {
		return err
	}
	if err := w.verifyMetadata(txn); err != nil {
		return err
	}
	// unlinkat/NT disposition only removes an empty directory.
	if err := removeAt(w.root, ".wefto", true); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(ErrConflict, err)
	}
	return syncDir(w.root)
}

func (w *Workspace) removePublished(path string, expected Stamp) error {
	if err := w.rootStillSelected(); err != nil {
		return err
	}
	dir, name, done, err := w.parent(path)
	if err != nil {
		return err
	}
	defer done()
	if err := checkVolume(w.root, dir); err != nil {
		return err
	}
	_, stamp, err := readAt(dir, name, maxRecord)
	if err != nil {
		return err
	}
	if !expected.matches(stamp) {
		return ErrConflict
	}
	if err := removeAt(dir, name, false); err != nil {
		return err
	}
	return syncDir(dir)
}

func (w *Workspace) finish(txn *os.File, j journal, outcome string) error {
	for _, entry := range j.Entries {
		expected := entry.New
		if outcome == "rolled-back" {
			expected = entry.Old
		}
		current, err := w.Inspect(entry.Target)
		if err != nil {
			return err
		}
		if current.SHA256() != expected || (current.info != nil && current.info.Mode().Perm() != os.FileMode(entry.Mode)) {
			return fmt.Errorf("%w: destination changed before finalizing transaction", ErrConflict)
		}
		if expected != "" {
			if err := w.checkTarget(entry.Target, false); err != nil {
				return err
			}
		}
	}
	current, err := w.openTransaction()
	if err != nil {
		return errors.Join(ErrConflict, err)
	}
	err = sameDirectory(txn, current)
	current.Close()
	if err != nil {
		return err
	}
	if err := w.mark(txn, outcome, "transaction outcome recorded"); err != nil {
		return err
	}
	for i := range j.Entries {
		for _, kind := range []string{"new", "old", "applied"} {
			if err := removeIfPresent(txn, stageName(kind, i)); err != nil {
				return err
			}
			if err := w.boundary("staging entry removed"); err != nil {
				return err
			}
		}
	}
	if err := syncDir(txn); err != nil {
		return err
	}
	if err := w.boundary("staging cleanup synced"); err != nil {
		return err
	}
	known := []string{"committed", "rolled-back", "rolling-back", "metadata-created", "journal.json"}
	names, err := txn.Readdirnames(len(known) + 1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if !slices.Contains(known, name) {
			return fmt.Errorf("%w: unrecognized transaction entry", ErrConflict)
		}
	}
	// Keep the final markers intact until staged payloads are gone.
	for _, name := range known {
		if err := removeIfPresent(txn, name); err != nil {
			return err
		}
	}
	if err := txn.Close(); err != nil {
		return err
	}
	if err := removeAt(w.root, transactionDir, true); err != nil {
		return err
	}
	if err := syncDir(w.root); err != nil {
		return err
	}
	return w.boundary("transaction claim retired")
}

func removeIfPresent(dir *os.File, name string) error {
	// openAt refuses links and non-regular files. An unknown object is
	// preserved even when it has an expected staging name.
	f, err := openAt(dir, name, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	f.Close()
	return removeAt(dir, name, false)
}
