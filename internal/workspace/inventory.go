package workspace

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"
)

const gitCommandTimeout = 15 * time.Second

type inventorySnapshot struct {
	Git         *Git
	Inventory   []InventoryEntry
	Limitations []string
}

func (w *Workspace) captureInventory(extraPaths []string) (inventorySnapshot, error) {
	first, err := w.captureInventoryOnce(extraPaths)
	if err != nil {
		return inventorySnapshot{}, err
	}
	if err := w.boundary("inventory first pass"); err != nil {
		return inventorySnapshot{}, err
	}
	second, err := w.captureInventoryOnce(extraPaths)
	if err != nil {
		return inventorySnapshot{}, err
	}
	if !sameSnapshot(first, second) {
		second.Limitations = addLimitation(second.Limitations, "Workspace files or Git state changed concurrently during inventory capture.")
	}
	return second, nil
}

func (w *Workspace) captureInventoryOnce(extraPaths []string) (inventorySnapshot, error) {
	gitPresent, err := existsAt(w.root, ".git")
	if err != nil {
		return inventorySnapshot{}, err
	}
	if gitPresent {
		gitBin, lookErr := w.findGit()
		if lookErr == nil {
			snap, err := w.captureGitInventory(gitBin, extraPaths)
			if err == nil {
				return snap, nil
			}
			// Degrade gracefully to limited non-Git inventory if Git cannot run.
			limited := w.captureNonGitInventory(extraPaths, "Git inspection failed; inventory is limited to explicit references without ancestry or untracked-file coverage.")
			return limited, nil
		}
		return w.captureNonGitInventory(extraPaths, "Git executable is unavailable; inventory is limited to explicit references without ancestry or untracked-file coverage."), nil
	}
	return w.captureNonGitInventory(extraPaths, "Git repository not present; inventory is limited to explicit references without ancestry or untracked-file coverage."), nil
}

func (w *Workspace) findGit() (string, error) {
	if w.gitLookup != nil {
		return w.gitLookup()
	}
	return exec.LookPath("git")
}

func (w *Workspace) captureGitInventory(gitBin string, extraPaths []string) (inventorySnapshot, error) {
	baseArgs, err := w.safeGitBaseArgs(gitBin)
	if err != nil {
		return inventorySnapshot{}, err
	}
	gitInfo := &Git{}
	if out, err := w.runGit(gitBin, append(slices.Clone(baseArgs), "rev-parse", "--verify", "-q", "HEAD")...); err == nil {
		if head := strings.TrimSpace(string(out)); head != "" {
			gitInfo.Head = &head
		}
	}
	if out, err := w.runGit(gitBin, append(slices.Clone(baseArgs), "symbolic-ref", "-q", "--short", "HEAD")...); err == nil {
		if branch := strings.TrimSpace(string(out)); branch != "" {
			gitInfo.Branch = &branch
		}
	}

	statusOut, err := w.runGit(gitBin, append(slices.Clone(baseArgs),
		"status", "--porcelain=v1", "-z", "-uall", "--ignore-submodules=none", "--no-renames")...)
	if err != nil {
		return inventorySnapshot{}, err
	}

	type xy struct{ index, worktree string }
	statusByPath := map[string]xy{}
	var limitations []string

	tokens := bytes.Split(statusOut, []byte{0})
	for i := 0; i < len(tokens); i++ {
		rec := tokens[i]
		if len(rec) < 4 || rec[2] != ' ' {
			continue
		}
		x := string(rec[0])
		y := string(rec[1])
		p := string(rec[3:])
		// Handle rename/copy records defensively even with --no-renames.
		if (x == "R" || x == "C" || y == "R" || y == "C") && i+1 < len(tokens) {
			i++
			orig := string(tokens[i])
			if isInventoryPath(orig) {
				statusByPath[orig] = xy{index: "D", worktree: " "}
			}
			if isInventoryPath(p) {
				statusByPath[p] = xy{index: "A", worktree: y}
			}
			continue
		}
		if isInventoryPath(p) {
			statusByPath[p] = xy{index: x, worktree: y}
		}
	}

	pathSet := map[string]struct{}{}
	for p := range statusByPath {
		pathSet[p] = struct{}{}
	}
	for _, p := range extraPaths {
		if isInventoryPath(p) {
			pathSet[p] = struct{}{}
		}
	}

	allPaths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		allPaths = append(allPaths, p)
	}
	slices.Sort(allPaths)

	indexOIDs := map[string]string{}
	if len(allPaths) > 0 {
		oids, err := w.readGitIndexOIDs(gitBin, baseArgs, allPaths)
		if err != nil {
			limitations = addLimitation(limitations, "Unable to read staged blob identities from the Git index.")
		} else {
			indexOIDs = oids
		}
	}

	entries := make([]InventoryEntry, 0, len(allPaths))
	for _, p := range allPaths {
		entry := InventoryEntry{Path: p}
		if st, ok := statusByPath[p]; ok {
			idx, wt := st.index, st.worktree
			entry.IndexStatus = &idx
			entry.WorktreeStatus = &wt
		} else if _, tracked := indexOIDs[p]; tracked {
			clean := " "
			entry.IndexStatus = &clean
			entry.WorktreeStatus = &clean
		}
		if oid, ok := indexOIDs[p]; ok {
			o := oid
			entry.IndexOID = &o
		}
		hash, lim := w.hashInventoryPath(p)
		entry.SHA256 = hash
		if lim != "" {
			limitations = addLimitation(limitations, lim)
		}
		entries = append(entries, entry)
	}

	if limitations == nil {
		limitations = []string{}
	}
	return inventorySnapshot{
		Git:         gitInfo,
		Inventory:   entries,
		Limitations: limitations,
	}, nil
}

func (w *Workspace) captureNonGitInventory(extraPaths []string, reason string) inventorySnapshot {
	limitations := []string{reason}
	pathSet := map[string]struct{}{}
	for _, p := range extraPaths {
		if isInventoryPath(p) {
			pathSet[p] = struct{}{}
		}
	}
	allPaths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		allPaths = append(allPaths, p)
	}
	slices.Sort(allPaths)

	entries := make([]InventoryEntry, 0, len(allPaths))
	for _, p := range allPaths {
		hash, lim := w.hashInventoryPath(p)
		if lim != "" {
			limitations = addLimitation(limitations, lim)
		}
		entries = append(entries, InventoryEntry{
			Path:   p,
			SHA256: hash,
		})
	}
	return inventorySnapshot{
		Git:         nil,
		Inventory:   entries,
		Limitations: limitations,
	}
}

// safeGitBaseArgs inspects local Git configuration passively and builds -c
// overrides to disable executable hooks, filters, diff drivers, and fsmonitor.
func (w *Workspace) safeGitBaseArgs(gitBin string) ([]string, error) {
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
	out, err := w.runGit(gitBin, "--no-optional-locks", "config", "--list", "--includes", "-z")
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
		case strings.HasPrefix(lower, "diff.") && (strings.HasSuffix(lower, ".command") || strings.HasSuffix(lower, ".textconv")):
			seen[lower] = true
			args = append(args, "-c", key+"=")
		case strings.HasPrefix(lower, "merge.") && strings.HasSuffix(lower, ".driver"):
			seen[lower] = true
			args = append(args, "-c", key+"=")
		case lower == "credential.helper":
			seen[lower] = true
			args = append(args, "-c", key+"=")
		}
	}
	return args, nil
}

func (w *Workspace) readGitIndexOIDs(gitBin string, baseArgs []string, paths []string) (map[string]string, error) {
	oids := map[string]string{}
	const chunkSize = 256
	for start := 0; start < len(paths); start += chunkSize {
		end := min(start+chunkSize, len(paths))
		args := append(slices.Clone(baseArgs), "ls-files", "--stage", "-z", "--")
		args = append(args, paths[start:end]...)
		out, err := w.runGit(gitBin, args...)
		if err != nil {
			return nil, err
		}
		for _, rec := range bytes.Split(out, []byte{0}) {
			if len(rec) == 0 {
				continue
			}
			meta, filePath, ok := bytes.Cut(rec, []byte{'\t'})
			if !ok {
				continue
			}
			fields := strings.Fields(string(meta))
			if len(fields) < 2 {
				continue
			}
			oids[string(filePath)] = fields[1]
		}
	}
	return oids, nil
}

func (w *Workspace) runGit(gitBin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, gitBin, args...)
	cmd.Dir = w.path
	cmd.Env = safeGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func safeGitEnv() []string {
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
	return env
}

func (w *Workspace) hashInventoryPath(rel string) (*string, string) {
	if isSensitivePath(rel) {
		return nil, "Sensitive paths were excluded from content hashing."
	}
	data, stamp, err := w.inspect(rel)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, ""
		case errors.Is(err, ErrUnsafePath):
			return nil, "Non-regular or linked paths were excluded from content hashing."
		default:
			return nil, "One or more workspace paths could not be read for content hashing."
		}
	}
	if isBinarySample(data) {
		return nil, "Binary files were excluded from content hashing."
	}
	sum := stamp.SHA256()
	return &sum, ""
}

func isInventoryPath(rel string) bool {
	if rel == "" || rel == StatePath || strings.HasPrefix(strings.ToLower(rel), ".wefto/connectors/") || validatePath(rel) != nil || reservedPath(rel) {
		return false
	}
	return true
}

func isSensitivePath(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return true
	}
	switch base {
	case "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", ".netrc", ".npmrc", ".pypirc", ".htpasswd", "credentials.json":
		return true
	}
	if strings.HasPrefix(base, "secrets.") || strings.HasPrefix(base, "secret.") {
		return true
	}
	switch strings.ToLower(path.Ext(base)) {
	case ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".log":
		return true
	}
	return false
}

func isBinarySample(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) >= 0
}

func addLimitation(list []string, item string) []string {
	if item == "" || slices.Contains(list, item) {
		return list
	}
	return append(list, item)
}

func sameSnapshot(a, b inventorySnapshot) bool {
	if !sameGit(a.Git, b.Git) || len(a.Inventory) != len(b.Inventory) {
		return false
	}
	for i := range a.Inventory {
		if !sameInventoryEntry(a.Inventory[i], b.Inventory[i]) {
			return false
		}
	}
	return true
}

func sameGit(a, b *Git) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return samePtr(a.Head, b.Head) && samePtr(a.Branch, b.Branch)
}

func sameInventoryEntry(a, b InventoryEntry) bool {
	return a.Path == b.Path &&
		samePtr(a.IndexStatus, b.IndexStatus) &&
		samePtr(a.WorktreeStatus, b.WorktreeStatus) &&
		samePtr(a.IndexOID, b.IndexOID) &&
		samePtr(a.SHA256, b.SHA256)
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
