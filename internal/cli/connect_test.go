package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rddnv/wefto/internal/workspace"
)

type connectorProject struct {
	root string
	t    *testing.T
}

func (p connectorProject) run(want int, input string, args ...string) string {
	p.t.Helper()
	var out, diag bytes.Buffer
	code := RunWithInput(append([]string{"--workspace", p.root}, args...), strings.NewReader(input), &out, &diag, "test")
	if code != want {
		p.t.Fatalf("%v: exit %d, want %d: %s %s", args, code, want, out.String(), diag.String())
	}
	return out.String()
}
func (p connectorProject) read(path string) []byte {
	p.t.Helper()
	b, err := os.ReadFile(filepath.Join(p.root, path))
	if err != nil {
		p.t.Fatal(err)
	}
	return b
}
func (p connectorProject) write(path, text string) {
	p.t.Helper()
	path = filepath.Join(p.root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		p.t.Fatal(err)
	}
}
func (p connectorProject) event(agent, event, tool string, want int) string {
	p.t.Helper()
	var r struct{ Token string }
	if err := json.Unmarshal(p.read(".wefto/connectors/"+agent+".json"), &r); err != nil {
		p.t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]string{"cwd": p.root, "session_id": "replay-session", "hook_event_name": event, "tool_name": tool, "last_assistant_message": "private transcript sentinel", "tool_response": "private result sentinel"})
	return p.run(want, string(data), "hook", agent, r.Token)
}
func (p connectorProject) summary(agent string) string {
	p.t.Helper()
	var out struct {
		Hook struct {
			Event string `json:"hookEventName"`
			Text  string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	data := p.event(agent, "SessionStart", "", 0)
	if err := json.Unmarshal([]byte(data), &out); err != nil || out.Hook.Event != "SessionStart" {
		p.t.Fatalf("host response %q: %v", data, err)
	}
	return out.Hook.Text
}
func (p connectorProject) state() workspace.State {
	p.t.Helper()
	s, err := workspace.ParseState(p.read(workspace.StatePath))
	if err != nil {
		p.t.Fatal(err)
	}
	return s
}

func TestConnectedHandoffReplay(t *testing.T) {
	for _, first := range []string{"codex", "claude"} {
		t.Run(first, func(t *testing.T) {
			p := connectorProject{t.TempDir(), t}
			second, tool := "claude", "apply_patch"
			if first == "claude" {
				second, tool = "codex", "Edit"
			}
			p.run(0, "", "init")
			for _, host := range []string{first, second} {
				p.run(0, "", "connect", host)
			}
			if !strings.Contains(p.summary(first), "No open task") {
				t.Fatal("empty project has spurious task")
			}
			before := p.state().Revision
			p.event(first, "Stop", "", 0)
			if p.state().Revision != before {
				t.Fatal("question created task or checkpoint")
			}
			p.run(0, "", "task", "start", "--id", "recent", "--objective", "Remember recent files", "--criteria", "List survives a restart", "--ref", "README.md")
			if !strings.Contains(p.summary(first), "No concrete next action") {
				t.Fatal("invented a next action")
			}
			p.write("README.md", "unfinished edit\n")
			p.event(first, "PostToolUse", tool, 0)
			s := p.state()
			if s.Checkpoint == nil || s.Checkpoint.TaskID != "recent" {
				t.Fatal("first edit lacked checkpoint")
			}
			p.event(first, "PostToolUse", tool, 0)
			p.event(first, "Stop", "", 0)
			if p.state().Revision != s.Revision {
				t.Fatal("duplicate snapshot changed state")
			}
			p.run(0, "", "checkpoint", "--next", "Exercise restart case")
			p.write("README.md", "interrupted before checkpoint\n")
			context := p.summary(second)
			for _, want := range []string{"Remember recent files", "Exercise restart case", "README.md", "Since last save: changed", ".wefto/tasks/recent.md", "Check freshness: absent"} {
				if !strings.Contains(context, want) {
					t.Errorf("missing %q in %s", want, context)
				}
			}
			for _, private := range []string{"interrupted before checkpoint", "private transcript sentinel", "private result sentinel"} {
				if strings.Contains(context, private) || bytes.Contains(p.read(workspace.StatePath), []byte(private)) {
					t.Fatal("disclosed " + private)
				}
			}
			p.event(second, "Stop", "", 0)
			if !strings.Contains(p.summary(first), "Since last save: unchanged") {
				t.Fatal("stop did not flush inventory")
			}
			cfg := string(p.read(workspace.ConfigPath))
			var c workspace.Config
			c, _ = workspace.ParseConfig([]byte(cfg))
			p.write(workspace.ConfigPath, strings.Replace(cfg, "context_budget_bytes: "+fmt.Sprint(c.BudgetBytes), "context_budget_bytes: 19", 1))
			if summary := p.summary(first); len(summary) > 19 || !utf8.ValidString(summary) {
				t.Fatalf("out of budget: %q", summary)
			}
		})
	}
}

func TestConnectorPreservation(t *testing.T) {
	p := connectorProject{t.TempDir(), t}
	p.run(0, "", "init")
	path := ".codex/hooks.json"
	p.write(path, `{"custom":9007199254740993,"hooks":{"Stop":[{"matcher":"custom","hooks":[]}]}}`)
	p.run(0, "", "connect", "codex")
	original := string(p.read(path))
	p.run(0, "", "connect", "codex")
	if string(p.read(path)) != original {
		t.Fatal("registration changed on retry")
	}
	modified := strings.Replace(original, `"timeout": 15`, `"timeout": 19`, 1)
	p.write(path, modified)
	p.run(4, "", "disconnect", "codex")
	if string(p.read(path)) != modified {
		t.Fatal("changed user's edited hook")
	}
	p.write(path, original)
	p.run(0, "", "disconnect", "codex")
	p.run(0, "", "disconnect", "codex")
	got := string(p.read(path))
	if !strings.Contains(got, "9007199254740993") || !strings.Contains(got, `"matcher": "custom"`) || strings.Contains(got, " hook codex ") {
		t.Fatal(got)
	}
	p.event("codex", "Stop", "", 1)
	p.write(path, `{"hooks":{},"hooks":{}}`)
	p.run(3, "", "connect", "codex")
	if string(p.read(path)) != `{"hooks":{},"hooks":{}}` {
		t.Fatal("overwrote malformed config")
	}
	p.run(2, "", "task", "start", "--id", "bad", "--objective", "sample", "--criteria", "x", "--acceptance", "README.md")
}

func TestConnectorFailureCasesAndDoctor(t *testing.T) {
	p := connectorProject{t.TempDir(), t}
	p.run(0, "", "init")
	p.run(0, "", "connect", "claude")

	// Before SessionStart, doctor reports waiting for trusted session.
	docBefore := p.run(0, "", "--json", "doctor")
	if !strings.Contains(docBefore, "Waiting for a trusted session to start.") {
		t.Fatalf("unexpected pre-startup doctor: %s", docBefore)
	}

	// Non-edit PostToolUse tools are no-ops.
	p.run(0, "", "task", "start", "--id", "fail-cases", "--objective", "Verify failure modes", "--criteria", "All failure paths fail closed")
	revBefore := p.state().Revision
	p.event("claude", "PostToolUse", "Read", 0)
	p.event("claude", "PostToolUse", "Bash", 0)
	if p.state().Revision != revBefore {
		t.Fatal("non-edit tool call unexpectedly wrote state")
	}

	// Valid SessionStart marks Observed=true and transitions doctor finding.
	_ = p.summary("claude")
	docAfter := p.run(0, "", "--json", "doctor")
	if !strings.Contains(docAfter, "A session startup has delivered a handoff.") {
		t.Fatalf("unexpected post-startup doctor: %s", docAfter)
	}

	// Wrong token fails closed with exit 1.
	badEv, _ := json.Marshal(map[string]string{"cwd": p.root, "session_id": "s1", "hook_event_name": "SessionStart"})
	p.run(1, string(badEv), "hook", "claude", "00000000000000000000000000000000")

	// Malformed JSON, relative cwd, missing session_id, and oversized stdin fail with exit 1.
	var reg struct {
		Token      string `json:"token"`
		Executable string `json:"executable"`
		Directory  string `json:"directory"`
		Observed   bool   `json:"observed"`
	}
	if err := json.Unmarshal(p.read(".wefto/connectors/claude.json"), &reg); err != nil {
		t.Fatal(err)
	}
	p.run(1, "{not json", "hook", "claude", reg.Token)
	p.run(1, `{"cwd":"relative/path","session_id":"s1","hook_event_name":"SessionStart"}`, "hook", "claude", reg.Token)
	p.run(1, `{"cwd":"`+filepath.ToSlash(p.root)+`","session_id":"","hook_event_name":"SessionStart"}`, "hook", "claude", reg.Token)
	oversized := `{"cwd":"` + filepath.ToSlash(p.root) + `","session_id":"s1","hook_event_name":"SessionStart","pad":"` + strings.Repeat("a", (4<<20)+16) + `"}`
	p.run(1, oversized, "hook", "claude", reg.Token)

	// Hook fired outside any Wefto workspace exits 0 silently.
	outside := t.TempDir()
	outsideEv, _ := json.Marshal(map[string]string{"cwd": outside, "session_id": "s1", "hook_event_name": "SessionStart"})
	if out := p.run(0, string(outsideEv), "hook", "claude", reg.Token); out != "" {
		t.Fatalf("outside workspace hook emitted output: %q", out)
	}

	// Secret text in --criteria is rejected with exit 2 and creates no file.
	sec := connectorProject{t.TempDir(), t}
	sec.run(0, "", "init")
	sec.run(2, "", "task", "start", "--id", "sec-task", "--objective", "Obj", "--criteria", "API_KEY=SYNTHETIC_CRITERIA_SECRET_1")
	if _, err := os.Stat(filepath.Join(sec.root, ".wefto", "tasks", "sec-task.md")); !os.IsNotExist(err) {
		t.Fatal("secret criteria file should not have been created")
	}

	// Copied workspace (different DirectoryID) fails closed on hook and warns in doctor.
	copied := connectorProject{t.TempDir(), t}
	copyTree(t, p.root, copied.root)
	copied.event("claude", "SessionStart", "", 1)
	copiedDoc := copied.run(0, "", "--json", "doctor")
	if !strings.Contains(copiedDoc, "Incomplete or edited connector configuration.") {
		t.Fatalf("copied workspace doctor did not warn: %s", copiedDoc)
	}

	// Missing executable in registration warns in doctor.
	missingReg := reg
	missingReg.Executable = filepath.Join(t.TempDir(), "missing-wefto-bin")
	rawMissing, _ := json.Marshal(missingReg)
	p.write(".wefto/connectors/claude.json", string(rawMissing))
	// Update settings hook command to match missingReg so only executable existence triggers the warning.
	rawSettings := strings.ReplaceAll(string(p.read(".claude/settings.local.json")), reg.Executable, missingReg.Executable)
	p.write(".claude/settings.local.json", rawSettings)
	docMissingExe := p.run(0, "", "--json", "doctor")
	if !strings.Contains(docMissingExe, "missing Wefto executable") {
		t.Fatalf("missing executable not warned by doctor: %s", docMissingExe)
	}

	// Symlinked .claude parent refuses connect with exit 4 and leaves no dangling registration.
	if runtime.GOOS != "windows" {
		sym := connectorProject{t.TempDir(), t}
		sym.run(0, "", "init")
		if err := os.Symlink(t.TempDir(), filepath.Join(sym.root, ".claude")); err != nil {
			t.Fatal(err)
		}
		sym.run(4, "", "connect", "claude")
		if _, err := os.Stat(filepath.Join(sym.root, ".wefto", "connectors", "claude.json")); !os.IsNotExist(err) {
			t.Fatal("failed connect on symlinked .claude left a dangling registration")
		}
	}
}

func testConnectedHandoffExecutableCLI(t *testing.T, bin string) {
	// Place compiled executable in a directory with spaces to verify quoting on every platform.
	spacedDir := filepath.Join(t.TempDir(), "wefto spaced bin")
	if err := os.MkdirAll(spacedDir, 0700); err != nil {
		t.Fatal(err)
	}
	spacedBin := filepath.Join(spacedDir, filepath.Base(bin))
	copyFile(t, bin, spacedBin, 0700)

	execBin := func(dir, stdinData string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(spacedBin, args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(stdinData)
		var out, errBuf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errBuf
		err := cmd.Run()
		if err == nil {
			return out.String(), errBuf.String(), 0
		}
		var ee *exec.ExitError
		if !errorsAs(err, &ee) {
			t.Fatal(err)
		}
		return out.String(), errBuf.String(), ee.ExitCode()
	}

	root := t.TempDir()
	if _, _, exit := execBin(root, "", "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}
	for _, agent := range []string{"claude", "codex"} {
		stdout, stderr, exit := execBin(root, "", "--json", "connect", agent)
		if exit != 0 || stderr != "" || !strings.Contains(stdout, `"installed":true`) {
			t.Fatalf("connect %s: exit=%d stdout=%q stderr=%q", agent, exit, stdout, stderr)
		}
	}

	// Start task with inline --criteria and edit a tracked reference file.
	if _, _, exit := execBin(root, "", "--json", "task", "start",
		"--id", "fresh-handoff",
		"--objective", "Verify real subprocess handoff across Claude and Codex",
		"--criteria", "Both subprocess hooks preserve progress without leaking transcripts",
		"--ref", "README.md"); exit != 0 {
		t.Fatalf("task start --criteria exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("fresh subprocess edit\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Parse the actual generated .claude/settings.local.json and execute its PostToolUse + Stop commands as real processes!
	var claudeCfg struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	claudeBytes, err := os.ReadFile(filepath.Join(root, ".claude", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(claudeBytes, &claudeCfg); err != nil {
		t.Fatal(err)
	}
	runClaudeHook := func(event, tool string) string {
		t.Helper()
		h := claudeCfg.Hooks[event][0].Hooks[0]
		payload, _ := json.Marshal(map[string]string{"cwd": root, "session_id": "claude-sub-1", "hook_event_name": event, "tool_name": tool})
		cmd := exec.Command(h.Command, h.Args...)
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(payload)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("claude hook %s failed: %v\n%s", event, err, out)
		}
		return string(out)
	}
	runClaudeHook("PostToolUse", "Edit")
	runClaudeHook("Stop", "")

	// Execute the actual generated .codex/hooks.json SessionStart command in a fresh process (Unix sh -c).
	if runtime.GOOS != "windows" {
		var codexCfg struct {
			Hooks map[string][]struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"hooks"`
		}
		codexBytes, err := os.ReadFile(filepath.Join(root, ".codex", "hooks.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(codexBytes, &codexCfg); err != nil {
			t.Fatal(err)
		}
		codexStartCmd := codexCfg.Hooks["SessionStart"][0].Hooks[0].Command
		payload, _ := json.Marshal(map[string]string{"cwd": root, "session_id": "codex-sub-2", "hook_event_name": "SessionStart"})
		cmd := exec.Command("sh", "-c", codexStartCmd)
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(payload)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("codex SessionStart shell command failed: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "Verify real subprocess handoff across Claude and Codex") || !strings.Contains(string(out), ".wefto/tasks/fresh-handoff.md") {
			t.Fatalf("codex fresh-session handoff missing expected context:\n%s", out)
		}
	}

	// Clean disconnect via JSON CLI.
	for _, agent := range []string{"claude", "codex"} {
		stdout, stderr, exit := execBin(root, "", "--json", "disconnect", agent)
		if exit != 0 || stderr != "" || !strings.Contains(stdout, `"installed":false`) {
			t.Fatalf("disconnect %s: exit=%d stdout=%q stderr=%q", agent, exit, stdout, stderr)
		}
	}
}

func TestZedGenericAndAutoConnectors(t *testing.T) {
	// 1. Zed connector: merges .zed/settings.json preserving existing keys, enables mcp in config.yaml,
	//    validates via doctor, refuses edited wefto entry on disconnect, and disconnects cleanly.
	p := connectorProject{t.TempDir(), t}
	p.run(0, "", "init")
	p.write(".zed/settings.json", `{"theme":"One Dark","context_servers":{"other":{"command":"echo"}}}`)
	zedOut := p.run(0, "", "--json", "connect", "zed")
	if !strings.Contains(zedOut, `"agent":"zed"`) || !strings.Contains(zedOut, `"mcp_enabled":true`) {
		t.Fatalf("connect zed json: %s", zedOut)
	}
	settingsAfter := string(p.read(".zed/settings.json"))
	if !strings.Contains(settingsAfter, `"theme": "One Dark"`) || !strings.Contains(settingsAfter, `"other"`) || !strings.Contains(settingsAfter, `"mcp"`) || !strings.Contains(settingsAfter, `"serve"`) {
		t.Fatalf("zed settings missing merged fields:\n%s", settingsAfter)
	}
	cfgAfter := string(p.read(workspace.ConfigPath))
	if !strings.Contains(cfgAfter, "mcp") {
		t.Fatalf("connect zed did not enable mcp in config.yaml:\n%s", cfgAfter)
	}
	docZed := p.run(0, "", "--json", "doctor")
	if !strings.Contains(docZed, `"id":"connector-zed"`) || !strings.Contains(docZed, `"severity":"info"`) {
		t.Fatalf("doctor zed healthy check failed: %s", docZed)
	}
	// Editing context_servers.wefto -> disconnect refuses with exit 4 and preserves user edit.
	editedZed := strings.Replace(settingsAfter, `"serve"`, `"custom"`, 1)
	p.write(".zed/settings.json", editedZed)
	p.run(4, "", "disconnect", "zed")
	if string(p.read(".zed/settings.json")) != editedZed {
		t.Fatal("disconnect zed overwrote user-edited entry")
	}
	p.write(".zed/settings.json", settingsAfter)
	p.run(0, "", "disconnect", "zed")
	afterDisconnect := string(p.read(".zed/settings.json"))
	if !strings.Contains(afterDisconnect, `"theme": "One Dark"`) || !strings.Contains(afterDisconnect, `"other"`) || strings.Contains(afterDisconnect, `"wefto"`) {
		t.Fatalf("disconnect zed did not cleanly remove only wefto:\n%s", afterDisconnect)
	}

	// 2. Generic connector: issues token + hook_command, accepts custom edit tools, ignores read-only tools,
	//    delivers SessionStart handoff, and revokes token on disconnect.
	genOut := p.run(0, "", "--json", "connect", "generic")
	if !strings.Contains(genOut, `"agent":"generic"`) || !strings.Contains(genOut, `"hook_command"`) || !strings.Contains(genOut, " hook generic ") {
		t.Fatalf("connect generic json: %s", genOut)
	}
	p.run(0, "", "task", "start", "--id", "gen-task", "--objective", "Universal hook test", "--criteria", "Generic hooks work for any tool", "--ref", "README.md")
	revStart := p.state().Revision
	// Read-only tool is ignored.
	p.event("generic", "PostToolUse", "read_file", 0)
	if p.state().Revision != revStart {
		t.Fatal("generic hook unexpectedly checkpointed on read_file")
	}
	// Custom edit tool triggers AutoCheckpoint.
	p.write("README.md", "edited via custom agent\n")
	p.event("generic", "PostToolUse", "write_file", 0)
	if p.state().Revision == revStart {
		t.Fatal("generic hook did not checkpoint on custom write_file tool")
	}
	summary := p.summary("generic")
	if !strings.Contains(summary, "Universal hook test") {
		t.Fatalf("generic SessionStart summary missing objective: %s", summary)
	}
	p.run(0, "", "disconnect", "generic")
	p.event("generic", "Stop", "", 1)

	// 3. Auto connector: detects .zed and .codex in workspace and connects both idempotently.
	autoProj := connectorProject{t.TempDir(), t}
	autoProj.run(0, "", "init")
	autoProj.write(".zed/settings.json", `{}`)
	autoProj.write(".codex/hooks.json", `{}`)
	autoOut := autoProj.run(0, "", "--json", "connect", "auto")
	if !strings.Contains(autoOut, `"mode":"auto"`) || !strings.Contains(autoOut, `"zed"`) || !strings.Contains(autoOut, `"codex"`) {
		t.Fatalf("connect auto output mismatch: %s", autoOut)
	}
	// Idempotent rerun succeeds with exit 0.
	autoProj.run(0, "", "--json", "connect", "auto")
}

func errorsAs(err error, target **exec.ExitError) bool {
	if ee, ok := err.(*exec.ExitError); ok {
		*target = ee
		return true
	}
	return false
}

func copyFile(t *testing.T, src, dst string, mode os.FileMode) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		copyFile(t, p, target, 0600)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
