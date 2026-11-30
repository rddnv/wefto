package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	maxVerifyOutputBytes = 16 << 10
	maxVerifyInputs      = 1000
)

var (
	ErrVerificationIncomplete = errors.New("verification is incomplete")
	ErrAuthorizationRequired  = errors.New("explicit authorization is required to run checks")
)

type DoctorFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type DoctorResult struct {
	Findings []DoctorFinding `json:"findings"`
}

type CheckPlanEntry struct {
	ID                 string   `json:"id"`
	ResolvedExecutable string   `json:"resolved_executable"`
	Argv               []string `json:"argv"`
	CWD                string   `json:"cwd"`
	TimeoutSeconds     int      `json:"timeout_seconds"`
}

type VerifyResult struct {
	Plan           []CheckPlanEntry `json:"plan,omitempty"`
	Checks         []Evidence       `json:"checks,omitempty"`
	EvidenceStatus string           `json:"evidence_status,omitempty"`
}

// Diagnose runs read-only diagnostics on a discovered workspace without
// executing repository code or mutating files.
func Diagnose(start string, explicit bool) (DoctorResult, error) {
	res := DoctorResult{Findings: []DoctorFinding{}}
	w, err := Discover(start, explicit)
	if err != nil {
		if errors.Is(err, ErrRecovery) {
			res.Findings = append(res.Findings, DoctorFinding{
				ID:       "interrupted-transaction",
				Severity: "error",
				Message:  "An interrupted transaction directory exists and requires recovery.",
			})
			return res, ErrRecovery
		}
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "workspace-discovery",
			Severity: "error",
			Message:  "Workspace could not be discovered.",
		})
		return res, err
	}
	defer w.Close()
	return w.Doctor()
}

// Doctor inspects an open workspace read-only and returns structured findings
// alongside any diagnosed workspace error (exit 3) or conflict (exit 4).
func (w *Workspace) Doctor() (DoctorResult, error) {
	res := DoctorResult{Findings: []DoctorFinding{}}
	var (
		hasConflict  bool
		hasWorkspace bool
	)

	res.Findings = append(res.Findings, DoctorFinding{
		ID:       "workspace-discovery",
		Severity: "info",
		Message:  "Workspace root discovered safely.",
	})

	pending, err := existsAt(w.root, transactionDir)
	if err != nil {
		hasConflict = true
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "transaction-check",
			Severity: "error",
			Message:  "Unable to inspect transaction directory safely.",
		})
	} else if pending {
		hasConflict = true
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "interrupted-transaction",
			Severity: "error",
			Message:  "An interrupted transaction exists in .wefto-transaction and requires recovery.",
		})
	}

	var cfg Config
	var manifest Manifest
	cfgValid := false
	manifestValid := false

	if data, err := w.ReadFile(ConfigPath); err != nil {
		if errors.Is(err, ErrUnsafePath) {
			hasConflict = true
		} else {
			hasWorkspace = true
		}
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-config",
			Severity: "error",
			Message:  "Workspace configuration file is missing or unreadable.",
		})
	} else if parsed, err := ParseConfig(data); err != nil {
		hasWorkspace = true
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-config",
			Severity: "error",
			Message:  "Workspace configuration failed v1 schema validation.",
		})
	} else {
		cfg = parsed
		cfgValid = true
	}

	if data, err := w.ReadFile(StatePath); err != nil {
		if errors.Is(err, ErrUnsafePath) {
			hasConflict = true
		} else {
			hasWorkspace = true
		}
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-state",
			Severity: "error",
			Message:  "Workspace state file is missing or unreadable.",
		})
	} else if _, err := ParseState(data); err != nil {
		hasWorkspace = true
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-state",
			Severity: "error",
			Message:  "Workspace state failed v1 schema validation.",
		})
	}

	if data, err := w.ReadFile(ManifestPath); err != nil {
		if errors.Is(err, ErrUnsafePath) {
			hasConflict = true
		} else {
			hasWorkspace = true
		}
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-manifest",
			Severity: "error",
			Message:  "Workspace manifest is missing or unreadable.",
		})
	} else if parsed, err := ParseManifest(data); err != nil {
		hasWorkspace = true
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-manifest",
			Severity: "error",
			Message:  "Workspace manifest failed v1 schema validation.",
		})
	} else {
		manifest = parsed
		manifestValid = true
		if manifest.Migration != nil {
			hasConflict = true
			res.Findings = append(res.Findings, DoctorFinding{
				ID:       "pending-migration",
				Severity: "error",
				Message:  "Manifest records an active migration that blocks mutation.",
			})
		}
	}

	if data, err := w.ReadFile(MemoryPath); err != nil {
		if errors.Is(err, ErrUnsafePath) {
			hasConflict = true
		} else {
			hasWorkspace = true
		}
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-memory",
			Severity: "error",
			Message:  "Workspace memory file is missing or unreadable.",
		})
	} else if len(data) == 0 {
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schema-memory",
			Severity: "warning",
			Message:  "Workspace memory file is empty.",
		})
	}

	if !hasWorkspace && !hasConflict {
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "schemas",
			Severity: "info",
			Message:  "All workspace v1 records are valid.",
		})
	}

	if manifestValid {
		paths := make([]string, 0, len(manifest.Files))
		for p := range manifest.Files {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		for _, p := range paths {
			stamp, err := w.Inspect(p)
			if errors.Is(err, ErrUnsafePath) {
				hasConflict = true
				res.Findings = append(res.Findings, DoctorFinding{
					ID:       "path-safety",
					Severity: "error",
					Message:  "A managed or baseline workspace path uses an unsafe link or invalid target.",
				})
				break
			}
			if err != nil || stamp.info == nil {
				res.Findings = append(res.Findings, DoctorFinding{
					ID:       "baseline-files",
					Severity: "warning",
					Message:  fmt.Sprintf("Manifest path %s is missing or unreadable.", p),
				})
			}
		}
	}

	gitPresent, err := existsAt(w.root, ".git")
	if err == nil && gitPresent {
		if _, lookErr := w.findGit(); lookErr == nil {
			res.Findings = append(res.Findings, DoctorFinding{
				ID:       "git-availability",
				Severity: "info",
				Message:  "Git repository and executable are available.",
			})
		} else {
			res.Findings = append(res.Findings, DoctorFinding{
				ID:       "git-availability",
				Severity: "warning",
				Message:  "Git repository is present, but the git executable is unavailable on PATH.",
			})
		}
	} else {
		res.Findings = append(res.Findings, DoctorFinding{
			ID:       "git-availability",
			Severity: "warning",
			Message:  "No Git repository detected; checkpoints use limited reference coverage.",
		})
	}

	if cfgValid {
		res.Findings = append(res.Findings, w.connectorDiagnostics()...)
		for _, check := range cfg.Checks {
			resolved, resolveErr := w.resolveCheckExecutable(check.Argv[0])
			if resolveErr != nil || resolved == "" {
				res.Findings = append(res.Findings, DoctorFinding{
					ID:       "check-tool-" + check.ID,
					Severity: "warning",
					Message:  fmt.Sprintf("Executable for configured check %s is unavailable.", check.ID),
				})
			}
		}
	}

	if hasConflict {
		return res, ErrRecovery
	}
	if hasWorkspace {
		return res, ErrInvalid
	}
	return res, nil
}

// Verify resolves selected configured checks, requires explicit allowRun
// authorization before spawning any process, runs authorized checks with
// bounded output and timeouts, persists attributable evidence to the active
// task, and computes freshness on reread.
func (w *Workspace) Verify(selectedIDs []string, allowRun bool) (VerifyResult, error) {
	return w.VerifyWithOptions(selectedIDs, nil, allowRun)
}

// VerifyWithOptions extends Verify with explicit skipped check IDs that are
// persisted as "skipped" evidence without spawning external processes.
func (w *Workspace) VerifyWithOptions(selectedIDs []string, skippedIDs []string, allowRun bool) (VerifyResult, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return VerifyResult{}, err
	}

	skipped, err := selectExplicitChecks(records.Config.Checks, skippedIDs)
	if err != nil {
		return VerifyResult{}, err
	}
	skippedSet := make(map[string]bool, len(skipped))
	for _, c := range skipped {
		skippedSet[c.ID] = true
	}

	var selected []Check
	switch {
	case len(selectedIDs) > 0:
		selected, err = selectExplicitChecks(records.Config.Checks, selectedIDs)
		if err != nil {
			return VerifyResult{}, err
		}
		for _, c := range selected {
			if skippedSet[c.ID] {
				return VerifyResult{}, fmt.Errorf("%w: check ID cannot be both selected and skipped", ErrArgument)
			}
		}
	case len(skipped) > 0:
		if allowRun {
			for _, c := range records.Config.Checks {
				if !skippedSet[c.ID] {
					selected = append(selected, c)
				}
			}
		}
	default:
		selected = slices.Clone(records.Config.Checks)
	}

	active := findActiveTask(&records.State)
	if len(selected) == 0 && len(skipped) == 0 {
		return VerifyResult{
			Checks:         []Evidence{},
			EvidenceStatus: w.EvidenceStatus(active),
		}, ErrVerificationIncomplete
	}

	plan := make([]CheckPlanEntry, 0, len(selected))
	for _, check := range selected {
		resolved, _ := w.resolveCheckExecutable(check.Argv[0])
		plan = append(plan, CheckPlanEntry{
			ID:                 check.ID,
			ResolvedExecutable: resolved,
			Argv:               redactArgv(check.Argv),
			CWD:                check.CWD,
			TimeoutSeconds:     check.Timeout,
		})
	}

	if len(selected) > 0 && !allowRun {
		return VerifyResult{Plan: plan}, ErrAuthorizationRequired
	}
	if active == nil {
		return VerifyResult{}, fmt.Errorf("%w: an active task is required before recording verification evidence", ErrConflict)
	}

	results := make([]Evidence, 0, len(selected)+len(skipped))
	allPassed := len(skipped) == 0
	anyMutatedDuringRun := false

	for i, check := range selected {
		ev, mutated := w.runSingleCheck(check, plan[i].ResolvedExecutable)
		if ev.Outcome != "passed" || mutated {
			allPassed = false
		}
		if mutated {
			anyMutatedDuringRun = true
		}
		results = append(results, ev)
	}
	for _, check := range skipped {
		results = append(results, w.skippedCheckEvidence(check))
	}

	// Persist all executed and skipped outcomes onto the active task in one revisioned write.
	state, stamp, err := w.ReadState()
	if err != nil {
		return VerifyResult{Checks: results}, err
	}
	liveActive := findActiveTask(&state)
	if liveActive == nil {
		return VerifyResult{Checks: results}, fmt.Errorf("%w: active task no longer exists", ErrConflict)
	}
	for _, ev := range results {
		liveActive.Evidence = upsertEvidence(liveActive.Evidence, ev)
	}
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return VerifyResult{Checks: results}, err
	}

	// Re-read state and compute freshness against live inputs.
	freshRecords, err := w.ReadRecords()
	if err != nil {
		return VerifyResult{Checks: results}, err
	}
	freshStatus := w.EvidenceStatus(findActiveTask(&freshRecords.State))
	if anyMutatedDuringRun && freshStatus == "current" {
		freshStatus = "stale"
	}

	out := VerifyResult{
		Checks:         results,
		EvidenceStatus: freshStatus,
	}
	if !allPassed || freshStatus != "current" {
		return out, ErrVerificationIncomplete
	}
	return out, nil
}

func selectExplicitChecks(configured []Check, requested []string) ([]Check, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	byID := make(map[string]Check, len(configured))
	for _, c := range configured {
		byID[c.ID] = c
	}
	seen := map[string]bool{}
	selected := make([]Check, 0, len(requested))
	for _, id := range requested {
		if !idPattern.MatchString(id) {
			return nil, fmt.Errorf("%w: invalid check ID", ErrArgument)
		}
		check, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: unknown check ID", ErrArgument)
		}
		if !seen[id] {
			seen[id] = true
			selected = append(selected, check)
		}
	}
	return selected, nil
}

func (w *Workspace) skippedCheckEvidence(check Check) Evidence {
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	return Evidence{
		ID:          check.ID,
		Command:     strings.Join(redactArgv(check.Argv), " "),
		Outcome:     "skipped",
		TestedAt:    now().UTC().Format(time.RFC3339),
		Inputs:      []Input{},
		Summary:     "Check explicitly skipped by caller.",
		Limitations: []string{"Check was explicitly skipped and did not run."},
	}
}

func (w *Workspace) resolveCheckExecutable(arg0 string) (string, error) {
	if strings.TrimSpace(arg0) == "" || strings.ContainsRune(arg0, 0) {
		return "", ErrUnsafePath
	}
	// Path-qualified executable: either explicit absolute path or explicit workspace-relative path.
	if strings.ContainsAny(arg0, "/\\") {
		if filepath.IsAbs(arg0) {
			info, err := os.Stat(arg0)
			if err != nil || !info.Mode().IsRegular() {
				return "", exec.ErrNotFound
			}
			return arg0, nil
		}
		rel := filepath.ToSlash(arg0)
		rel = strings.TrimPrefix(rel, "./")
		if err := validatePath(rel); err != nil {
			return "", ErrUnsafePath
		}
		stamp, err := w.Inspect(rel)
		if err != nil || stamp.info == nil || !stamp.info.Mode().IsRegular() {
			return "", exec.ErrNotFound
		}
		return filepath.Join(w.path, filepath.FromSlash(rel)), nil
	}
	// Bare executable name: resolve only through trusted non-workspace PATH directories.
	pathEnv := os.Getenv("PATH")
	for _, entry := range filepath.SplitList(pathEnv) {
		if entry == "" || entry == "." {
			continue
		}
		absEntry, err := filepath.Abs(entry)
		if err != nil {
			continue
		}
		if realEntry, err := filepath.EvalSymlinks(absEntry); err == nil && realEntry == w.path {
			continue
		}
		candidate := filepath.Join(absEntry, arg0)
		if found, ok := executableAt(candidate); ok {
			return found, nil
		}
	}
	return "", exec.ErrNotFound
}

func executableAt(candidate string) (string, bool) {
	candidates := []string{candidate}
	if filepath.Separator == '\\' && filepath.Ext(candidate) == "" {
		candidates = append(candidates, candidate+".exe", candidate+".cmd", candidate+".bat")
	}
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if filepath.Separator != '\\' && info.Mode()&0111 == 0 {
			continue
		}
		return path, true
	}
	return "", false
}

func (w *Workspace) runSingleCheck(check Check, resolvedExe string) (Evidence, bool) {
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	testedAt := now().UTC().Format(time.RFC3339)
	displayCmd := strings.Join(redactArgv(check.Argv), " ")

	beforeInputs, beforeSet, beforeIndex, beforeLim := w.snapshotVerifyInputs()
	if resolvedExe == "" {
		var lims []string
		if beforeLim != "" {
			lims = append(lims, beforeLim)
		}
		return Evidence{
			ID:             check.ID,
			Command:        displayCmd,
			Outcome:        "unavailable",
			TestedAt:       testedAt,
			Inputs:         beforeInputs,
			Summary:        "Configured check executable was not found.",
			Limitations:    lims,
			InputSetSHA256: &beforeSet,
			IndexSHA256:    beforeIndex,
		}, false
	}

	cwd, err := w.resolveCheckDir(check.CWD)
	if err != nil {
		return Evidence{
			ID:             check.ID,
			Command:        displayCmd,
			Outcome:        "unavailable",
			TestedAt:       testedAt,
			Inputs:         beforeInputs,
			Summary:        "Configured check working directory is invalid or unavailable.",
			InputSetSHA256: &beforeSet,
			IndexSHA256:    beforeIndex,
		}, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(check.Timeout)*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, resolvedExe, check.Argv[1:]...)
	cmd.Dir = cwd
	cmd.Env = safeCheckEnv()
	var buf limitedBuffer
	buf.limit = maxVerifyOutputBytes
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	start := time.Now()
	runErr := cmd.Run()
	elapsedMS := int(time.Since(start).Milliseconds())

	afterInputs, afterSet, afterIndex, afterLim := w.snapshotVerifyInputs()
	mutated := !slices.Equal(beforeInputs, afterInputs) || beforeSet != afterSet || !samePtr(beforeIndex, afterIndex)

	var limitations []string
	if beforeLim != "" {
		limitations = addLimitation(limitations, beforeLim)
	}
	if afterLim != "" {
		limitations = addLimitation(limitations, afterLim)
	}
	if buf.truncated {
		limitations = addLimitation(limitations, "Check output exceeded 16 KiB capture limit and was truncated.")
	}
	if mutated {
		limitations = addLimitation(limitations, "Workspace inputs changed during check execution.")
	}

	ev := Evidence{
		ID:             check.ID,
		Command:        displayCmd,
		TestedAt:       testedAt,
		Inputs:         beforeInputs,
		DurationMS:     &elapsedMS,
		Limitations:    limitations,
		InputSetSHA256: &beforeSet,
		IndexSHA256:    beforeIndex,
	}

	summary := sanitizeCheckOutput(buf.String())
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		ev.Outcome = "timed_out"
		if summary == "" {
			summary = fmt.Sprintf("Check timed out after %ds.", check.Timeout)
		} else {
			summary = fmt.Sprintf("Check timed out after %ds: %s", check.Timeout, summary)
		}
	case runErr == nil:
		exitZero := 0
		ev.ExitCode = &exitZero
		if len(beforeInputs) == 0 {
			ev.Outcome = "unavailable"
			ev.Summary = "No identifiable workspace inputs were available to attribute passing evidence."
			return ev, mutated
		}
		ev.Outcome = "passed"
		if summary == "" {
			summary = "Check exited with status 0."
		}
	default:
		ev.Outcome = "failed"
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			code := exitErr.ExitCode()
			ev.ExitCode = &code
			if summary == "" {
				summary = fmt.Sprintf("Check failed with exit code %d.", code)
			}
		} else if summary == "" {
			summary = "Check failed to execute."
		}
	}
	ev.Summary = summary
	return ev, mutated
}

func (w *Workspace) resolveCheckDir(rel string) (string, error) {
	if rel == "." {
		return w.path, nil
	}
	if err := validatePath(rel); err != nil {
		return "", err
	}
	dir := w.root
	var opened []*os.File
	defer func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].Close()
		}
	}()
	for _, part := range strings.Split(rel, "/") {
		child, err := openAt(dir, part, true)
		if err != nil {
			return "", err
		}
		opened = append(opened, child)
		dir = child
	}
	return filepath.Join(w.path, filepath.FromSlash(rel)), nil
}

func safeCheckEnv() []string {
	env := []string{"LC_ALL=C"}
	for _, key := range []string{
		"PATH", "TMPDIR", "TEMP", "TMP", "SYSTEMROOT", "WINDIR", "COMSPEC",
		"HOME", "USERPROFILE", "LOCALAPPDATA", "XDG_CACHE_HOME",
		"GOCACHE", "GOMODCACHE", "GOPATH", "GOTOOLCHAIN", "GOPROXY", "CGO_ENABLED",
	} {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	return env
}

func (w *Workspace) snapshotVerifyInputs() ([]Input, string, *string, string) {
	paths, truncated := w.enumerateVerifyInputPaths()
	var lim string
	if truncated {
		lim = "Input snapshot reached the 1,000-file cap."
	}
	// Always include .wefto/config.yaml so check definitions themselves are part of the tested inputs.
	if !slices.Contains(paths, ConfigPath) {
		paths = append(paths, ConfigPath)
	}
	slices.Sort(paths)
	inputs := make([]Input, 0, len(paths))
	capturedPaths := make([]string, 0, len(paths))
	for _, p := range paths {
		stamp, err := w.Inspect(p)
		if err != nil || stamp.info == nil {
			continue
		}
		inputs = append(inputs, Input{Path: p, SHA256: stamp.SHA256()})
		capturedPaths = append(capturedPaths, p)
	}
	inputSetSHA := hashPathSet(capturedPaths)
	var indexSHA *string
	if digest, ok := w.currentGitIndexDigest(); ok {
		indexSHA = &digest
	}
	return inputs, inputSetSHA, indexSHA, lim
}

func (w *Workspace) currentInputSetDigest() string {
	paths, _ := w.enumerateVerifyInputPaths()
	if !slices.Contains(paths, ConfigPath) {
		if stamp, err := w.Inspect(ConfigPath); err == nil && stamp.info != nil {
			paths = append(paths, ConfigPath)
		}
	}
	slices.Sort(paths)
	return hashPathSet(paths)
}

func hashPathSet(paths []string) string {
	h := sha256.New()
	for _, p := range paths {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (w *Workspace) currentGitIndexDigest() (string, bool) {
	gitPresent, err := existsAt(w.root, ".git")
	if err != nil || !gitPresent {
		return "", false
	}
	gitBin, err := w.findGit()
	if err != nil {
		return "", false
	}
	baseArgs, err := w.safeGitBaseArgs(gitBin)
	if err != nil {
		return "", false
	}
	out, err := w.runGit(gitBin, append(slices.Clone(baseArgs), "ls-files", "--stage", "-z")...)
	if err != nil {
		return "", false
	}
	var records []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, filePath, ok := bytes.Cut(rec, []byte{'\t'})
		if !ok {
			continue
		}
		rel := string(filePath)
		if !isInventoryPath(rel) || isSensitivePath(rel) {
			continue
		}
		records = append(records, string(meta)+"\t"+rel)
	}
	slices.Sort(records)
	h := sha256.New()
	for _, r := range records {
		h.Write([]byte(r))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func (w *Workspace) enumerateVerifyInputPaths() ([]string, bool) {
	dir, err := openRoot(w.path)
	if err != nil {
		return nil, false
	}
	defer dir.Close()
	if err := sameDirectory(w.root, dir); err != nil {
		return nil, false
	}
	var rules []ignoreRule
	if git, err := openAt(dir, ".git", true); err == nil {
		if info, err := openAt(git, "info", true); err == nil {
			var readable bool
			rules, readable = readIgnore(info, "exclude", "", nil)
			info.Close()
			if !readable {
				git.Close()
				return nil, false
			}
		}
		git.Close()
	}
	var paths []string
	truncated := false
	w.walkVerifyDir(dir, "", 0, rules, &paths, &truncated)
	slices.Sort(paths)
	return paths, truncated
}

func (w *Workspace) walkVerifyDir(dir *os.File, prefix string, depth int, rules []ignoreRule, paths *[]string, truncated *bool) {
	if depth > maxContextDepth || *truncated {
		return
	}
	if depth != 0 {
		nestedGit, err := existsAt(dir, ".git")
		if err != nil || nestedGit {
			return
		}
		nestedWefto, err := existsAt(dir, ".wefto")
		if err != nil || nestedWefto {
			return
		}
	}
	rules, readable := readIgnore(dir, ".gitignore", prefix, rules)
	if !readable {
		return
	}
	entries, err := dir.ReadDir(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		if len(*paths) >= maxVerifyInputs {
			*truncated = true
			return
		}
		name := entry.Name()
		rel := prefix + name
		if validatePath(rel) != nil || ignored(rules, rel, entry.IsDir()) {
			continue
		}
		if entry.IsDir() {
			if skipStackDir(name) {
				continue
			}
			child, err := openAt(dir, name, true)
			if err == nil {
				w.walkVerifyDir(child, rel+"/", depth+1, rules, paths, truncated)
				child.Close()
			}
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			continue
		}
		if !isInventoryPath(rel) || isSensitivePath(rel) {
			continue
		}
		*paths = append(*paths, rel)
	}
}

func upsertEvidence(existing []Evidence, next Evidence) []Evidence {
	out := slices.Clone(existing)
	for i := range out {
		if out[i].ID == next.ID {
			out[i] = next
			return out
		}
	}
	return append(out, next)
}

func redactArgv(argv []string) []string {
	out := make([]string, len(argv))
	for i, arg := range argv {
		if matchesSecretLine(arg) {
			out[i] = "[REDACTED]"
		} else {
			out[i] = arg
		}
	}
	return out
}

func sanitizeCheckOutput(raw string) string {
	var cleanLines []string
	for _, line := range splitLines(raw) {
		if matchesSecretLine(line) {
			cleanLines = append(cleanLines, "[REDACTED]")
			continue
		}
		var b strings.Builder
		for _, r := range line {
			if r == '\t' || (!unicode.IsControl(r) && r != '\u202e') {
				b.WriteRune(r)
			}
		}
		if s := strings.TrimSpace(b.String()); s != "" {
			cleanLines = append(cleanLines, s)
		}
	}
	summary := strings.Join(cleanLines, " | ")
	if len(summary) > 512 {
		summary = truncateUTF8(summary, 509) + "..."
	}
	return summary
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			l.buf.Write(p)
		} else {
			l.buf.Write(p[:rem])
			l.truncated = true
		}
	} else {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return l.buf.String() }
