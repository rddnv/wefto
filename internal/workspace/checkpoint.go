package workspace

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

type Comparison struct {
	Status      string   `json:"status"`
	Paths       []string `json:"paths"`
	Limitations []string `json:"limitations"`
}

type ResumeResult struct {
	Task       *Task      `json:"task"`
	Comparison Comparison `json:"comparison"`
	Handoff    string     `json:"handoff"`
}

var errNoOpenTask = fmt.Errorf("%w: an active task is required to save a checkpoint", ErrConflict)

// SaveCheckpoint captures a read-only workspace inventory for the active task
// and persists it into revisioned state without creating a Git commit.
func (w *Workspace) SaveCheckpoint(nextAction *string) (Checkpoint, int, error) {
	return w.saveCheckpoint(nextAction, false, false)
}

// AutoCheckpoint reports whether there was no open task to checkpoint.
func (w *Workspace) AutoCheckpoint(flush bool) (bool, error) {
	_, _, err := w.saveCheckpoint(nil, true, flush)
	if err == errNoOpenTask {
		return true, nil
	}
	return false, err
}

func (w *Workspace) saveCheckpoint(nextAction *string, automatic, flush bool) (Checkpoint, int, error) {
	var updatedNext string
	if nextAction != nil {
		updatedNext = strings.TrimSpace(*nextAction)
		if updatedNext == "" {
			return Checkpoint{}, 0, fmt.Errorf("%w: next action must be nonblank", ErrArgument)
		}
	}
	state, stamp, err := w.ReadState()
	if err != nil {
		return Checkpoint{}, 0, err
	}
	active := findActiveTask(&state)
	if active == nil {
		return Checkpoint{}, 0, errNoOpenTask
	}
	if automatic && active.Status == "complete" {
		return Checkpoint{}, state.Revision, errNoOpenTask
	}
	if automatic && active.Status != "in_progress" {
		return Checkpoint{}, state.Revision, nil
	}
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	previous := state.Checkpoint
	sameTask := previous != nil && previous.TaskID == active.ID
	if automatic && sameTask && !flush && previous.StateRevision == state.Revision {
		last, err := time.Parse(time.RFC3339, previous.CapturedAt)
		if err == nil {
			elapsed := now().Sub(last)
			if elapsed >= 0 && elapsed < 2*time.Second {
				return *previous, state.Revision, nil
			}
		}
	}
	snap, err := w.captureInventory(taskReferencePaths(active))
	if err != nil {
		return Checkpoint{}, 0, err
	}
	if automatic && sameTask && sameSnapshot(inventorySnapshot{Git: previous.Git, Inventory: previous.Inventory}, snap) && slices.Equal(previous.Limitations, snap.Limitations) {
		return *previous, state.Revision, nil
	}
	if nextAction != nil {
		active.NextAction = updatedNext
	}
	state.Revision++
	cp := Checkpoint{
		TaskID:        active.ID,
		StateRevision: state.Revision,
		CapturedAt:    now().UTC().Format(time.RFC3339),
		Git:           snap.Git,
		Inventory:     snap.Inventory,
		Limitations:   snap.Limitations,
	}
	state.Checkpoint = &cp
	if err := w.WriteState(stamp, state.Revision-1, state); err != nil {
		return Checkpoint{}, 0, err
	}
	return cp, state.Revision, nil
}

// Resume reads the active task and compares any saved checkpoint against the
// current workspace without modifying user files, state, or Git metadata.
func (w *Workspace) Resume() (ResumeResult, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return ResumeResult{}, err
	}
	active := findActiveTask(&records.State)
	if active == nil {
		comp := Comparison{
			Status:      "unknown",
			Paths:       []string{},
			Limitations: []string{"No active task."},
		}
		pkt, err := w.buildContinuityPacket(records, nil, comp, nil, records.Config.BudgetBytes)
		if err != nil {
			return ResumeResult{}, err
		}
		return ResumeResult{Task: nil, Comparison: comp, Handoff: pkt.Text}, nil
	}
	taskCopy := *active
	comp, currentGit, err := w.compareCheckpoint(records.State.Checkpoint, active)
	if err != nil {
		return ResumeResult{}, err
	}
	pkt, err := w.buildContinuityPacket(records, active, comp, currentGit, records.Config.BudgetBytes)
	if err != nil {
		return ResumeResult{}, err
	}
	return ResumeResult{
		Task:       &taskCopy,
		Comparison: comp,
		Handoff:    pkt.Text,
	}, nil
}

func (w *Workspace) compareCheckpoint(saved *Checkpoint, active *Task) (Comparison, *Git, error) {
	if saved == nil || active == nil || saved.TaskID != active.ID {
		return Comparison{
			Status:      "unknown",
			Paths:       []string{},
			Limitations: []string{"No checkpoint recorded for the active task."},
		}, nil, nil
	}

	extra := taskReferencePaths(active)
	for _, entry := range saved.Inventory {
		extra = append(extra, entry.Path)
	}
	curr, err := w.captureInventory(extra)
	if err != nil {
		return Comparison{}, nil, err
	}

	limitations := []string{}
	for _, lim := range saved.Limitations {
		limitations = addLimitation(limitations, lim)
	}
	for _, lim := range curr.Limitations {
		limitations = addLimitation(limitations, lim)
	}
	gitModeMismatch := (saved.Git == nil) != (curr.Git == nil)
	if gitModeMismatch {
		limitations = addLimitation(limitations, "Git availability changed between checkpoint and current inspection.")
	}

	savedByPath := make(map[string]InventoryEntry, len(saved.Inventory))
	for _, entry := range saved.Inventory {
		savedByPath[entry.Path] = entry
	}
	currByPath := make(map[string]InventoryEntry, len(curr.Inventory))
	for _, entry := range curr.Inventory {
		currByPath[entry.Path] = entry
	}

	pathSet := map[string]struct{}{}
	for p := range savedByPath {
		pathSet[p] = struct{}{}
	}
	for p := range currByPath {
		pathSet[p] = struct{}{}
	}
	allPaths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		allPaths = append(allPaths, p)
	}
	slices.Sort(allPaths)

	drifted := []string{}
	for _, p := range allPaths {
		oldEntry, hasOld := savedByPath[p]
		newEntry, hasNew := currByPath[p]
		switch {
		case hasOld && hasNew:
			if !sameInventoryEntry(oldEntry, newEntry) {
				drifted = append(drifted, p)
			}
		case hasOld && !hasNew:
			drifted = append(drifted, p)
		case !hasOld && hasNew:
			// A new dirty or untracked path is drift. A clean reference added
			// later without a saved digest is not drift, just limited coverage.
			if isDirtyEntry(newEntry) {
				drifted = append(drifted, p)
			} else if curr.Git == nil {
				limitations = addLimitation(limitations, "New task references lack a prior checkpoint digest.")
			}
		}
	}

	gitChanged := saved.Git != nil && curr.Git != nil && !sameGit(saved.Git, curr.Git)
	status := "unchanged"
	switch {
	case len(drifted) > 0 || gitChanged:
		status = "changed"
	case gitModeMismatch:
		status = "unknown"
	}
	return Comparison{
		Status:      status,
		Paths:       drifted,
		Limitations: limitations,
	}, curr.Git, nil
}

func isDirtyEntry(e InventoryEntry) bool {
	clean := func(s *string) bool { return s == nil || *s == " " }
	return !clean(e.IndexStatus) || !clean(e.WorktreeStatus)
}

func taskReferencePaths(task *Task) []string {
	if task == nil {
		return nil
	}
	paths := []string{}
	addRef := func(ref string) {
		p, _, _ := strings.Cut(ref, "#")
		if isInventoryPath(p) && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	addRef(task.Acceptance)
	for _, ref := range task.References {
		addRef(ref)
	}
	return paths
}

func formatGitSummary(g *Git) string {
	if g == nil {
		return "unavailable"
	}
	head := "unborn"
	if g.Head != nil {
		head = *g.Head
	}
	branch := "detached"
	if g.Branch != nil {
		branch = *g.Branch
	}
	return fmt.Sprintf("branch=%s head=%s", branch, head)
}

// SessionSummary contains task facts only. File contents and command output
// belong to explicitly requested context exports.
func (w *Workspace) SessionSummary() (string, int, error) {
	records, err := w.ReadRecords()
	state := records.State
	if err != nil {
		return "", 0, err
	}
	t := findActiveTask(&state)
	if t == nil || t.Status == "complete" {
		return "No open task.", records.Config.BudgetBytes, nil
	}
	comp, _, err := w.compareCheckpoint(state.Checkpoint, t)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	next := t.NextAction
	if next == "Work on "+t.ID+" against "+t.Acceptance {
		next = "No concrete next action recorded."
	}
	fmt.Fprintf(&b, "Task %s (%s)\nObjective: %q\nNext: %q\nAcceptance reference: %q\n", t.ID, t.Status, RedactText(t.Objective), RedactText(next), t.Acceptance)
	if strings.HasPrefix(t.Acceptance, ".wefto/tasks/") {
		if raw, rErr := w.ReadFile(t.Acceptance); rErr == nil {
			crit := strings.TrimSpace(RedactText(string(raw)))
			if len(crit) > 1024 {
				crit = truncateUTF8(crit, 1021) + "..."
			}
			if crit != "" {
				fmt.Fprintf(&b, "Acceptance criteria:\n%s\n", crit)
			}
		}
	}
	var refs []string
	for _, ref := range t.References {
		if ref != t.Acceptance && !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	if len(refs) > 0 {
		fmt.Fprintf(&b, "References: %s\n", strings.Join(refs, ", "))
	}
	if len(records.Config.Checks) == 0 {
		fmt.Fprintf(&b, "Check freshness: %s (no checks configured)\n", w.EvidenceStatus(t))
	} else {
		fmt.Fprintf(&b, "Check freshness: %s\n", w.EvidenceStatus(t))
	}
	for _, e := range t.Evidence {
		fmt.Fprintf(&b, "Check %s: %s\n", e.ID, e.Outcome)
	}
	fmt.Fprintf(&b, "Completed: %q\nBlockers: %q\n", t.Completed, t.Blockers)
	if entries := ParseMemoryEntries(records.Memory); len(entries) > 0 {
		start := max(0, len(entries)-3)
		var memBuf strings.Builder
		for _, m := range entries[start:] {
			line := fmt.Sprintf("- [%s] %s: %s\n", m.Classification, RedactText(m.Topic), RedactText(m.Claim))
			if memBuf.Len()+len(line) > 600 {
				break
			}
			memBuf.WriteString(line)
		}
		if memBuf.Len() > 0 {
			b.WriteString("Key memory:\n")
			b.WriteString(memBuf.String())
		}
	}
	if cp := state.Checkpoint; cp != nil && cp.TaskID == t.ID {
		for _, entry := range cp.Inventory {
			if isDirtyEntry(entry) {
				fmt.Fprintf(&b, "Saved change: %s\n", entry.Path)
			}
		}
	}
	fmt.Fprintf(&b, "Since last save: %s %s\n%s", comp.Status, strings.Join(comp.Paths, ", "), strings.Join(comp.Limitations, "\n"))
	return b.String(), records.Config.BudgetBytes, nil
}
