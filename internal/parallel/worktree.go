package parallel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	parallelMetaDir = ".wefto/parallel"
	gitTimeout      = 20 * time.Second
)

var commitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
var workerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// Provision creates a new isolated parallel assignment (using an inert detached
// Git worktree when parent is a Git repository with HEAD, or directory_copy
// fallback otherwise) and persists its metadata under .wefto/parallel/<worker>.json.
func Provision(parent *workspace.Workspace, workerID, taskID, isolatedDir string, ownedPaths []string) (Assignment, error) {
	workerID = strings.TrimSpace(workerID)
	taskID = strings.TrimSpace(taskID)
	if !workerIDPattern.MatchString(workerID) || !workerIDPattern.MatchString(taskID) || len(ownedPaths) == 0 {
		return Assignment{}, fmt.Errorf("%w: valid worker_id, task_id, and non-empty owned_paths are required", ErrInvalidScope)
	}
	activePeers, err := ListAssignments(parent)
	if err != nil {
		return Assignment{}, err
	}

	normalized := make([]string, 0, len(ownedPaths))
	for _, p := range ownedPaths {
		clean := filepath.ToSlash(strings.TrimSpace(p))
		if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") ||
			strings.HasPrefix(clean, ".wefto") || strings.HasPrefix(clean, ".git") || workspace.IsSensitivePath(clean) {
			return Assignment{}, fmt.Errorf("%w: unsafe, reserved, or sensitive owned path %q", ErrInvalidScope, p)
		}
		if !slices.Contains(normalized, clean) {
			normalized = append(normalized, clean)
		}
	}
	slices.Sort(normalized)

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

	if strings.TrimSpace(isolatedDir) == "" {
		parentHash := sha256Hex([]byte(parent.Path()))[:12]
		isolatedDir = filepath.Join(os.TempDir(), "wefto-parallel-"+parentHash, workerID)
	} else {
		abs, err := filepath.Abs(isolatedDir)
		if err != nil {
			return Assignment{}, err
		}
		isolatedDir = abs
	}
	if isolatedDir == parent.Path() || strings.HasPrefix(isolatedDir, parent.Path()+string(filepath.Separator)) {
		return Assignment{}, fmt.Errorf("%w: isolated workspace directory must be outside the parent workspace", ErrInvalidScope)
	}

	var assignment Assignment
	if gitBin, head, ok := detectGitWithHead(parent.Path()); ok {
		assignment, err = createGitWorktreeAssignment(parent, gitBin, head, workerID, taskID, isolatedDir, normalized)
	} else {
		assignment, err = CreateAssignment(parent, workerID, taskID, isolatedDir, normalized, activePeers)
	}
	if err != nil {
		return Assignment{}, err
	}

	if err := saveAssignment(parent.Path(), assignment); err != nil {
		_ = CancelAssignment(assignment)
		return Assignment{}, err
	}
	return assignment, nil
}

// ListAssignments reads all persisted parallel assignments from .wefto/parallel/.
func ListAssignments(parent *workspace.Workspace) ([]Assignment, error) {
	dir := filepath.Join(parent.Path(), filepath.FromSlash(parallelMetaDir))
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Assignment{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Assignment{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || entry.Type()&fs.ModeSymlink != 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var a Assignment
		if err := json.Unmarshal(raw, &a); err != nil || a.WorkerID == "" {
			return nil, fmt.Errorf("%w: corrupt assignment metadata %s", ErrInvalidScope, entry.Name())
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(x, y Assignment) int { return strings.Compare(x.WorkerID, y.WorkerID) })
	return out, nil
}

// LoadAssignment retrieves one persisted assignment by workerID.
func LoadAssignment(parent *workspace.Workspace, workerID string) (Assignment, error) {
	workerID = strings.TrimSpace(workerID)
	if !workerIDPattern.MatchString(workerID) {
		return Assignment{}, fmt.Errorf("%w: invalid worker ID", ErrInvalidScope)
	}
	raw, err := parent.ReadFile(parallelMetaDir + "/" + workerID + ".json")
	if errors.Is(err, fs.ErrNotExist) {
		return Assignment{}, ErrNotFound
	}
	if err != nil {
		return Assignment{}, err
	}
	var a Assignment
	if err := json.Unmarshal(raw, &a); err != nil {
		return Assignment{}, fmt.Errorf("%w: invalid assignment metadata", ErrInvalidScope)
	}
	if a.WorkerID != workerID || a.ParentDir != parent.Path() {
		return Assignment{}, ErrInvalidScope
	}
	return a, nil
}

// ReconcileByID loads a persisted assignment and reconciles it without mutating parent files.
func ReconcileByID(parent *workspace.Workspace, workerID string) (Reconciliation, error) {
	a, err := LoadAssignment(parent, workerID)
	if err != nil {
		return Reconciliation{}, err
	}
	return Reconcile(parent, a)
}

// CancelByID removes the isolated worktree/directory and deletes its persisted metadata.
func CancelByID(parent *workspace.Workspace, workerID string) (Assignment, error) {
	a, err := LoadAssignment(parent, workerID)
	if err != nil {
		return Assignment{}, err
	}
	if err := CancelAssignment(a); err != nil {
		return a, err
	}
	metaPath := filepath.Join(parent.Path(), filepath.FromSlash(parallelMetaDir), workerID+".json")
	if err := os.Remove(metaPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return a, err
	}
	return a, nil
}

func saveAssignment(parentPath string, a Assignment) error {
	dir := filepath.Join(parentPath, filepath.FromSlash(parallelMetaDir))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dst := filepath.Join(dir, a.WorkerID+".json")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func createGitWorktreeAssignment(parent *workspace.Workspace, gitBin, head, workerID, taskID, isolatedDir string, normalized []string) (Assignment, error) {
	records, err := parent.ReadRecords()
	if err != nil {
		return Assignment{}, err
	}
	if err := reserveDirectory(parent.Path(), isolatedDir); err != nil {
		return Assignment{}, err
	}
	baseArgs, err := inertGitArgs(gitBin, parent.Path())
	if err != nil {
		return Assignment{}, err
	}
	addArgs := append(slices.Clone(baseArgs), "worktree", "add", "--detach", isolatedDir, head)
	if _, err := runInertGit(gitBin, parent.Path(), addArgs...); err != nil {
		return Assignment{}, fmt.Errorf("git worktree add: %w", err)
	}

	cleanupOnErr := func() {
		_ = removeGitWorktree(gitBin, parent.Path(), isolatedDir)
	}

	// Ensure isolated workspace has its own .wefto metadata (init if uncommitted in HEAD).
	workerWS, err := workspace.Open(isolatedDir)
	if err != nil {
		cleanupOnErr()
		return Assignment{}, err
	}
	defer workerWS.Close()
	if _, err := workerWS.ReadRecords(); err != nil {
		if _, initErr := workerWS.Init(false); initErr != nil {
			cleanupOnErr()
			return Assignment{}, initErr
		}
	}

	// Snapshot parent's live bytes for each owned path into baseDigests and mirror them into the worktree.
	baseDigests := make(map[string]string, len(normalized))
	for _, rel := range normalized {
		data, err := parent.ReadFile(rel)
		dst := filepath.Join(isolatedDir, filepath.FromSlash(rel))
		if errors.Is(err, fs.ErrNotExist) {
			baseDigests[rel] = ""
			_ = os.Remove(dst)
			continue
		}
		if err != nil {
			cleanupOnErr()
			return Assignment{}, err
		}
		baseDigests[rel] = sha256Hex(data)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			cleanupOnErr()
			return Assignment{}, err
		}
		if err := os.WriteFile(dst, data, 0600); err != nil {
			cleanupOnErr()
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
		BaseHead:          head,
		BaseDigests:       baseDigests,
		IsolationMode:     ModeGitWorktree,
		OSIsolation:       IsolationNotice,
	})
}

func detectGitWithHead(dir string) (string, string, bool) {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return "", "", false
	}
	gitBin, err := execLookGit()
	if err != nil {
		return "", "", false
	}
	baseArgs, err := inertGitArgs(gitBin, dir)
	if err != nil {
		return "", "", false
	}
	out, err := runInertGit(gitBin, dir, append(slices.Clone(baseArgs), "rev-parse", "--verify", "-q", "HEAD")...)
	if err != nil {
		return "", "", false
	}
	head := strings.TrimSpace(string(out))
	if head == "" {
		return "", "", false
	}
	return gitBin, head, true
}

func listWorktreeDirtyPaths(worktreeDir, baseHead string) ([]string, error) {
	gitBin, err := execLookGit()
	if err != nil {
		return nil, err
	}
	baseArgs, err := inertGitArgs(gitBin, worktreeDir)
	if err != nil {
		return nil, err
	}
	out, err := runInertGit(gitBin, worktreeDir, append(slices.Clone(baseArgs),
		"status", "--porcelain=v1", "-z", "-uall", "--ignore-submodules=none", "--no-renames")...)
	if err != nil {
		return nil, err
	}
	if !commitID.MatchString(baseHead) {
		return nil, ErrInvalidScope
	}
	committed, err := runInertGit(gitBin, worktreeDir, append(slices.Clone(baseArgs),
		"diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", baseHead, "HEAD", "--")...)
	if err != nil {
		return nil, err
	}
	paths := strings.Split(strings.TrimSuffix(string(committed), "\x00"), "\x00")
	if len(committed) == 0 {
		paths = nil
	}
	tokens := bytes.Split(out, []byte{0})
	for i := 0; i < len(tokens); i++ {
		rec := tokens[i]
		if len(rec) < 4 || rec[2] != ' ' {
			continue
		}
		x, y := rec[0], rec[1]
		p := string(rec[3:])
		if (x == 'R' || x == 'C' || y == 'R' || y == 'C') && i+1 < len(tokens) {
			i++
			orig := string(tokens[i])
			if orig != "" && !slices.Contains(paths, orig) {
				paths = append(paths, orig)
			}
		}
		if p != "" && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

func removeGitWorktree(gitBin, parentDir, isolatedDir string) error {
	baseArgs, err := inertGitArgs(gitBin, parentDir)
	if err != nil {
		return err
	}
	_, removeErr := runInertGit(gitBin, parentDir, append(slices.Clone(baseArgs), "worktree", "remove", "--force", isolatedDir)...)
	return removeErr
}

func execLookGit() (string, error) {
	return exec.LookPath("git")
}

func inertGitArgs(gitBin, dir string) ([]string, error) {
	args := []string{
		"--no-optional-locks",
		"-c", "core.fsmonitor=false",
		"-c", "core.untrackedCache=false",
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.pager=cat",
		"-c", "core.sshCommand=false",
		"-c", "diff.external=",
		"-c", "status.renames=false",
	}
	out, err := runInertGit(gitBin, dir, "--no-optional-locks", "config", "--list", "--includes", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, item := range bytes.Split(out, []byte{0}) {
		if len(item) == 0 {
			continue
		}
		key, _, _ := strings.Cut(string(item), "\n")
		lower := strings.ToLower(key)
		if seen[lower] {
			continue
		}
		switch {
		case strings.HasPrefix(lower, "filter.") && (strings.HasSuffix(lower, ".clean") || strings.HasSuffix(lower, ".smudge") || strings.HasSuffix(lower, ".process")):
			seen[lower] = true
			args = append(args, "-c", key+"=")
		case strings.HasPrefix(lower, "filter.") && strings.HasSuffix(lower, ".required"):
			seen[lower] = true
			args = append(args, "-c", key+"=false")
		}
	}
	return args, nil
}

func runInertGit(gitBin, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gitBin, args...)
	cmd.Dir = dir
	env := []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	}
	for _, key := range []string{"PATH", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT", "WINDIR", "COMSPEC"} {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
