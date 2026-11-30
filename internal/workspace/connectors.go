package workspace

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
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
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var connectorPaths = map[string]string{
	"claude":  ".claude/settings.local.json",
	"codex":   ".codex/hooks.json",
	"zed":     ".zed/settings.json",
	"vscode":  ".vscode/mcp.json",
	"cursor":  ".cursor/mcp.json",
	"gemini":  ".gemini/settings.json",
	"generic": "",
}
var supportedConnectors = []string{"claude", "codex", "zed", "vscode", "cursor", "gemini", "generic"}
var hookToken = regexp.MustCompile(`^[a-f0-9]{32}$`)

type mcpConnectorSpec struct {
	RootKey string
	Server  func(exe string) map[string]any
	Summary string
}

var mcpConnectorSpecs = map[string]mcpConnectorSpec{
	"zed": {
		RootKey: "context_servers",
		Server: func(exe string) map[string]any {
			return map[string]any{
				"command": exe,
				"args":    []any{"mcp", "serve"},
			}
		},
		Summary: "Installed in .zed/settings.json (MCP context server enabled for all Zed models).",
	},
	"vscode": {
		RootKey: "servers",
		Server: func(exe string) map[string]any {
			return map[string]any{
				"type":    "stdio",
				"command": exe,
				"args":    []any{"mcp", "serve"},
			}
		},
		Summary: "Installed in .vscode/mcp.json (MCP server enabled for VS Code and Copilot).",
	},
	"cursor": {
		RootKey: "mcpServers",
		Server: func(exe string) map[string]any {
			return map[string]any{
				"command": exe,
				"args":    []any{"mcp", "serve"},
			}
		},
		Summary: "Installed in .cursor/mcp.json (MCP server enabled for Cursor).",
	},
	"gemini": {
		RootKey: "mcpServers",
		Server: func(exe string) map[string]any {
			return map[string]any{
				"command": exe,
				"args":    []any{"mcp", "serve"},
			}
		},
		Summary: "Installed in .gemini/settings.json (MCP server enabled for Gemini CLI).",
	},
}

// ConnectorSettingsPath returns the workspace-relative host settings path for a
// connector, or an empty string for standalone connectors such as generic.
func ConnectorSettingsPath(agent string) string {
	return connectorPaths[agent]
}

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

func quoteHookCommand(exe, agent, token string) string {
	quoted := `'` + strings.ReplaceAll(exe, `'`, `'"'"'`) + `'`
	if runtime.GOOS == "windows" {
		quoted = `"` + exe + `"`
	}
	return quoted + " hook " + agent + " " + token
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
			handler["command"] = quoteHookCommand(r.Executable, agent, r.Token)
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

// ConfigureConnector merges only the registration's exact event groups or MCP
// server entry (for zed, vscode, cursor), or manages a standalone token (for generic).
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

	if agent == "generic" {
		if !enable {
			return w.writeRegistration(agent, registration{}, rs)
		}
		if fresh {
			return w.writeRegistration(agent, r, rs)
		}
		return nil
	}

	if spec, isMCP := mcpConnectorSpecs[agent]; isMCP {
		obj, s, err := w.settings(agent)
		if err != nil {
			return err
		}
		servers := map[string]any{}
		if v, exists := obj[spec.RootKey]; exists {
			servers, ok = v.(map[string]any)
			if !ok {
				return ErrInvalid
			}
		}
		expected := spec.Server(r.Executable)
		changed := false
		if existing, exists := servers["wefto"]; exists {
			if !reflect.DeepEqual(existing, expected) {
				return fmt.Errorf("%w: %s %s.wefto entry was edited", ErrConflict, agent, spec.RootKey)
			}
			if !enable {
				delete(servers, "wefto")
				changed = true
			}
		} else if enable {
			servers["wefto"] = expected
			changed = true
		}
		if changed {
			if len(servers) > 0 {
				obj[spec.RootKey] = servers
			} else {
				delete(obj, spec.RootKey)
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
		if enable {
			if err := w.enableConfigIntegrationLocked("mcp", manifestStamp); err != nil {
				return err
			}
			if fresh {
				return w.writeRegistration(agent, r, rs)
			}
			return nil
		}
		return w.writeRegistration(agent, registration{}, rs)
	}

	obj, s, err := w.settings(agent)
	if err != nil {
		return err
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

func (w *Workspace) enableConfigIntegrationLocked(id string, manifestStamp Stamp) error {
	raw, stamp, err := w.inspect(ConfigPath)
	if err != nil {
		return err
	}
	cfg, err := parseConfig(raw, true)
	if err != nil {
		return err
	}
	if slices.Contains(cfg.Integrations, id) {
		return nil
	}
	cfg.Integrations = append(cfg.Integrations, id)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	yamlOut := map[string]any{
		"schema_version":       cfg.Version,
		"context_budget_bytes": cfg.BudgetBytes,
		"stack_overrides":      cfg.Overrides,
		"checks":               cfg.Checks,
		"integrations":         cfg.Integrations,
	}
	if err := enc.Encode(yamlOut); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	next := buf.Bytes()
	if _, err := parseConfig(next, true); err != nil {
		return err
	}
	return w.replace(Change{Path: ConfigPath, Before: stamp, After: next}, newFileMode(), w.manifestGuard(manifestStamp))
}

// ConnectorHookCommand returns the shell-quoted hook command for a registered
// hook-based connector (claude, codex, or generic).
func (w *Workspace) ConnectorHookCommand(agent string) (string, error) {
	if _, ok := connectorPaths[agent]; !ok {
		return "", ErrArgument
	}
	if _, isMCP := mcpConnectorSpecs[agent]; isMCP {
		return "", ErrArgument
	}
	r, _, err := w.registration(agent)
	if err != nil {
		return "", err
	}
	if r.Token == "" {
		return "", ErrNotFound
	}
	return quoteHookCommand(r.Executable, agent, r.Token), nil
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
	r, s, err := w.authenticateHook(agent, token)
	if err != nil {
		return err
	}
	if r.Observed || !observedStartup {
		return nil
	}
	r.Observed = true
	return w.writeRegistration(agent, r, s)
}

// authenticateHook is called under the workspace write lock.
func (w *Workspace) authenticateHook(agent, token string) (registration, Stamp, error) {
	r, stamp, err := w.registration(agent)
	if err != nil {
		return r, stamp, err
	}
	directory, err := w.DirectoryID()
	if err != nil {
		return r, stamp, err
	}
	if !hookToken.MatchString(token) || r.Token != token || r.Directory != directory {
		return r, stamp, ErrConflict
	}
	return r, stamp, nil
}

const maxReminderSessions = 64

// ClaimTaskReminder remembers a bounded set of recent sessions without storing
// host session IDs or changing canonical task state.
func (w *Workspace) ClaimTaskReminder(agent, token, session string) (bool, error) {
	if agent != "claude" && agent != "codex" && agent != "generic" {
		return false, ErrArgument
	}
	unlock, err := w.beginWrite()
	if err != nil {
		return false, err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return false, err
	}
	if _, _, err := w.authenticateHook(agent, token); err != nil {
		return false, err
	}
	key := sha256.Sum256([]byte(token + session))
	digest := hex.EncodeToString(key[:])
	path := ".wefto/connectors/" + agent + "-task-reminders.txt"
	raw, stamp, err := w.inspect(path)
	var seen []string
	switch {
	case err == nil:
		if len(raw) > maxReminderSessions*65 {
			return false, ErrInvalid
		}
		seen = strings.Fields(string(raw))
		if len(seen) > maxReminderSessions || slices.ContainsFunc(seen, func(s string) bool { return !shaPattern.MatchString(s) }) {
			return false, ErrInvalid
		}
		if slices.Contains(seen, digest) {
			return false, nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	}
	// Recheck under the write lock in case another session opened a task.
	state, _, err := w.readStateLocked()
	if err != nil {
		return false, err
	}
	if active := findActiveTask(&state); active != nil && active.Status != "complete" {
		return false, nil
	}
	seen = append(seen, digest)
	seen = seen[max(0, len(seen)-maxReminderSessions):]
	err = w.replace(Change{Path: path, Before: stamp, After: []byte(strings.Join(seen, "\n") + "\n")}, newFileMode(), nil)
	return err == nil, err
}

func (w *Workspace) ConnectorRegistered(agent string) bool {
	if _, ok := connectorPaths[agent]; !ok {
		return false
	}
	r, _, err := w.registration(agent)
	return err == nil && r.Token != ""
}

// RegisteredConnectors returns all currently registered connectors in deterministic order.
func (w *Workspace) RegisteredConnectors() []string {
	var out []string
	for _, agent := range supportedConnectors {
		if w.ConnectorRegistered(agent) {
			out = append(out, agent)
		}
	}
	return out
}

func (w *Workspace) connectorDiagnostics() []DoctorFinding {
	var findings []DoctorFinding
	var cfg Config
	cfgLoaded := false
	if rawCfg, err := w.ReadFile(ConfigPath); err == nil {
		if parsed, err := ParseConfig(rawCfg); err == nil {
			cfg = parsed
			cfgLoaded = true
		}
	}
	for _, agent := range supportedConnectors {
		r, _, err := w.registration(agent)
		if err == nil && r.Token == "" {
			continue
		}
		msg := "Installed. Waiting for a trusted session to start."
		severity := "info"
		var configErr error
		if spec, isMCP := mcpConnectorSpecs[agent]; isMCP {
			msg = spec.Summary
			obj, _, sErr := w.settings(agent)
			configErr = sErr
			if configErr == nil {
				servers, _ := obj[spec.RootKey].(map[string]any)
				if !reflect.DeepEqual(servers["wefto"], spec.Server(r.Executable)) {
					configErr = ErrConflict
				}
			}
			if configErr == nil && (!cfgLoaded || !slices.Contains(cfg.Integrations, "mcp")) {
				configErr = ErrConflict
			}
		} else if agent == "generic" {
			if r.Observed {
				msg = "A session startup has delivered a handoff."
			}
		} else {
			if r.Observed {
				msg = "A session startup has delivered a handoff."
			}
			obj, _, sErr := w.settings(agent)
			configErr = sErr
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
