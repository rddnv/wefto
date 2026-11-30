package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

const compatOperation = "compat"

type compatTarget struct {
	Tool     string
	Path     string
	Template string
}

var compatTargets = []compatTarget{
	{
		Tool:     "gemini",
		Path:     "GEMINI.md",
		Template: "@./AGENTS.md\n",
	},
	{
		Tool: "claude",
		Path: "CLAUDE.md",
		Template: "# Claude Code instructions\n\n" +
			"Follow [AGENTS.md](AGENTS.md) as the canonical project instructions and check " +
			"[.wefto/state.json](.wefto/state.json) and [.wefto/memory.md](.wefto/memory.md) " +
			"for current task state and durable decisions.\n",
	},
	{
		Tool: "copilot",
		Path: ".github/copilot-instructions.md",
		Template: "# GitHub Copilot instructions\n\n" +
			"Follow [AGENTS.md](../AGENTS.md) as the canonical project instructions and check " +
			"[.wefto/state.json](../.wefto/state.json) and [.wefto/memory.md](../.wefto/memory.md) " +
			"for current task state and durable decisions.\n",
	},
	{
		Tool: "cursor",
		Path: ".cursor/rules/wefto.mdc",
		Template: "---\n" +
			"description: Wefto canonical project instructions pointer\n" +
			"alwaysApply: true\n" +
			"---\n\n" +
			"Follow [AGENTS.md](../../AGENTS.md) as the canonical project instructions and check " +
			"[.wefto/state.json](../../.wefto/state.json) and [.wefto/memory.md](../../.wefto/memory.md) " +
			"for current task state and durable decisions.\n",
	},
}

type CompatResult struct {
	Tools     []string `json:"tools"`
	Created   []string `json:"created"`
	Preserved []string `json:"preserved"`
	Conflicts []string `json:"conflicts"`
	DryRun    bool     `json:"dry_run"`
}

// SupportedCompatTools returns the sorted list of opt-in compatibility pointer IDs.
func SupportedCompatTools() []string {
	out := make([]string, 0, len(compatTargets))
	for _, t := range compatTargets {
		out = append(out, t.Tool)
	}
	slices.Sort(out)
	return out
}

// ValidateCompatTools validates and deduplicates requested compatibility tool IDs.
func ValidateCompatTools(tools []string) ([]string, error) {
	if len(tools) == 0 {
		return nil, fmt.Errorf("%w: at least one compatibility tool is required", ErrArgument)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(tools))
	for _, raw := range tools {
		name := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := lookupCompatTool(name); !ok {
			return nil, fmt.Errorf("%w: unknown compatibility tool %q", ErrArgument, raw)
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out, nil
}

func lookupCompatTool(tool string) (compatTarget, bool) {
	for _, t := range compatTargets {
		if t.Tool == tool {
			return t, true
		}
	}
	return compatTarget{}, false
}

func bundledTemplateForPath(rel string) (string, bool) {
	switch rel {
	case "AGENTS.md":
		return initialAgents, true
	case "README.md":
		return initialReadme, true
	}
	for _, t := range compatTargets {
		if t.Path == rel {
			return t.Template, true
		}
	}
	return "", false
}

// PreviewCompat inspects requested compatibility pointer targets against the live
// directory without requiring an initialized manifest (used for init --dry-run --compat).
func (w *Workspace) PreviewCompat(tools []string) (CompatResult, error) {
	normalized, err := ValidateCompatTools(tools)
	if err != nil {
		return CompatResult{}, err
	}
	res := CompatResult{
		Tools:     normalized,
		Created:   []string{},
		Preserved: []string{},
		Conflicts: []string{},
		DryRun:    true,
	}
	for _, tool := range normalized {
		target, _ := lookupCompatTool(tool)
		if err := w.checkSafeParentChain(target.Path); err != nil {
			res.Conflicts = append(res.Conflicts, target.Path)
			continue
		}
		stamp, err := w.Inspect(target.Path)
		switch {
		case errors.Is(err, ErrUnsafePath):
			res.Conflicts = append(res.Conflicts, target.Path)
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return res, err
		case stamp.info != nil:
			res.Preserved = append(res.Preserved, target.Path)
		default:
			res.Created = append(res.Created, target.Path)
		}
	}
	slices.Sort(res.Created)
	slices.Sort(res.Preserved)
	slices.Sort(res.Conflicts)
	if len(res.Conflicts) > 0 {
		return res, ErrUnsafePath
	}
	return res, nil
}

// SyncCompat creates opt-in cross-agent compatibility pointers that reference
// canonical AGENTS.md and .wefto/ without duplicating prose, registering created
// pointers as managed and pre-existing files as project-owned in manifest.json.
func (w *Workspace) SyncCompat(tools []string, dryRun bool) (CompatResult, error) {
	normalized, err := ValidateCompatTools(tools)
	if err != nil {
		return CompatResult{}, err
	}
	res := CompatResult{
		Tools:     normalized,
		Created:   []string{},
		Preserved: []string{},
		Conflicts: []string{},
		DryRun:    dryRun,
	}

	pending, err := existsAt(w.root, transactionDir)
	if err != nil {
		return res, err
	}
	if pending {
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, ErrRecovery
	}

	manifestRaw, manifestStamp, err := w.inspect(ManifestPath)
	if err != nil {
		return res, err
	}
	manifest, err := ParseManifest(manifestRaw)
	if err != nil {
		return res, err
	}
	if manifest.Migration != nil {
		res.Conflicts = append(res.Conflicts, ManifestPath)
		return res, ErrRecovery
	}

	nextManifest := cloneManifest(manifest)
	manifestChanged := false
	var changes []Change

	for _, tool := range normalized {
		target, _ := lookupCompatTool(tool)
		if err := w.checkSafeParentChain(target.Path); err != nil {
			res.Conflicts = append(res.Conflicts, target.Path)
			continue
		}
		stamp, err := w.Inspect(target.Path)
		switch {
		case errors.Is(err, ErrUnsafePath):
			res.Conflicts = append(res.Conflicts, target.Path)
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return res, err
		case stamp.info != nil:
			res.Preserved = append(res.Preserved, target.Path)
			if _, exists := nextManifest.Files[target.Path]; !exists {
				nextManifest.Files[target.Path] = Ownership{Kind: "project"}
				manifestChanged = true
			}
		default:
			res.Created = append(res.Created, target.Path)
			sum := digest([]byte(target.Template))
			nextManifest.Files[target.Path] = Ownership{Kind: "managed", Baseline: &sum}
			manifestChanged = true
			changes = append(changes, Change{
				Path:  target.Path,
				After: []byte(target.Template),
			})
		}
	}

	slices.Sort(res.Created)
	slices.Sort(res.Preserved)
	slices.Sort(res.Conflicts)
	if len(res.Conflicts) > 0 {
		return res, ErrUnsafePath
	}
	if dryRun || (len(changes) == 0 && !manifestChanged) {
		return res, nil
	}

	for _, c := range changes {
		if err := w.ensureSafeParentDir(c.Path); err != nil {
			res.Created = []string{}
			res.Conflicts = append(res.Conflicts, c.Path)
			return res, err
		}
	}

	nextManifestBytes, err := initialJSON(nextManifest)
	if err != nil {
		return res, err
	}
	changes = append(changes, Change{
		Path:   ManifestPath,
		Before: manifestStamp,
		After:  nextManifestBytes,
	})
	if err := w.Apply(compatOperation, changes); err != nil {
		res.Created = []string{}
		return res, err
	}
	return res, nil
}

// checkSafeParentChain verifies every existing parent directory component of rel
// is a real directory on the same volume (never a symlink or regular file).
func (w *Workspace) checkSafeParentChain(rel string) error {
	parent := path.Dir(rel)
	if parent == "." || parent == "" {
		return nil
	}
	cur := w.root
	var opened []*osFileCloser
	defer func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].close()
		}
	}()
	for _, part := range strings.Split(parent, "/") {
		child, err := openAt(cur, part, true)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := checkVolume(w.root, child); err != nil {
			child.Close()
			return err
		}
		opened = append(opened, &osFileCloser{close: func() { _ = child.Close() }})
		cur = child
	}
	return nil
}

type osFileCloser struct {
	close func()
}

// ensureSafeParentDir creates missing parent directories for rel one component
// at a time using openAt/mkdirAt so symlinks and mount crossings are refused.
func (w *Workspace) ensureSafeParentDir(rel string) error {
	parent := path.Dir(rel)
	if parent == "." || parent == "" {
		return nil
	}
	cur := w.root
	var opened []*osFileCloser
	defer func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].close()
		}
	}()
	for _, part := range strings.Split(parent, "/") {
		child, err := openAt(cur, part, true)
		if errors.Is(err, fs.ErrNotExist) {
			if mkErr := mkdirAt(cur, part); mkErr != nil && !errors.Is(mkErr, fs.ErrExist) {
				return mkErr
			}
			if syncErr := syncDir(cur); syncErr != nil {
				return syncErr
			}
			child, err = openAt(cur, part, true)
		}
		if err != nil {
			return err
		}
		if err := checkVolume(w.root, child); err != nil {
			child.Close()
			return err
		}
		opened = append(opened, &osFileCloser{close: func() { _ = child.Close() }})
		cur = child
	}
	return nil
}
