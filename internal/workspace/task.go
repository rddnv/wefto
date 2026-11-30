package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrAcceptance         = errors.New("invalid or unreadable acceptance reference")
	ErrArgument           = errors.New("invalid task argument")
	ErrAcceptanceModified = fmt.Errorf("%w: acceptance criteria changed since task start; owner review required", ErrConflict)
)

type StatusResult struct {
	ActiveTask     *string  `json:"active_task"`
	TaskStatus     *string  `json:"task_status"`
	Revision       int      `json:"revision"`
	GitAvailable   bool     `json:"git_available"`
	Drift          []string `json:"drift"`
	EvidenceStatus string   `json:"evidence_status"`
}

// ValidateReference verifies that ref points to a readable, contained UTF-8
// file inside the workspace and that any optional Markdown heading anchor exists.
func (w *Workspace) ValidateReference(ref string) error {
	_, err := w.validateAndHashReference(ref)
	return err
}

func (w *Workspace) validateAndHashReference(ref string) (string, error) {
	data, heading, err := w.ReadReference(ref)
	if err != nil {
		if errors.Is(err, ErrUnsafePath) {
			return "", err
		}
		return "", fmt.Errorf("%w: %v", ErrAcceptance, err)
	}
	if !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 {
		return "", fmt.Errorf("%w: reference target must be non-empty UTF-8", ErrAcceptance)
	}
	if heading != "" && !hasHeading(data, heading) {
		return "", fmt.Errorf("%w: heading anchor not found", ErrAcceptance)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func hasHeading(data []byte, target string) bool {
	inFence := false
	var fenceChar byte
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
			continue
		}
		if inFence || !strings.HasPrefix(line, "#") {
			continue
		}
		hashes := 0
		for hashes < len(line) && line[hashes] == '#' {
			hashes++
		}
		if hashes == 0 || hashes > 6 || hashes >= len(line) || line[hashes] != ' ' {
			continue
		}
		title := strings.TrimSpace(line[hashes+1:])
		if title != "" && headingSlug(title) == target {
			return true
		}
	}
	return false
}

func headingSlug(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '_', r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

// Status returns a read-only summary of the workspace state and evidence freshness.
func (w *Workspace) Status() (StatusResult, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return StatusResult{}, err
	}
	gitPresent, err := existsAt(w.root, ".git")
	if err != nil {
		return StatusResult{}, err
	}
	gitAvailable := false
	if gitPresent {
		if _, err := w.findGit(); err == nil {
			gitAvailable = true
		}
	}
	res := StatusResult{
		ActiveTask:     records.State.ActiveTask,
		Revision:       records.State.Revision,
		GitAvailable:   gitAvailable,
		Drift:          nil,
		EvidenceStatus: "absent",
	}
	if active := findActiveTask(&records.State); active != nil {
		status := active.Status
		res.TaskStatus = &status
		res.EvidenceStatus = w.EvidenceStatus(active)
		if records.State.Checkpoint != nil && records.State.Checkpoint.TaskID == active.ID {
			comp, _, err := w.compareCheckpoint(records.State.Checkpoint, active)
			if err != nil {
				return StatusResult{}, err
			}
			if comp.Status != "unknown" {
				res.Drift = comp.Paths
			}
		}
	}
	return res, nil
}

// EvidenceStatus evaluates recorded evidence outcomes, input digests, eligible
// workspace membership, and Git index identity against live files.
func (w *Workspace) EvidenceStatus(task *Task) string {
	if task == nil || len(task.Evidence) == 0 {
		return "absent"
	}
	hasCurrentPass := false
	hasStale := false
	hasIncomplete := false
	hasReadErr := false

	needSet := false
	needIndex := false
	for _, e := range task.Evidence {
		if e.Outcome == "passed" {
			if e.InputSetSHA256 != nil {
				needSet = true
			}
			if e.IndexSHA256 != nil {
				needIndex = true
			}
		}
	}
	var (
		liveSetDigest   string
		liveIndexDigest string
		liveIndexOK     bool
	)
	if needSet {
		liveSetDigest = w.currentInputSetDigest()
	}
	if needIndex {
		liveIndexDigest, liveIndexOK = w.currentGitIndexDigest()
	}

	for _, e := range task.Evidence {
		for _, lim := range e.Limitations {
			if strings.Contains(lim, "changed during check execution") {
				hasStale = true
			}
		}
		if e.Outcome != "passed" {
			hasIncomplete = true
			continue
		}
		if len(e.Inputs) == 0 {
			hasIncomplete = true
			continue
		}
		allMatch := true
		for _, input := range e.Inputs {
			stamp, err := w.Inspect(input.Path)
			if err != nil {
				allMatch = false
				hasReadErr = true
				continue
			}
			if stamp.info == nil || stamp.SHA256() != input.SHA256 {
				allMatch = false
				hasStale = true
			}
		}
		if e.InputSetSHA256 != nil && liveSetDigest != *e.InputSetSHA256 {
			allMatch = false
			hasStale = true
		}
		if e.IndexSHA256 != nil {
			if !liveIndexOK {
				allMatch = false
				hasReadErr = true
			} else if liveIndexDigest != *e.IndexSHA256 {
				allMatch = false
				hasStale = true
			}
		}
		if allMatch {
			hasCurrentPass = true
		}
	}
	if hasStale {
		return "stale"
	}
	if hasIncomplete || hasReadErr || !hasCurrentPass {
		return "unknown"
	}
	return "current"
}

type TaskOptions struct {
	Criteria   string
	Batch      *string
	References []string
}

// StartTask creates and activates a new task after validating its acceptance reference.
func (w *Workspace) StartTask(id, objective, acceptance string) (Task, int, error) {
	return w.StartTaskWithOptions(id, objective, acceptance, TaskOptions{})
}

const taskHistoryDir = ".wefto/history"

func taskHistoryPath(id string) string {
	return taskHistoryDir + "/" + id + ".json"
}

// ArchiveCompletedTasks moves completed, non-active, non-checkpointed tasks out
// of .wefto/state.json into .wefto/history/<id>.json in a single atomic transaction
// so active state stays compact and fast to read.
func (w *Workspace) ArchiveCompletedTasks() ([]string, int, error) {
	state, stamp, err := w.ReadState()
	if err != nil {
		return nil, 0, err
	}
	kept, archived, changes, err := w.planTaskArchive(&state)
	if err != nil {
		return nil, 0, err
	}
	if len(archived) == 0 {
		return []string{}, state.Revision, nil
	}
	if err := w.ensureSafeParentDir(taskHistoryPath(archived[0])); err != nil {
		return nil, 0, err
	}
	state.Tasks = kept
	state.Revision++
	rawState, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, 0, err
	}
	rawState = append(rawState, '\n')
	if _, err := ParseState(rawState); err != nil {
		return nil, 0, err
	}
	changes = append(changes, Change{
		Path:   StatePath,
		Before: stamp,
		After:  rawState,
	})
	if err := w.Apply("task-archive", changes); err != nil {
		return nil, 0, err
	}
	return archived, state.Revision, nil
}

func (w *Workspace) planTaskArchive(state *State) (kept []Task, archived []string, changes []Change, err error) {
	kept = make([]Task, 0, len(state.Tasks))
	for _, t := range state.Tasks {
		isActive := state.ActiveTask != nil && *state.ActiveTask == t.ID
		isCheckpointed := state.Checkpoint != nil && state.Checkpoint.TaskID == t.ID
		if t.Status != "complete" || isActive || isCheckpointed {
			kept = append(kept, t)
			continue
		}
		raw, mErr := json.MarshalIndent(t, "", "  ")
		if mErr != nil {
			return nil, nil, nil, mErr
		}
		raw = append(raw, '\n')
		p := taskHistoryPath(t.ID)
		existing, _, iErr := w.inspect(p)
		switch {
		case iErr == nil:
			if string(existing) != string(raw) {
				return nil, nil, nil, fmt.Errorf("%w: archived task %s differs from existing history", ErrConflict, t.ID)
			}
		case errors.Is(iErr, fs.ErrNotExist):
			changes = append(changes, Change{Path: p, After: raw})
		default:
			return nil, nil, nil, iErr
		}
		archived = append(archived, t.ID)
	}
	return kept, archived, changes, nil
}

// StartTaskWithOptions creates and activates a new task with optional batch ID
// and additional validated local references.
func (w *Workspace) StartTaskWithOptions(id, objective, acceptance string, opts TaskOptions) (Task, int, error) {
	objective = strings.TrimSpace(objective)
	if opts.Criteria != "" {
		if acceptance != "" {
			return Task{}, 0, ErrArgument
		}
		acceptance = ".wefto/tasks/" + id + ".md"
	}
	if !idPattern.MatchString(id) || objective == "" || strings.TrimSpace(acceptance) == "" {
		return Task{}, 0, fmt.Errorf("%w: invalid task id, objective, or acceptance reference", ErrArgument)
	}
	var batchPtr *string
	if opts.Batch != nil {
		b := strings.TrimSpace(*opts.Batch)
		if !idPattern.MatchString(b) {
			return Task{}, 0, fmt.Errorf("%w: invalid batch ID", ErrArgument)
		}
		batchPtr = &b
	}
	refs := []string{acceptance}
	for _, rawRef := range opts.References {
		ref := strings.TrimSpace(rawRef)
		if err := w.ValidateReference(ref); err != nil {
			return Task{}, 0, err
		}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		return Task{}, 0, err
	}
	for _, existing := range state.Tasks {
		if existing.ID == id {
			return Task{}, 0, fmt.Errorf("%w: task ID already exists", ErrConflict)
		}
	}
	if _, _, histErr := w.inspect(taskHistoryPath(id)); histErr == nil {
		return Task{}, 0, fmt.Errorf("%w: task ID already exists in history", ErrConflict)
	} else if !errors.Is(histErr, fs.ErrNotExist) {
		return Task{}, 0, histErr
	}
	if active := findActiveTask(&state); active != nil && active.Status != "complete" {
		return Task{}, 0, fmt.Errorf("%w: an open task is already active", ErrConflict)
	}
	if opts.Criteria != "" {
		if _, err := w.ensureCriteria(id, opts.Criteria); err != nil {
			return Task{}, 0, err
		}
	}
	acceptanceDigest, err := w.validateAndHashReference(acceptance)
	if err != nil {
		return Task{}, 0, err
	}
	task := Task{
		ID:               id,
		Batch:            batchPtr,
		Objective:        objective,
		Acceptance:       acceptance,
		AcceptanceSHA256: &acceptanceDigest,
		Status:           "in_progress",
		Completed:        []string{},
		NextAction:       "Work on " + id + " against " + acceptance,
		Blockers:         []string{},
		References:       refs,
		Evidence:         []Evidence{},
	}
	// Automatically archive any prior completed, non-checkpointed tasks so state.json stays compact.
	activeID := id
	state.ActiveTask = &activeID
	kept, archived, archiveChanges, err := w.planTaskArchive(&state)
	if err != nil {
		return Task{}, 0, err
	}
	state.Tasks = append(kept, task)
	state.Revision++
	if len(archived) == 0 {
		if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
			return Task{}, 0, err
		}
		return task, state.Revision, nil
	}
	if err := w.ensureSafeParentDir(taskHistoryPath(archived[0])); err != nil {
		return Task{}, 0, err
	}
	rawState, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return Task{}, 0, err
	}
	rawState = append(rawState, '\n')
	if _, err := ParseState(rawState); err != nil {
		return Task{}, 0, err
	}
	archiveChanges = append(archiveChanges, Change{
		Path:   StatePath,
		Before: stamp,
		After:  rawState,
	})
	if err := w.Apply("task-start", archiveChanges); err != nil {
		return Task{}, 0, err
	}
	return task, state.Revision, nil
}

// AdvanceTask appends a completed step and updates the next action.
// Repeating the exact last step and next action is an idempotent no-op.
func (w *Workspace) AdvanceTask(step, nextAction string) (Task, int, error) {
	return w.AdvanceTaskWithOptions(step, nextAction, TaskOptions{})
}

// AdvanceTaskWithOptions appends a completed step, updates the next action, and
// optionally attaches validated local references or updates the batch ID.
func (w *Workspace) AdvanceTaskWithOptions(step, nextAction string, opts TaskOptions) (Task, int, error) {
	nextAction = strings.TrimSpace(nextAction)
	if !idPattern.MatchString(step) || nextAction == "" {
		return Task{}, 0, fmt.Errorf("%w: invalid step ID or next action", ErrArgument)
	}
	var batchPtr *string
	if opts.Batch != nil {
		b := strings.TrimSpace(*opts.Batch)
		if !idPattern.MatchString(b) {
			return Task{}, 0, fmt.Errorf("%w: invalid batch ID", ErrArgument)
		}
		batchPtr = &b
	}
	validatedRefs := make([]string, 0, len(opts.References))
	for _, rawRef := range opts.References {
		ref := strings.TrimSpace(rawRef)
		if err := w.ValidateReference(ref); err != nil {
			return Task{}, 0, err
		}
		if !slices.Contains(validatedRefs, ref) {
			validatedRefs = append(validatedRefs, ref)
		}
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		return Task{}, 0, err
	}
	active := findActiveTask(&state)
	if active == nil || active.Status != "in_progress" {
		return Task{}, 0, fmt.Errorf("%w: no in-progress active task", ErrConflict)
	}
	if slices.Contains(active.Completed, step) {
		sameBatch := batchPtr == nil || samePtr(active.Batch, batchPtr)
		allRefsPresent := true
		for _, ref := range validatedRefs {
			if !slices.Contains(active.References, ref) {
				allRefsPresent = false
				break
			}
		}
		if len(active.Completed) > 0 && active.Completed[len(active.Completed)-1] == step &&
			active.NextAction == nextAction && sameBatch && allRefsPresent {
			return *active, state.Revision, nil
		}
		return Task{}, 0, fmt.Errorf("%w: incompatible step replay", ErrConflict)
	}
	active.Completed = append(active.Completed, step)
	active.NextAction = nextAction
	if batchPtr != nil {
		active.Batch = batchPtr
	}
	for _, ref := range validatedRefs {
		if !slices.Contains(active.References, ref) {
			active.References = append(active.References, ref)
		}
	}
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return Task{}, 0, err
	}
	return *active, state.Revision, nil
}

// BlockTask transitions an in-progress active task to blocked with a stated reason.
func (w *Workspace) BlockTask(reason string) (Task, int, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Task{}, 0, fmt.Errorf("%w: blocker reason must be nonblank", ErrArgument)
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		return Task{}, 0, err
	}
	active := findActiveTask(&state)
	if active == nil || active.Status != "in_progress" {
		return Task{}, 0, fmt.Errorf("%w: only an in-progress active task can be blocked", ErrConflict)
	}
	active.Status = "blocked"
	active.Blockers = append(active.Blockers, reason)
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return Task{}, 0, err
	}
	return *active, state.Revision, nil
}

// UnblockTask clears blockers on a blocked active task and resumes it with a next action.
func (w *Workspace) UnblockTask(nextAction string) (Task, int, error) {
	nextAction = strings.TrimSpace(nextAction)
	if nextAction == "" {
		return Task{}, 0, fmt.Errorf("%w: next action must be nonblank", ErrArgument)
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		return Task{}, 0, err
	}
	active := findActiveTask(&state)
	if active == nil || active.Status != "blocked" {
		return Task{}, 0, fmt.Errorf("%w: no blocked active task to unblock", ErrConflict)
	}
	active.Status = "in_progress"
	active.Blockers = []string{}
	active.NextAction = nextAction
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return Task{}, 0, err
	}
	return *active, state.Revision, nil
}

// FinishTask completes an in-progress active task when its acceptance reference
// is readable and unmodified, blockers are cleared, current attributable
// evidence exists, and any optional applicable executable policy rules pass.
func (w *Workspace) FinishTask() (Task, int, error) {
	state, stamp, err := w.ReadState()
	if err != nil {
		return Task{}, 0, err
	}
	active := findActiveTask(&state)
	if active == nil || active.Status != "in_progress" || len(active.Blockers) != 0 {
		return Task{}, 0, fmt.Errorf("%w: active task cannot be finished in its current state", ErrConflict)
	}
	liveDigest, err := w.validateAndHashReference(active.Acceptance)
	if err != nil {
		return Task{}, 0, fmt.Errorf("%w: acceptance reference is unavailable", ErrConflict)
	}
	if active.AcceptanceSHA256 != nil && liveDigest != *active.AcceptanceSHA256 {
		return Task{}, 0, ErrAcceptanceModified
	}
	if w.EvidenceStatus(active) != "current" {
		return Task{}, 0, fmt.Errorf("%w: current attributable passing evidence is required to finish", ErrConflict)
	}
	if err := w.checkOptionalPolicyGate(state.Checkpoint, active); err != nil {
		return Task{}, 0, err
	}
	active.Status = "complete"
	state.Revision++
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return Task{}, 0, err
	}
	return *active, state.Revision, nil
}

func findActiveTask(state *State) *Task {
	if state.ActiveTask == nil {
		return nil
	}
	for i := range state.Tasks {
		if state.Tasks[i].ID == *state.ActiveTask {
			return &state.Tasks[i]
		}
	}
	return nil
}
