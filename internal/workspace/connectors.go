package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
)

var connectorPaths = map[string]string{"claude": ".claude/settings.local.json", "codex": ".codex/hooks.json"}
var hookToken = regexp.MustCompile(`^[a-f0-9]{32}$`)

type registration struct {
	Token      string `json:"token"`
	Executable string `json:"executable"`
	Directory  string `json:"directory"`
	Observed   bool   `json:"observed"`
}

func registrationPath(agent string) string { return ".wefto/connectors/" + agent + ".json" }

func (w *Workspace) registration(agent string) (registration, Stamp, error) {
	var r registration
	raw, stamp, err := w.inspect(registrationPath(agent))
	if errors.Is(err, fs.ErrNotExist) {
		return r, Stamp{}, nil
	}
	if err != nil {
		return r, stamp, err
	}
	value, err := readJSON(raw)
	if err != nil {
		return r, stamp, err
	}
	if err = decodeShape(value, &r, true); err != nil || (r != (registration{}) && (!hookToken.MatchString(r.Token) || r.Executable == "" || r.Directory == "")) {
		return r, stamp, ErrInvalid
	}
	return r, stamp, nil
}

func (w *Workspace) writeRegistration(agent string, r registration, s Stamp) error {
	p := registrationPath(agent)
	if err := w.ensureSafeParentDir(p); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return w.replace(Change{Path: p, Before: s, After: raw}, newFileMode(), nil)
}

func hostGroups(agent string, r registration) map[string]any {
	matcher := "Edit|Write|MultiEdit|NotebookEdit"
	if agent == "codex" {
		matcher = "apply_patch|Edit|Write"
	}
	groups := map[string]any{}
	for _, event := range []string{"SessionStart", "PostToolUse", "Stop"} {
		handler := map[string]any{"type": "command", "timeout": json.Number("15")}
		if agent == "claude" {
			handler["command"] = r.Executable
			handler["args"] = []any{"hook", agent, r.Token}
		} else {
			exe := `'` + strings.ReplaceAll(r.Executable, `'`, `'"'"'`) + `'`
			if runtime.GOOS == "windows" {
				exe = "\"" + r.Executable + "\""
			}
			handler["command"] = exe + " hook " + agent + " " + r.Token
		}
		group := map[string]any{"hooks": []any{handler}}
		if event == "PostToolUse" {
			group["matcher"] = matcher
		}
		groups[event] = group
	}
	return groups
}

func (w *Workspace) settings(agent string) (map[string]any, Stamp, error) {
	raw, s, err := w.inspect(connectorPaths[agent])
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, Stamp{}, nil
	}
	if err != nil {
		return nil, s, err
	}
	v, err := readJSON(raw)
	if err != nil {
		return nil, s, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, s, ErrInvalid
	}
	return obj, s, nil
}

// ConfigureConnector merges only the registration's exact event groups.
func (w *Workspace) ConfigureConnector(agent, executable string, enable bool) error {
	p, ok := connectorPaths[agent]
	if !ok || !filepath.IsAbs(executable) {
		return ErrArgument
	}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	if err = w.requireIdle(); err != nil {
		return err
	}
	_, manifestStamp, err := w.writeManifest()
	if err != nil {
		return err
	}
	obj, s, err := w.settings(agent)
	if err != nil {
		return err
	}
	r, rs, err := w.registration(agent)
	if err != nil {
		return err
	}
	if r.Token == "" && !enable {
		return nil
	}
	directory, err := w.DirectoryID()
	if err != nil {
		return err
	}
	fresh := r.Token == ""
	if enable && !fresh && (r.Executable != executable || r.Directory != directory) {
		return fmt.Errorf("%w: disconnect before registering a different installation", ErrConflict)
	}
	if fresh {
		var nonce [16]byte
		if _, err = rand.Read(nonce[:]); err != nil {
			return err
		}
		r = registration{Token: hex.EncodeToString(nonce[:]), Executable: executable, Directory: directory}
	}
	hooks := map[string]any{}
	if v, exists := obj["hooks"]; exists {
		hooks, ok = v.(map[string]any)
		if !ok {
			return ErrInvalid
		}
	}
	changed := false
	for event, group := range hostGroups(agent, r) {
		var kept []any
		found := false
		if v, exists := hooks[event]; exists {
			list, valid := v.([]any)
			if !valid {
				return ErrInvalid
			}
			for _, entry := range list {
				if reflect.DeepEqual(entry, group) {
					found = true
					if !enable {
						changed = true
						continue
					}
				} else if b, _ := json.Marshal(entry); strings.Contains(string(b), r.Token) {
					return fmt.Errorf("%w: connector hook was edited", ErrConflict)
				}
				kept = append(kept, entry)
			}
		}
		if enable && !found {
			kept = append(kept, group)
			changed = true
		}
		if len(kept) > 0 {
			hooks[event] = kept
		} else if found {
			delete(hooks, event)
		}
	}
	if changed {
		if len(hooks) > 0 {
			obj["hooks"] = hooks
		} else {
			delete(obj, "hooks")
		}
		raw, err := json.MarshalIndent(obj, "", "  ")
		if err != nil {
			return err
		}
		if err = w.ensureSafeParentDir(p); err != nil {
			return err
		}
		if err = w.replace(Change{Path: p, Before: s, After: append(raw, '\n')}, newFileMode(), w.manifestGuard(manifestStamp)); err != nil {
			return err
		}
	}
	if fresh {
		if err = w.writeRegistration(agent, r, rs); err != nil {
			return err
		}
	}
	if !enable {
		return w.writeRegistration(agent, registration{}, rs)
	}
	return nil
}

func (w *Workspace) CheckConnector(agent, token string, observedStartup bool) error {
	if _, ok := connectorPaths[agent]; !ok {
		return ErrArgument
	}
	unlock, err := w.beginWrite()
	if err != nil {
		return err
	}
	defer unlock()
	if err = w.requireIdle(); err != nil {
		return err
	}
	r, s, err := w.registration(agent)
	if err != nil {
		return err
	}
	directory, err := w.DirectoryID()
	if err != nil {
		return err
	}
	if !hookToken.MatchString(token) || r.Token != token || r.Directory != directory {
		return ErrConflict
	}
	if r.Observed || !observedStartup {
		return nil
	}
	r.Observed = true
	return w.writeRegistration(agent, r, s)
}

func (w *Workspace) ConnectorRegistered(agent string) bool {
	if _, ok := connectorPaths[agent]; !ok {
		return false
	}
	r, _, err := w.registration(agent)
	return err == nil && r.Token != ""
}

func (w *Workspace) connectorDiagnostics() []DoctorFinding {
	var findings []DoctorFinding
	for _, agent := range []string{"claude", "codex"} {
		r, _, err := w.registration(agent)
		if err == nil && r.Token == "" {
			continue
		}
		msg := "Installed. Waiting for a trusted session to start."
		severity := "info"
		if r.Observed {
			msg = "A session startup has delivered a handoff."
		}
		obj, _, configErr := w.settings(agent)
		hooks, _ := obj["hooks"].(map[string]any)
		for event, group := range hostGroups(agent, r) {
			list, _ := hooks[event].([]any)
			found := false
			for _, item := range list {
				if reflect.DeepEqual(item, group) {
					found = true
					break
				}
			}
			if !found {
				configErr = ErrConflict
			}
		}
		directory, dirErr := w.DirectoryID()
		exeInfo, exeErr := os.Stat(r.Executable)
		if err != nil || configErr != nil || dirErr != nil || r.Directory != directory {
			msg = "Incomplete or edited connector configuration."
			severity = "warning"
		} else if exeErr != nil || !exeInfo.Mode().IsRegular() {
			msg = "Installed connector points to a missing Wefto executable. Run wefto disconnect then wefto connect to refresh."
			severity = "warning"
		}
		findings = append(findings, DoctorFinding{ID: "connector-" + agent, Severity: severity, Message: msg})
	}
	return findings
}

// ensureCriteria creates an immutable per-task acceptance reference. Identical
// retries reuse the record if the session ended before task creation.
func (w *Workspace) ensureCriteria(id, text string) (string, error) {
	if !idPattern.MatchString(id) || strings.TrimSpace(text) == "" || len(text) > 4096 || RedactText(text) != text {
		return "", ErrArgument
	}
	p := ".wefto/tasks/" + id + ".md"
	raw := []byte(strings.TrimSpace(text) + "\n")
	unlock, err := w.beginWrite()
	if err != nil {
		return "", err
	}
	defer unlock()
	if err = w.requireIdle(); err != nil {
		return "", err
	}
	if _, _, err := w.writeManifest(); err != nil {
		return "", err
	}
	stateBytes, _, err := w.inspect(StatePath)
	if err != nil {
		return "", err
	}
	state, err := ParseState(stateBytes)
	if err != nil {
		return "", err
	}
	if active := findActiveTask(&state); active != nil && active.Status != "complete" {
		return "", ErrConflict
	}
	old, _, err := w.inspect(p)
	if err == nil {
		if string(old) == string(raw) {
			return p, nil
		}
		return "", ErrConflict
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err = w.ensureSafeParentDir(p); err != nil {
		return "", err
	}
	return p, w.replace(Change{Path: p, After: raw}, newFileMode(), nil)
}
