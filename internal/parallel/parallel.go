// Package parallel implements explicitly scoped isolated work areas with
// separate workspace state/locks and human-reviewed reconciliation.
// File separation does not provide OS process sandboxing.
package parallel

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	IsolationNotice = "Directory-level file and state/lock separation only; processes share OS user privileges and are not sandboxed."
	ModeDirectory   = "directory_copy"
	ModeGitWorktree = "git_worktree"
)

var (
	ErrConflict       = errors.New("parallel assignment or reconciliation conflict")
	ErrInvalidScope   = errors.New("invalid parallel task ownership scope")
	ErrStaleBase      = errors.New("parent workspace revision advanced past base revision")
	ErrWorkerRecovery = errors.New("isolated worker has an interrupted transaction")
	ErrNotFound       = errors.New("parallel worker assignment not found")
)

type Assignment struct {
	DirectoryID       string            `json:"directory_id,omitempty"`
	SchemaVersion     int               `json:"schema_version"`
	WorkerID          string            `json:"worker_id"`
	TaskID            string            `json:"task_id"`
	ParentDir         string            `json:"parent_dir"`
	IsolatedWorkspace string            `json:"isolated_workspace"`
	OwnedPaths        []string          `json:"owned_paths"`
	BaseRevision      int               `json:"base_revision"`
	BaseHead          string            `json:"base_head,omitempty"`
	BaseDigests       map[string]string `json:"base_digests"`
	IsolationMode     string            `json:"isolation_mode"`
	OSIsolation       string            `json:"os_isolation"`
}

type ReconcileChange struct {
	Path   string `json:"path"`
	Action string `json:"action"` // "create", "update", "delete"
	SHA256 string `json:"sha256,omitempty"`
}

type ReconcileConflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Reconciliation struct {
	WorkerID         string              `json:"worker_id"`
	TaskID           string              `json:"task_id"`
	BaseRevision     int                 `json:"base_revision"`
	ParentRevision   int                 `json:"parent_revision"`
	Accepted         []ReconcileChange   `json:"accepted"`
	Conflicts        []ReconcileConflict `json:"conflicts"`
	RequiresReview   bool                `json:"requires_review"`
	IsolationWarning string              `json:"isolation_warning"`
}

// CreateAssignment declares explicit path ownership and base revision, then
// provisions an isolated workspace directory with its own .wefto state/lock
// and copies only the declared owned files (excluding secrets and parent state).
func CreateAssignment(parent *workspace.Workspace, workerID, taskID, isolatedDir string, ownedPaths []string, activePeers []Assignment) (Assignment, error) {
	if strings.TrimSpace(workerID) == "" || strings.TrimSpace(taskID) == "" || len(ownedPaths) == 0 {
		return Assignment{}, fmt.Errorf("%w: worker_id, task_id, and non-empty owned_paths are required", ErrInvalidScope)
	}
	records, err := parent.ReadRecords()
	if err != nil {
		return Assignment{}, err
	}

	normalized := make([]string, 0, len(ownedPaths))
	for _, p := range ownedPaths {
		clean := filepath.ToSlash(strings.TrimSpace(p))
		if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") || strings.HasPrefix(clean, ".wefto") || strings.HasPrefix(clean, ".git") {
			return Assignment{}, fmt.Errorf("%w: unsafe or reserved owned path %q", ErrInvalidScope, p)
		}
		if !slices.Contains(normalized, clean) {
			normalized = append(normalized, clean)
		}
	}
	slices.Sort(normalized)

	// Reject overlapping ownership across concurrent active workers.
	for _, peer := range activePeers {
		if peer.WorkerID == workerID {
			return Assignment{}, fmt.Errorf("%w: duplicate worker ID %q", ErrConflict, workerID)
		}
		for _, p := range normalized {
			if slices.Contains(peer.OwnedPaths, p) {
				return Assignment{}, fmt.Errorf("%w: path %q is already owned by worker %q", ErrConflict, p, peer.WorkerID)
			}
		}
	}

	if err := reserveDirectory(parent.Path(), isolatedDir); err != nil {
		return Assignment{}, err
	}
	workerWS, err := workspace.Open(isolatedDir)
	if err != nil {
		return Assignment{}, err
	}
	defer workerWS.Close()
	if _, err := workerWS.Init(false); err != nil {
		return Assignment{}, err
	}

	baseDigests := make(map[string]string, len(normalized))
	for _, rel := range normalized {
		data, err := parent.ReadFile(rel)
		if errors.Is(err, fs.ErrNotExist) {
			baseDigests[rel] = ""
			continue
		}
		if err != nil {
			return Assignment{}, err
		}
		baseDigests[rel] = sha256Hex(data)
		dst := filepath.Join(isolatedDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return Assignment{}, err
		}
		if err := os.WriteFile(dst, data, 0600); err != nil {
			return Assignment{}, err
		}
	}

	return markOwned(workerWS, Assignment{
		SchemaVersion:     1,
		WorkerID:          workerID,
		TaskID:            taskID,
		ParentDir:         parent.Path(),
		IsolatedWorkspace: workerWS.Path(),
		OwnedPaths:        normalized,
		BaseRevision:      records.State.Revision,
		BaseDigests:       baseDigests,
		IsolationMode:     ModeDirectory,
		OSIsolation:       IsolationNotice,
	})
}

// Reconcile compares the isolated worker against the parent workspace and
// base revision without auto-merging conflicts or overwriting parent edits.
func Reconcile(parent *workspace.Workspace, a Assignment) (Reconciliation, error) {
	parentRecs, err := parent.ReadRecords()
	if err != nil {
		return Reconciliation{}, err
	}
	rec := Reconciliation{
		WorkerID:         a.WorkerID,
		TaskID:           a.TaskID,
		BaseRevision:     a.BaseRevision,
		ParentRevision:   parentRecs.State.Revision,
		Accepted:         []ReconcileChange{},
		Conflicts:        []ReconcileConflict{},
		RequiresReview:   true,
		IsolationWarning: IsolationNotice,
	}

	// Detect interrupted transaction in the worker directory.
	if _, err := os.Lstat(filepath.Join(a.IsolatedWorkspace, ".wefto-transaction")); err == nil {
		rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
			Path:   ".wefto-transaction",
			Reason: "Worker crashed with an incomplete transaction; inspect before reconciling.",
		})
		return rec, ErrWorkerRecovery
	}

	workerWS, err := workspace.Open(a.IsolatedWorkspace)
	if err != nil {
		return rec, err
	}
	defer workerWS.Close()
	if _, err := workerWS.ReadRecords(); err != nil {
		return rec, err
	}

	if parentRecs.State.Revision != a.BaseRevision {
		rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
			Path:   workspace.StatePath,
			Reason: fmt.Sprintf("Parent state revision advanced from %d to %d.", a.BaseRevision, parentRecs.State.Revision),
		})
	}

	// Check for unauthorized out-of-scope files modified/created in the worker.
	if a.IsolationMode == ModeGitWorktree {
		dirtyPaths, gitErr := listWorktreeDirtyPaths(a.IsolatedWorkspace, a.BaseHead)
		if gitErr != nil {
			rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
				Path:   ".git",
				Reason: "Unable to inspect isolated Git worktree status safely.",
			})
		} else {
			for _, slash := range dirtyPaths {
				if slash == workspace.StatePath || strings.HasPrefix(slash, ".wefto/") || slices.Contains(a.OwnedPaths, slash) {
					continue
				}
				rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
					Path:   slash,
					Reason: "File modified outside declared worker ownership scope.",
				})
			}
		}
	} else {
		baselineSet := map[string]bool{
			"AGENTS.md": true, "README.md": true,
		}
		_ = filepath.WalkDir(a.IsolatedWorkspace, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == ".wefto" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(a.IsolatedWorkspace, p)
			if err != nil {
				return nil
			}
			slash := filepath.ToSlash(rel)
			if baselineSet[slash] || slices.Contains(a.OwnedPaths, slash) {
				return nil
			}
			rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
				Path:   slash,
				Reason: "File modified outside declared worker ownership scope.",
			})
			return nil
		})
	}

	// Evaluate every owned path against base digest and current parent state.
	for _, rel := range a.OwnedPaths {
		baseSum := a.BaseDigests[rel]
		parentSum, parentErr := fileDigest(parent, rel)
		if parentErr != nil {
			return rec, parentErr
		}
		workerSum, workerErr := fileDigest(workerWS, rel)
		if workerErr != nil {
			return rec, workerErr
		}
		if workerSum == baseSum {
			continue // worker made no change to this path
		}
		if parentSum != baseSum {
			rec.Conflicts = append(rec.Conflicts, ReconcileConflict{
				Path:   rel,
				Reason: "Overlapping edit: parent file changed since base revision.",
			})
			continue
		}
		action := "update"
		switch {
		case baseSum == "" && workerSum != "":
			action = "create"
		case baseSum != "" && workerSum == "":
			action = "delete"
		}
		rec.Accepted = append(rec.Accepted, ReconcileChange{
			Path:   rel,
			Action: action,
			SHA256: workerSum,
		})
	}

	slices.SortFunc(rec.Conflicts, func(x, y ReconcileConflict) int {
		if x.Path != y.Path {
			return strings.Compare(x.Path, y.Path)
		}
		return strings.Compare(x.Reason, y.Reason)
	})
	if len(rec.Conflicts) > 0 {
		if parentRecs.State.Revision != a.BaseRevision && len(rec.Conflicts) == 1 && rec.Conflicts[0].Path == workspace.StatePath {
			return rec, ErrStaleBase
		}
		return rec, ErrConflict
	}
	return rec, nil
}

// CancelAssignment removes an isolated worker directory or detached Git worktree
// while guaranteeing parent workspace files and Git index remain untouched.
func CancelAssignment(a Assignment) error {
	if err := verifyAt(a, a.IsolatedWorkspace); err != nil {
		return err
	}
	// Detach the worker from its reusable path and check the moved object
	// before recursively removing it. A concurrently replaced directory is
	// preserved for inspection.
	holding, err := os.MkdirTemp(filepath.Dir(a.IsolatedWorkspace), ".wefto-cancel-")
	if err != nil {
		return err
	}
	defer os.Remove(holding)
	detached := filepath.Join(holding, "worker")
	var gitBin string
	switch a.IsolationMode {
	case ModeGitWorktree:
		gitBin, err = execLookGit()
		if err != nil {
			return err
		}
		args, err := inertGitArgs(gitBin, a.ParentDir)
		if err != nil {
			return err
		}
		if _, err := runInertGit(gitBin, a.ParentDir, append(args, "worktree", "move", a.IsolatedWorkspace, detached)...); err != nil {
			return err
		}
	case ModeDirectory:
		if err := os.Rename(a.IsolatedWorkspace, detached); err != nil {
			return err
		}
	default:
		return ErrInvalidScope
	}
	if err := verifyAt(a, detached); err != nil {
		return fmt.Errorf("inspect preserved directory %s: %w", detached, err)
	}
	if a.IsolationMode == ModeGitWorktree {
		return removeGitWorktree(gitBin, a.ParentDir, detached)
	}
	return os.RemoveAll(detached)
}

func fileDigest(w *workspace.Workspace, rel string) (string, error) {
	data, err := w.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return sha256Hex(data), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

// EqualBytes is a small helper for verifying parent preservation in reconciliation callers.
func EqualBytes(a, b []byte) bool { return bytes.Equal(a, b) }
