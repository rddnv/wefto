package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"go.yaml.in/yaml/v3"
)

const (
	updateOperation  = "update"
	migrateOperation = "migrate"
)

type UpdateChange struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Reason string `json:"reason"`
}

type UpdateResult struct {
	Changes   []UpdateChange `json:"changes"`
	Conflicts []string       `json:"conflicts"`
	Applied   bool           `json:"applied"`
}

// Update previews bundled template and schema updates offline by default.
// When apply is true, it validates ownership and applies changes transactionally
// (or resumes/rolls back a matching interrupted update transaction).
func (w *Workspace) Update(apply bool) (UpdateResult, error) {
	res := UpdateResult{
		Changes:   []UpdateChange{},
		Conflicts: []string{},
		Applied:   false,
	}

	pending, err := existsAt(w.root, transactionDir)
	if err != nil {
		return res, err
	}
	if pending {
		return w.handlePendingUpdate(apply, res)
	}

	// Detect legacy v0 schema workspaces before standard v1 parsing.
	manifestRaw, manifestStamp, err := w.inspect(ManifestPath)
	if err != nil {
		return res, err
	}
	manifestVer, err := peekJSONSchemaVersion(manifestRaw)
	if err != nil {
		return res, err
	}
	if manifestVer == 0 {
		return w.planOrApplyV0Migration(apply, manifestRaw, manifestStamp, res)
	}
	if manifestVer != 1 {
		return res, fmt.Errorf("%w: %d", ErrVersion, manifestVer)
	}

	records, err := w.ReadRecords()
	if err != nil {
		return res, err
	}
	if records.Manifest.Migration != nil {
		res.Conflicts = append(res.Conflicts, ManifestPath)
		return res, ErrRecovery
	}

	nextManifest := cloneManifest(records.Manifest)
	var fileChanges []Change

	manifestPaths := make([]string, 0, len(records.Manifest.Files))
	for p := range records.Manifest.Files {
		manifestPaths = append(manifestPaths, p)
	}
	slices.Sort(manifestPaths)

	for _, docPath := range manifestPaths {
		owner, listed := records.Manifest.Files[docPath]
		if !listed || owner.Kind != "managed" || owner.Baseline == nil {
			continue
		}
		targetTemplate, ok := bundledTemplateForPath(docPath)
		if !ok {
			continue
		}
		targetDigest := digest([]byte(targetTemplate))
		liveStamp, err := w.Inspect(docPath)
		if err != nil {
			if errors.Is(err, ErrUnsafePath) {
				res.Conflicts = append(res.Conflicts, docPath)
				continue
			}
			return res, err
		}
		if liveStamp.info == nil || liveStamp.SHA256() != *owner.Baseline {
			// User modified or removed a managed baseline file -> never silently overwrite.
			res.Conflicts = append(res.Conflicts, docPath)
			continue
		}
		if *owner.Baseline == targetDigest {
			continue
		}
		fileChanges = append(fileChanges, Change{
			Path:   docPath,
			Before: liveStamp,
			After:  []byte(targetTemplate),
		})
		sum := targetDigest
		nextManifest.Files[docPath] = Ownership{Kind: "managed", Baseline: &sum}
		res.Changes = append(res.Changes, UpdateChange{
			Path:   docPath,
			Action: "update",
			Reason: "Update clean managed template to current bundled baseline.",
		})
	}

	slices.Sort(res.Conflicts)
	if len(res.Conflicts) > 0 {
		return res, ErrConflict
	}
	if len(fileChanges) == 0 {
		return res, nil
	}

	nextManifestBytes, err := initialJSON(nextManifest)
	if err != nil {
		return res, err
	}
	fileChanges = append(fileChanges, Change{
		Path:   ManifestPath,
		Before: manifestStamp,
		After:  nextManifestBytes,
	})
	res.Changes = append(res.Changes, UpdateChange{
		Path:   ManifestPath,
		Action: "update",
		Reason: "Record updated managed template baselines in manifest.",
	})

	if !apply {
		return res, nil
	}
	if err := w.Apply(updateOperation, fileChanges); err != nil {
		return res, err
	}
	res.Applied = true
	return res, nil
}

func (w *Workspace) handlePendingUpdate(apply bool, res UpdateResult) (UpdateResult, error) {
	observed, err := w.Pending()
	if err != nil {
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, errors.Join(ErrRecovery, err)
	}
	if observed.Operation != updateOperation && observed.Operation != migrateOperation {
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, ErrRecovery
	}

	// Validate that every entry in the pending journal matches an authorized
	// bundled template or v1 workspace record target, and check target digests.
	expected, ok := w.authorizePendingUpdateIntent(observed)
	if !ok {
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, ErrRecovery
	}

	for _, c := range expected.Changes {
		res.Changes = append(res.Changes, UpdateChange{
			Path:   c.Path,
			Action: "recover",
			Reason: "Complete or roll back interrupted " + expected.Operation + " transaction.",
		})
	}
	if !apply {
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, ErrRecovery
	}
	if err := w.Recover(expected); err != nil {
		if errors.Is(err, ErrRolledBack) {
			res.Conflicts = append(res.Conflicts, transactionDir)
			return res, err
		}
		res.Conflicts = append(res.Conflicts, transactionDir)
		return res, errors.Join(ErrConflict, err)
	}
	res.Applied = true
	return res, nil
}

func (w *Workspace) authorizePendingUpdateIntent(observed Intent) (Intent, bool) {
	if len(observed.Changes) == 0 {
		return Intent{}, false
	}
	for _, c := range observed.Changes {
		switch {
		case c.Path == ConfigPath || c.Path == StatePath || c.Path == ManifestPath:
			if c.Before == "" || c.After == "" {
				return Intent{}, false
			}
		default:
			tmpl, ok := bundledTemplateForPath(c.Path)
			if !ok || observed.Operation != updateOperation || c.After != digest([]byte(tmpl)) {
				return Intent{}, false
			}
		}
		// Verify current live file matches either Before or After (never divergent user bytes).
		live, err := w.Inspect(c.Path)
		if err != nil {
			return Intent{}, false
		}
		if live.SHA256() != c.Before && live.SHA256() != c.After {
			return Intent{}, false
		}
	}
	return observed, true
}

func (w *Workspace) planOrApplyV0Migration(apply bool, manifestRaw []byte, manifestStamp Stamp, res UpdateResult) (UpdateResult, error) {
	cfgRaw, cfgStamp, err := w.inspect(ConfigPath)
	if err != nil {
		return res, err
	}
	stateRaw, stateStamp, err := w.inspect(StatePath)
	if err != nil {
		return res, err
	}
	cfgVer, err := peekYAMLSchemaVersion(cfgRaw)
	if err != nil {
		return res, err
	}
	stateVer, err := peekJSONSchemaVersion(stateRaw)
	if err != nil {
		return res, err
	}
	// Reject mixed unsupported versions (e.g. v0 + v2).
	if (cfgVer != 0 && cfgVer != 1) || (stateVer != 0 && stateVer != 1) {
		return res, fmt.Errorf("%w: mixed or unsupported schema versions", ErrVersion)
	}

	// Transform v0 -> v1 preserving all user values.
	nextCfg, err := migrateConfigV0ToV1(cfgRaw)
	if err != nil {
		return res, err
	}
	nextState, err := migrateStateV0ToV1(stateRaw)
	if err != nil {
		return res, err
	}
	v0Manifest, nextManifestBytes, err := migrateManifestV0ToV1(manifestRaw)
	if err != nil {
		return res, err
	}

	var fileChanges []Change
	if !bytes.Equal(cfgRaw, nextCfg) {
		fileChanges = append(fileChanges, Change{Path: ConfigPath, Before: cfgStamp, After: nextCfg})
		res.Changes = append(res.Changes, UpdateChange{Path: ConfigPath, Action: "migrate", Reason: "Migrate config schema from v0 to v1 preserving user settings."})
	}
	if !bytes.Equal(stateRaw, nextState) {
		fileChanges = append(fileChanges, Change{Path: StatePath, Before: stateStamp, After: nextState})
		res.Changes = append(res.Changes, UpdateChange{Path: StatePath, Action: "migrate", Reason: "Migrate state schema from v0 to v1 preserving tasks and evidence."})
	}
	fileChanges = append(fileChanges, Change{Path: ManifestPath, Before: manifestStamp, After: nextManifestBytes})
	res.Changes = append(res.Changes, UpdateChange{Path: ManifestPath, Action: "migrate", Reason: "Migrate manifest schema from v0 to v1."})

	if !apply {
		return res, nil
	}
	custom := func() (Manifest, Stamp, error) {
		data, stamp, err := w.inspect(ManifestPath)
		if err != nil {
			return Manifest{}, Stamp{}, err
		}
		if !manifestStamp.matches(stamp) {
			return Manifest{}, Stamp{}, fmt.Errorf("%w: manifest changed", ErrConflict)
		}
		if v, err := peekJSONSchemaVersion(data); err != nil || v != 0 {
			return Manifest{}, Stamp{}, fmt.Errorf("%w: manifest version changed", ErrConflict)
		}
		return v0Manifest, stamp, nil
	}
	if err := w.applyWithManifest(migrateOperation, fileChanges, custom, nil); err != nil {
		return res, err
	}
	res.Applied = true
	return res, nil
}

func cloneManifest(m Manifest) Manifest {
	out := m
	out.Files = make(map[string]Ownership, len(m.Files))
	for k, v := range m.Files {
		if v.Baseline != nil {
			b := *v.Baseline
			v.Baseline = &b
		}
		out.Files[k] = v
	}
	return out
}

func peekJSONSchemaVersion(data []byte) (int64, error) {
	val, err := readJSON(data)
	if err != nil {
		return -1, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return -1, invalid("expected JSON object")
	}
	num, ok := obj["schema_version"].(json.Number)
	if !ok {
		return -1, invalid("schema_version must be an integer")
	}
	return num.Int64()
}

func peekYAMLSchemaVersion(data []byte) (int64, error) {
	if err := textRecord(data); err != nil {
		return -1, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil || len(doc.Content) != 1 || dec.Decode(&extra) != io.EOF {
		return -1, invalid("expected one valid YAML document")
	}
	val, err := yamlValue(doc.Content[0], 0)
	if err != nil {
		return -1, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return -1, invalid("expected YAML mapping")
	}
	num, ok := obj["schema_version"].(json.Number)
	if !ok {
		return -1, invalid("schema_version must be an integer")
	}
	return num.Int64()
}

func migrateConfigV0ToV1(raw []byte) ([]byte, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc, extra yaml.Node
	if err := dec.Decode(&doc); err != nil || len(doc.Content) != 1 || dec.Decode(&extra) != io.EOF {
		return nil, invalid("expected one valid YAML document")
	}
	val, err := yamlValue(doc.Content[0], 0)
	if err != nil {
		return nil, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return nil, invalid("expected YAML mapping")
	}
	obj["schema_version"] = json.Number("1")
	if _, ok := obj["context_budget_bytes"]; !ok {
		obj["context_budget_bytes"] = json.Number("16384")
	}
	if _, ok := obj["stack_overrides"]; !ok {
		obj["stack_overrides"] = map[string]any{}
	}
	if _, ok := obj["checks"]; !ok {
		obj["checks"] = []any{}
	}
	if _, ok := obj["integrations"]; !ok {
		obj["integrations"] = []any{}
	}
	var cfg Config
	if err := decodeRecord(obj, &cfg, true); err != nil {
		return nil, err
	}
	// Re-encode clean v1 YAML.
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	yamlOut := map[string]any{
		"schema_version":       1,
		"context_budget_bytes": cfg.BudgetBytes,
		"stack_overrides":      cfg.Overrides,
		"checks":               cfg.Checks,
		"integrations":         cfg.Integrations,
	}
	if err := enc.Encode(yamlOut); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if _, err := parseConfig(out, true); err != nil {
		return nil, err
	}
	return out, nil
}

func migrateStateV0ToV1(raw []byte) ([]byte, error) {
	val, err := readJSON(raw)
	if err != nil {
		return nil, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return nil, invalid("expected JSON object")
	}
	obj["schema_version"] = json.Number("1")
	if _, ok := obj["checkpoint"]; !ok {
		obj["checkpoint"] = nil
	}
	if _, ok := obj["next_batch"]; !ok {
		obj["next_batch"] = nil
	}
	if _, ok := obj["active_task"]; !ok {
		obj["active_task"] = nil
	}
	if _, ok := obj["tasks"]; !ok {
		obj["tasks"] = []any{}
	}
	var st State
	if err := decodeRecord(obj, &st, true); err != nil {
		return nil, err
	}
	out, err := initialJSON(st)
	if err != nil {
		return nil, err
	}
	if _, err := parseState(out, true); err != nil {
		return nil, err
	}
	return out, nil
}

func migrateManifestV0ToV1(raw []byte) (Manifest, []byte, error) {
	val, err := readJSON(raw)
	if err != nil {
		return Manifest{}, nil, err
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return Manifest{}, nil, invalid("expected JSON object")
	}
	obj["schema_version"] = json.Number("1")
	obj["formats"] = map[string]any{
		"config": json.Number("1"),
		"state":  json.Number("1"),
		"memory": json.Number("1"),
	}
	if _, ok := obj["migration"]; !ok {
		obj["migration"] = nil
	}
	var m Manifest
	if err := decodeRecord(obj, &m, true); err != nil {
		return Manifest{}, nil, err
	}
	out, err := initialJSON(m)
	if err != nil {
		return Manifest{}, nil, err
	}
	parsed, err := parseManifest(out, true)
	if err != nil {
		return Manifest{}, nil, err
	}
	return parsed, out, nil
}
