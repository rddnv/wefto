package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	ConfigPath   = ".wefto/config.yaml"
	StatePath    = ".wefto/state.json"
	ManifestPath = ".wefto/manifest.json"
	MemoryPath   = ".wefto/memory.md"
	maxRecord    = 8 << 20
)

var (
	ErrInvalid     = errors.New("invalid workspace data")
	ErrVersion     = errors.New("unsupported workspace version")
	ErrUnknown     = errors.New("unknown fields prohibit writing")
	ErrUnsafePath  = errors.New("unsafe workspace path")
	ErrConflict    = errors.New("workspace conflict")
	ErrUnsupported = errors.New("unsupported workspace filesystem")
	ErrRecovery    = errors.New("workspace transaction needs recovery")

	idPattern  = regexp.MustCompile("^[A-Za-z0-9_.-]{1,64}$")
	shaPattern = regexp.MustCompile("^[0-9a-f]{64}$")
)

type Config struct {
	Version      int                 `json:"schema_version"`
	BudgetBytes  int                 `json:"context_budget_bytes"`
	Overrides    map[string][]string `json:"stack_overrides"`
	Checks       []Check             `json:"checks"`
	Integrations []string            `json:"integrations"`
}

type Check struct {
	ID      string   `json:"id"`
	Argv    []string `json:"argv"`
	CWD     string   `json:"cwd"`
	Timeout int      `json:"timeout_seconds"`
}

type State struct {
	Version    int         `json:"schema_version"`
	Revision   int         `json:"revision"`
	ActiveTask *string     `json:"active_task"`
	Tasks      []Task      `json:"tasks"`
	Checkpoint *Checkpoint `json:"checkpoint"`
	NextBatch  *string     `json:"next_batch"`
}

type Task struct {
	ID               string     `json:"id"`
	Batch            *string    `json:"batch"`
	Objective        string     `json:"objective"`
	Acceptance       string     `json:"acceptance"`
	AcceptanceSHA256 *string    `json:"acceptance_sha256,omitempty"`
	Status           string     `json:"status"`
	Completed        []string   `json:"completed"`
	NextAction       string     `json:"next_action"`
	Blockers         []string   `json:"blockers"`
	References       []string   `json:"references"`
	Evidence         []Evidence `json:"evidence"`
}

type Checkpoint struct {
	TaskID        string           `json:"task_id"`
	StateRevision int              `json:"state_revision"`
	CapturedAt    string           `json:"captured_at"`
	Git           *Git             `json:"git"`
	Inventory     []InventoryEntry `json:"inventory"`
	Limitations   []string         `json:"limitations"`
}

type Git struct {
	Head   *string `json:"head"`
	Branch *string `json:"branch"`
}

type InventoryEntry struct {
	Path           string  `json:"path"`
	IndexStatus    *string `json:"index_status"`
	WorktreeStatus *string `json:"worktree_status"`
	IndexOID       *string `json:"index_oid"`
	SHA256         *string `json:"sha256"`
}

type Input struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type Evidence struct {
	ID             string   `json:"id"`
	Command        string   `json:"command"`
	Outcome        string   `json:"outcome"`
	TestedAt       string   `json:"tested_at"`
	Inputs         []Input  `json:"inputs"`
	Summary        string   `json:"summary"`
	Head           *string  `json:"head,omitempty"`
	ExitCode       *int     `json:"exit_code,omitempty"`
	DurationMS     *int     `json:"duration_ms,omitempty"`
	Limitations    []string `json:"limitations,omitempty"`
	InputSetSHA256 *string  `json:"input_set_sha256,omitempty"`
	IndexSHA256    *string  `json:"index_sha256,omitempty"`
}

type Manifest struct {
	Version   int                  `json:"schema_version"`
	Formats   Formats              `json:"formats"`
	Files     map[string]Ownership `json:"files"`
	Migration *Migration           `json:"migration"`
}

type Formats struct {
	Config int `json:"config"`
	State  int `json:"state"`
	Memory int `json:"memory"`
}

type Ownership struct {
	Kind     string  `json:"ownership"`
	Baseline *string `json:"baseline_sha256,omitempty"`
}

type Migration struct {
	FromVersion   int    `json:"from_version"`
	ToVersion     int    `json:"to_version"`
	TransactionID string `json:"transaction_id"`
}

func ParseConfig(data []byte) (Config, error)     { return parseConfig(data, false) }
func ParseState(data []byte) (State, error)       { return parseState(data, false) }
func ParseManifest(data []byte) (Manifest, error) { return parseManifest(data, false) }

func parseConfig(data []byte, strict bool) (Config, error) {
	var result Config
	if err := textRecord(data); err != nil {
		return result, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || decoder.Decode(&extra) != io.EOF {
		return result, invalid("expected one valid YAML document")
	}
	value, err := yamlValue(doc.Content[0], 0)
	if err == nil {
		err = decodeRecord(value, &result, strict)
	}
	if err != nil {
		return result, err
	}
	if result.BudgetBytes <= 0 {
		return result, invalid("context_budget_bytes must be positive")
	}
	for category := range result.Overrides {
		switch category {
		case "languages", "frameworks", "packages", "tests", "conventions":
		default:
			return result, invalid("unknown stack override category")
		}
	}
	seen := map[string]bool{}
	for _, check := range result.Checks {
		if !uniqueID(seen, check.ID) || len(check.Argv) == 0 || strings.TrimSpace(check.Argv[0]) == "" ||
			check.Timeout <= 0 || (check.CWD != "." && validatePath(check.CWD) != nil) {
			return result, invalid("invalid check ID, argv, directory or timeout")
		}
		for _, arg := range check.Argv {
			if strings.ContainsRune(arg, 0) {
				return result, invalid("a check argument contains a NUL")
			}
		}
	}
	for _, id := range result.Integrations {
		if !idPattern.MatchString(id) {
			return result, invalid("invalid integration ID")
		}
	}
	return result, nil
}

func parseState(data []byte, strict bool) (State, error) {
	var result State
	if err := parseJSONRecord(data, &result, strict); err != nil {
		return result, err
	}
	if result.Revision <= 0 || (result.NextBatch != nil && !idPattern.MatchString(*result.NextBatch)) {
		return result, invalid("invalid revision or next batch")
	}
	seen := map[string]bool{}
	for _, task := range result.Tasks {
		if !uniqueID(seen, task.ID) || (task.Batch != nil && !idPattern.MatchString(*task.Batch)) ||
			strings.TrimSpace(task.Objective) == "" || !localReference(task.Acceptance) ||
			(task.AcceptanceSHA256 != nil && !shaPattern.MatchString(*task.AcceptanceSHA256)) {
			return result, invalid("invalid task identity, objective or acceptance reference")
		}
		switch task.Status {
		case "in_progress":
		case "blocked":
			if len(task.Blockers) == 0 {
				return result, invalid("blocked task must have a blocker")
			}
		case "complete":
			if len(task.Blockers) != 0 {
				return result, invalid("complete task has blockers")
			}
		default:
			return result, invalid("invalid task status")
		}
		for _, ref := range task.References {
			if !localReference(ref) {
				return result, invalid("invalid task reference")
			}
		}
		steps := map[string]bool{}
		for _, step := range task.Completed {
			if !uniqueID(steps, step) {
				return result, invalid("invalid or repeated completed step")
			}
		}
		records := map[string]bool{}
		for _, e := range task.Evidence {
			if !uniqueID(records, e.ID) || strings.TrimSpace(e.Command) == "" || !utcTimestamp(e.TestedAt) ||
				(e.DurationMS != nil && *e.DurationMS < 0) ||
				(e.InputSetSHA256 != nil && !shaPattern.MatchString(*e.InputSetSHA256)) ||
				(e.IndexSHA256 != nil && !shaPattern.MatchString(*e.IndexSHA256)) {
				return result, invalid("invalid evidence identity, command, time or duration")
			}
			switch e.Outcome {
			case "passed":
				if len(e.Inputs) == 0 || (e.ExitCode != nil && *e.ExitCode != 0) {
					return result, invalid("unattributed or inconsistent passing evidence")
				}
			case "failed", "unavailable", "skipped", "timed_out":
			default:
				return result, invalid("invalid evidence outcome")
			}
			for _, input := range e.Inputs {
				if validatePath(input.Path) != nil || !shaPattern.MatchString(input.SHA256) {
					return result, invalid("invalid evidence input")
				}
			}
		}
	}
	if result.ActiveTask != nil && !seen[*result.ActiveTask] {
		return result, invalid("unknown active task")
	}
	if c := result.Checkpoint; c != nil {
		if !seen[c.TaskID] || c.StateRevision <= 0 || c.StateRevision > result.Revision || !utcTimestamp(c.CapturedAt) {
			return result, invalid("invalid checkpoint task, revision or time")
		}
		paths := map[string]bool{}
		for _, entry := range c.Inventory {
			if validatePath(entry.Path) != nil || paths[entry.Path] ||
				(entry.SHA256 != nil && !shaPattern.MatchString(*entry.SHA256)) ||
				!gitStatus(entry.IndexStatus) || !gitStatus(entry.WorktreeStatus) {
				return result, invalid("invalid checkpoint inventory entry")
			}
			paths[entry.Path] = true
		}
	}
	return result, nil
}

func parseManifest(data []byte, strict bool) (Manifest, error) {
	var result Manifest
	if err := parseJSONRecord(data, &result, strict); err != nil {
		return result, err
	}
	if result.Formats.Config != 1 || result.Formats.State != 1 || result.Formats.Memory != 1 {
		return result, fmt.Errorf("%w: workspace formats", ErrVersion)
	}

	for _, required := range []string{StatePath, ManifestPath} {
		if result.Files[required].Kind != "project" {
			return result, invalid("state and manifest must be project-owned")
		}
	}
	paths := map[string]bool{}
	for path, owner := range result.Files {
		key := strings.ToLower(path)
		if validatePath(path) != nil || paths[key] {
			return result, invalid("invalid or ambiguous manifest path")
		}
		paths[key] = true
		switch owner.Kind {
		case "project":
			if owner.Baseline != nil {
				return result, invalid("project file has a template baseline")
			}
		case "managed":
			if owner.Baseline == nil || !shaPattern.MatchString(*owner.Baseline) || path == StatePath || path == ManifestPath {
				return result, invalid("invalid managed file baseline or ownership")
			}
		default:
			return result, invalid("invalid file ownership")
		}
	}
	if m := result.Migration; m != nil {
		if m.FromVersion <= 0 || m.ToVersion <= 0 || m.FromVersion == m.ToVersion || !idPattern.MatchString(m.TransactionID) {
			return result, invalid("invalid migration")
		}
	}
	return result, nil
}

func parseJSONRecord(data []byte, out any, strict bool) error {
	value, err := readJSON(data)
	if err != nil {
		return err
	}
	return decodeRecord(value, out, strict)
}

func decodeRecord(value any, out any, strict bool) error {
	object, ok := value.(map[string]any)
	if !ok {
		return invalid("expected a mapping")
	}
	version, ok := object["schema_version"].(json.Number)
	if !ok {
		return invalid("schema_version must be an integer")
	}
	n, err := version.Int64()
	if err != nil || n <= 0 {
		return invalid("schema_version must be a positive integer")
	}
	if n != 1 {
		return fmt.Errorf("%w: %d", ErrVersion, n)
	}
	return decodeShape(value, out, strict)
}

func decodeShape(value any, out any, strict bool) error {
	target := reflect.ValueOf(out).Elem()
	return assign(value, target, strict, "record")
}

// The wire tags define exact field names. Non-optional fields are required,
// including nullable fields. Unknown fields are allowed only for reads.
func assign(value any, target reflect.Value, strict bool, field string) error {
	if target.Kind() == reflect.Pointer {
		if value == nil {
			return nil
		}
		target.Set(reflect.New(target.Type().Elem()))
		return assign(value, target.Elem(), strict, field)
	}
	switch target.Kind() {
	case reflect.Struct:
		m, ok := value.(map[string]any)
		if !ok {
			break
		}
		known := 0
		for i := 0; i < target.NumField(); i++ {
			name, option, _ := strings.Cut(target.Type().Field(i).Tag.Get("json"), ",")
			child, exists := m[name]
			if !exists && option == "omitempty" {
				continue
			}
			if !exists {
				return invalid("missing field " + field + "." + name)
			}
			known++
			if err := assign(child, target.Field(i), strict, field+"."+name); err != nil {
				return err
			}
		}
		if strict && known != len(m) {
			return fmt.Errorf("%w in %s", ErrUnknown, field)
		}
		return nil
	case reflect.Map:
		m, ok := value.(map[string]any)
		if !ok {
			break
		}
		target.Set(reflect.MakeMapWithSize(target.Type(), len(m)))
		for key, value := range m {
			entry := reflect.New(target.Type().Elem()).Elem()
			if err := assign(value, entry, strict, field+" entry"); err != nil {
				return err
			}
			target.SetMapIndex(reflect.ValueOf(key), entry)
		}
		return nil
	case reflect.Slice:
		values, ok := value.([]any)
		if !ok {
			break
		}
		target.Set(reflect.MakeSlice(target.Type(), len(values), len(values)))
		for i, child := range values {
			if err := assign(child, target.Index(i), strict, field+" item"); err != nil {
				return err
			}
		}
		return nil
	case reflect.Int, reflect.Uint32, reflect.Uint64:
		if number, ok := value.(json.Number); ok {
			if target.Kind() == reflect.Int {
				n, err := number.Int64()
				if err == nil && !target.OverflowInt(n) {
					target.SetInt(n)
					return nil
				}
			} else {
				n, err := strconv.ParseUint(string(number), 10, 64)
				if err == nil && !target.OverflowUint(n) {
					target.SetUint(n)
					return nil
				}
			}
		}
	case reflect.Bool:
		if b, ok := value.(bool); ok {
			target.SetBool(b)
			return nil
		}
	case reflect.String:
		if s, ok := value.(string); ok {
			target.SetString(s)
			return nil
		}
	}
	return invalid("wrong type for " + field)
}

func readJSON(data []byte) (any, error) {
	if err := textRecord(data); err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	value, err := jsonValue(d, 0)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, invalid("trailing JSON content")
	}
	return value, nil
}

func jsonValue(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, invalid("JSON nesting exceeds limit")
	}
	token, err := d.Token()
	if err != nil {
		return nil, invalid("malformed JSON")
	}
	switch token {
	case json.Delim('{'):
		fields := map[string]any{}
		for d.More() {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return nil, invalid("malformed JSON key")
			}
			if _, exists := fields[name]; exists {
				return nil, invalid("duplicate JSON key")
			}
			fields[name], err = jsonValue(d, depth+1)
			if err != nil {
				return nil, err
			}
		}
		token, err = d.Token()
		if err == nil && token == json.Delim('}') {
			return fields, nil
		}
	case json.Delim('['):
		items := []any{}
		for d.More() {
			entry, err := jsonValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, entry)
		}
		token, err = d.Token()
		if err == nil && token == json.Delim(']') {
			return items, nil
		}
	default:
		return token, nil
	}
	return nil, invalid("malformed JSON")
}

func yamlValue(node *yaml.Node, depth int) (any, error) {
	if depth > 64 || node.Anchor != "" || node.Style&yaml.TaggedStyle != 0 || node.Kind == yaml.AliasNode {
		return nil, invalid("YAML aliases, anchors, explicit tags and excessive nesting are unsupported")
	}
	switch node.Kind {
	case yaml.MappingNode:
		fields := map[string]any{}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || key.Anchor != "" ||
				key.Style&yaml.TaggedStyle != 0 || key.Value == "<<" {
				return nil, invalid("expected a plain YAML string key")
			}
			if _, exists := fields[key.Value]; exists {
				return nil, invalid("duplicate YAML key")
			}
			value, err := yamlValue(node.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			fields[key.Value] = value
		}
		return fields, nil
	case yaml.SequenceNode:
		items := make([]any, len(node.Content))
		for i, child := range node.Content {
			value, err := yamlValue(child, depth+1)
			if err != nil {
				return nil, err
			}
			items[i] = value
		}
		return items, nil
	case yaml.ScalarNode:
		switch node.ShortTag() {
		case "!!str":
			return node.Value, nil
		case "!!int":
			var n int64
			if node.Decode(&n) == nil {
				return json.Number(fmt.Sprint(n)), nil
			}
		case "!!null":
			return nil, nil
		case "!!bool", "!!float", "!!timestamp":
			// Plain values may appear in unknown read-only fields. They
			// cannot be coerced into a string or integer schema field.
			return node, nil
		}
	}
	return nil, invalid("unsupported YAML value")
}

func textRecord(data []byte) error {
	if len(data) == 0 || len(data) > maxRecord || !utf8.Valid(data) {
		return invalid("expected a bounded UTF-8 record")
	}
	return nil
}

func invalid(message string) error { return fmt.Errorf("%w: %s", ErrInvalid, message) }

func uniqueID(seen map[string]bool, id string) bool {
	if seen[id] || !idPattern.MatchString(id) {
		return false
	}
	seen[id] = true
	return true
}

func utcTimestamp(value string) bool {
	_, err := time.Parse(time.RFC3339, value)
	return err == nil && (strings.HasSuffix(value, "Z") || strings.HasSuffix(value, "+00:00"))
}

func gitStatus(value *string) bool {
	return value == nil || (len(*value) == 1 && strings.Contains(" MTADRCU?!", *value))
}

func localReference(ref string) bool {
	path, fragment, hasFragment := strings.Cut(ref, "#")
	return validatePath(path) == nil && (!hasFragment || (fragment != "" && !strings.ContainsAny(fragment, "#\x00\r\n")))
}
