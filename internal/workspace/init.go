package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
)

const initOperation = "init"

var projectDocs = []string{"AGENTS.md", "README.md"}
var recordPaths = []string{ConfigPath, StatePath, MemoryPath, ManifestPath}

type InitResult struct {
	Created   []string  `json:"created"`
	Preserved []string  `json:"preserved"`
	Conflicts []string  `json:"conflicts"`
	DryRun    bool      `json:"dry_run"`
	Stack     []Finding `json:"stack"`
	Advice    []string  `json:"advice,omitempty"`
}

type initPlan struct {
	result  InitResult
	changes []Change
	pending *Intent
}

// Init plans or applies the six-file workspace baseline in this exact root.
func (w *Workspace) Init(dryRun bool) (InitResult, error) {
	p, err := w.planInit(dryRun)
	if err != nil || dryRun || len(p.changes) == 0 {
		return p.result, err
	}
	if p.pending != nil {
		err = w.Recover(*p.pending)
	} else {
		err = w.apply(initOperation, p.changes, func() error {
			for _, path := range p.result.Preserved {
				if err := w.regularEntry(path); err != nil {
					return errors.Join(ErrConflict, err)
				}
			}
			return nil
		})
	}
	if err != nil {
		// The transaction can be partially published. Do not report the
		// requested paths as created when finalization failed.
		p.result.Created = []string{}
	}
	return p.result, err
}

func (w *Workspace) planInit(dryRun bool) (initPlan, error) {
	p := initPlan{result: InitResult{
		Created: []string{}, Preserved: []string{}, Conflicts: []string{}, DryRun: dryRun, Stack: []Finding{},
	}}
	pending, err := existsAt(w.root, transactionDir)
	if err != nil {
		return p, err
	}
	if pending {
		return w.planInitRecovery(p)
	}
	meta, err := existsAt(w.root, ".wefto")
	if err != nil {
		return p, err
	}
	var missing []string
	for _, path := range projectDocs {
		data, err := w.document(path)
		switch {
		case err == nil:
			p.result.Preserved = append(p.result.Preserved, path)
			if !bytes.Contains(bytes.ToLower(data), []byte(".wefto/")) {
				p.result.Advice = append(p.result.Advice, "Add workspace navigation to "+path+" if useful.")
			}
		case errors.Is(err, fs.ErrNotExist) && !meta:
			missing = append(missing, path)
		case errors.Is(err, ErrUnsafePath) || errors.Is(err, fs.ErrNotExist):
			p.result.Conflicts = append(p.result.Conflicts, path)
		default:
			return p, err
		}
	}
	var cfg Config
	if meta {
		records, err := w.initializedRecords()
		switch {
		case err == nil && records.Manifest.Migration == nil:
			cfg = records.Config
			p.result.Preserved = append(p.result.Preserved, recordPaths...)
		case err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrUnsafePath) || errors.Is(err, ErrRecovery):
			p.result.Conflicts = append(p.result.Conflicts, ".wefto")
		default:
			return p, err
		}
	}
	slices.Sort(p.result.Preserved)
	slices.Sort(p.result.Conflicts)
	if len(p.result.Conflicts) != 0 {
		return p, ErrConflict
	}
	p.result.Stack, err = w.detectStack(cfg.Overrides)
	if err != nil || meta {
		return p, err
	}
	p.changes, err = bootstrapChanges(missing)
	if err == nil {
		p.result.Created = changePaths(p.changes)
	}
	return p, err
}

// Establish structural completeness before parsing existing records so
// foreign, incomplete metadata is reported as a collision.
func (w *Workspace) initializedRecords() (Records, error) {
	for _, path := range recordPaths {
		if err := w.regularEntry(path); err != nil {
			return Records{}, err
		}
	}
	return w.ReadRecords()
}

func (w *Workspace) regularEntry(path string) error {
	dir, name, done, err := w.parent(path)
	if err != nil {
		return err
	}
	defer done()
	file, err := openAt(dir, name, false)
	if err != nil {
		return err
	}
	return file.Close()
}

// Keep inspection of existing documents bounded. Their bytes and permissions
// are user-owned, even if the sampled text has no navigation.
func (w *Workspace) document(path string) ([]byte, error) {
	file, err := openAt(w.root, path, false)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, 16<<10)
	n, err := file.Read(data)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return data[:n], err
}

func changePaths(changes []Change) []string {
	paths := make([]string, 0, len(changes))
	for _, change := range changes {
		paths = append(paths, change.Path)
	}
	slices.Sort(paths)
	return paths
}

// Recovery may only replay the exact deterministic baseline for one of the
// four possible ownership combinations of the two project documents.
func (w *Workspace) planInitRecovery(p initPlan) (initPlan, error) {
	observed, err := w.Pending()
	if err != nil {
		p.result.Conflicts = append(p.result.Conflicts, transactionDir)
		return p, errors.Join(ErrRecovery, err)
	}
	for _, missing := range [][]string{nil, projectDocs[:1], projectDocs[1:], projectDocs} {
		changes, err := bootstrapChanges(missing)
		if err != nil {
			return p, err
		}
		expected := PlanIntent(initOperation, changes)
		if !sameIntent(expected, observed) {
			continue
		}
		for _, entry := range expected.Changes {
			current, err := w.Inspect(entry.Path)
			if err != nil || (current.SHA256() != entry.Before && current.SHA256() != entry.After) {
				p.result.Conflicts = append(p.result.Conflicts, entry.Path)
			}
		}
		for _, path := range projectDocs {
			if slices.Contains(missing, path) {
				continue
			}
			if _, err := w.document(path); err != nil {
				p.result.Conflicts = append(p.result.Conflicts, path)
			} else {
				p.result.Preserved = append(p.result.Preserved, path)
			}
		}
		if len(p.result.Conflicts) != 0 {
			slices.Sort(p.result.Conflicts)
			return p, ErrConflict
		}
		p.result.Stack, err = w.detectStack(nil)
		if err != nil {
			return p, err
		}
		p.result.Created, p.changes, p.pending = changePaths(changes), changes, &expected
		return p, nil
	}
	p.result.Conflicts = append(p.result.Conflicts, transactionDir)
	return p, ErrRecovery
}

const initialConfig = "schema_version: 1\ncontext_budget_bytes: 16384\nstack_overrides: {}\nchecks: []\nintegrations: []\n"

const initialMemory = "# Project memory\n\nRecord durable decisions, findings, and verification evidence here. Include evidence or a source when available.\n"

const initialAgents = "# Project instructions\n" +
	"\n" +
	"When starting or resuming work, run `wefto resume` once from the project root (skip if a session hook already injected the handoff). Use the saved objective, acceptance criteria, and next action directly alongside the user's request. Only read [.wefto/state.json](.wefto/state.json) and [.wefto/memory.md](.wefto/memory.md) if the `wefto` CLI is unavailable.\n" +
	"\n" +
	"Before the first edit for a change request, save the user's goal if there is no open task: `wefto task start --id ID --objective TEXT --criteria TEXT`. Use the user's requirements for the criteria. Skip task creation for questions.\n" +
	"Run `wefto verify --allow-run` only when checks are configured. Before pausing or handing off an active task, run `wefto checkpoint --next \"what to do next\"` once.\n"

const initialReadme = "# Project\n\nDescribe the project and how to build or test it here. Project state and durable notes live under .wefto/.\n"

func bootstrapChanges(missing []string) ([]Change, error) {
	manifest := Manifest{Version: 1, Formats: Formats{Config: 1, State: 1, Memory: 1}, Files: map[string]Ownership{}}
	for _, path := range append(slices.Clone(projectDocs), recordPaths...) {
		manifest.Files[path] = Ownership{Kind: "project"}
	}
	changes := []Change{}
	for _, path := range missing {
		template := initialReadme
		if path == "AGENTS.md" {
			template = initialAgents
		}
		sum := digest([]byte(template))
		manifest.Files[path] = Ownership{Kind: "managed", Baseline: &sum}
		changes = append(changes, Change{Path: path, After: []byte(template)})
	}
	state, err := initialJSON(State{Version: 1, Revision: 1, Tasks: []Task{}})
	if err != nil {
		return nil, err
	}
	metadata, err := initialJSON(manifest)
	if err != nil {
		return nil, err
	}
	return append(changes,
		Change{Path: ConfigPath, After: []byte(initialConfig)},
		Change{Path: StatePath, After: state},
		Change{Path: MemoryPath, After: []byte(initialMemory)},
		Change{Path: ManifestPath, After: metadata},
	), nil
}

func initialJSON(value any) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode workspace template: %w", err)
	}
	return append(data, '\n'), nil
}
