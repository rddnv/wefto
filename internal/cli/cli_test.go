package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the actual process, including main's exit code and stream wiring.
func TestExecutable(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "wefto")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/wefto")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	dir := filepath.Join(t.TempDir(), "project with spaces 世界")
	if err := os.MkdirAll(filepath.Join(dir, ".wefto"), 0700); err != nil {
		t.Fatal(err)
	}
	// Invalid configuration must remain unread by every foundation operation.
	config := filepath.Join(dir, ".wefto", "config.yaml")
	const sentinel = "invalid: [\nPRIVATE_SENTINEL"
	if err := os.WriteFile(config, []byte(sentinel), 0600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, command string
		args          []string
		exit          int
		json          bool
	}{
		{name: "bare", command: "help"},
		{name: "help", command: "help", args: []string{"--help"}},
		{name: "version", command: "version", args: []string{"--version"}},
		{name: "json help", command: "help", args: []string{"--json", "--help"}, json: true},
		{name: "json bare", command: "help", args: []string{"--json"}, json: true},
		{name: "json version", command: "version", args: []string{"--json", "--version"}, json: true},
		{name: "init help", command: "help", args: []string{"--json", "init", "--help"}, json: true},
		{name: "status help", command: "help", args: []string{"--json", "status", "--help"}, json: true},
		{name: "task help", command: "help", args: []string{"--json", "task", "--help"}, json: true},
		{name: "task start help", command: "help", args: []string{"--json", "task", "start", "--help"}, json: true},
		{name: "checkpoint help", command: "help", args: []string{"--json", "checkpoint", "--help"}, json: true},
		{name: "resume help", command: "help", args: []string{"--json", "resume", "--help"}, json: true},
		{name: "context help", command: "help", args: []string{"--json", "context", "--help"}, json: true},
		{name: "context export help", command: "help", args: []string{"--json", "context", "export", "--help"}, json: true},
		{name: "verify help", command: "help", args: []string{"--json", "verify", "--help"}, json: true},
		{name: "doctor help", command: "help", args: []string{"--json", "doctor", "--help"}, json: true},
		{name: "policy help", command: "help", args: []string{"--json", "policy", "--help"}, json: true},
		{name: "policy evaluate help", command: "help", args: []string{"--json", "policy", "evaluate", "--help"}, json: true},
		{name: "skill help", command: "help", args: []string{"--json", "skill", "--help"}, json: true},
		{name: "memory help", command: "help", args: []string{"--json", "memory", "--help"}, json: true},
		{name: "update help", command: "help", args: []string{"--json", "update", "--help"}, json: true},
		{name: "adapter help", command: "help", args: []string{"--json", "adapter", "--help"}, json: true},
		{name: "repeated dry run", command: "init", args: []string{"--json", "init", "--dry-run", "--dry-run"}, exit: 2, json: true},
		{name: "workspace", command: "version", args: []string{"--workspace", "missing path 世界", "--json", "--version"}, json: true},
		{name: "unknown", args: []string{"nonexistent"}, exit: 2},
		{name: "unknown help", args: []string{"nonexistent", "--help"}, exit: 2},
		{name: "json unknown", args: []string{"--json", "SECRET_ARGUMENT"}, exit: 2, json: true},
		{name: "flag", args: []string{"--unknown"}, exit: 2},
		{name: "empty operand", args: []string{""}, exit: 2},
		{name: "missing workspace", args: []string{"--workspace"}, exit: 2},
		{name: "blank workspace", args: []string{"--workspace", "  "}, exit: 2},
		{name: "workspace flag value", args: []string{"--workspace", "--version"}, exit: 2},
		{name: "repeated workspace", args: []string{"--workspace", "a", "--workspace", "b"}, exit: 2},
		{name: "repeated json", args: []string{"--json", "--json"}, exit: 2, json: true},
		{name: "repeated help", command: "help", args: []string{"--json", "--help", "--help"}, exit: 2, json: true},
		{name: "repeated version", command: "version", args: []string{"--json", "--version", "--version"}, exit: 2, json: true},
		{name: "exclusive", command: "help", args: []string{"--json", "--help", "--version"}, exit: 2, json: true},
		{name: "late global", command: "version", args: []string{"--json", "--version", "--workspace", "a"}, exit: 2, json: true},
		{name: "extra operand", command: "version", args: []string{"--json", "--version", "extra"}, exit: 2, json: true},
		{name: "equals rejected", args: []string{"--workspace=a"}, exit: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.Command(bin, tt.args...)
			cmd.Dir = dir
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			exit := 0
			if err != nil {
				var failure *exec.ExitError
				if !errors.As(err, &failure) {
					t.Fatal(err)
				}
				exit = failure.ExitCode()
			}
			if exit != tt.exit {
				t.Fatalf("exit %d, want %d; stderr %s", exit, tt.exit, &stderr)
			}
			if strings.Contains(stdout.String()+stderr.String(), "SECRET") {
				t.Fatal("sensitive argument or file content exposed")
			}
			if tt.json {
				var r result
				decoder := json.NewDecoder(&stdout)
				if err := decoder.Decode(&r); err != nil {
					t.Fatal(err)
				}
				var extra any
				if decoder.Decode(&extra) != io.EOF || stderr.Len() != 0 {
					t.Fatal("unexpected extra output")
				}
				if r.SchemaVersion != 1 || r.Command != tt.command || r.OK != (tt.exit == 0) {
					t.Fatalf("unexpected envelope: %+v", r)
				}
				if tt.exit != 0 {
					if r.Error == nil || r.Error.Code != "usage_error" || r.Data != nil {
						t.Fatalf("unexpected failure: %+v", r)
					}
				} else if r.Error != nil || (tt.command == "help" && r.Data["text"] != helpText && r.Data["text"] != initHelpText && r.Data["text"] != statusHelpText && r.Data["text"] != taskHelpText && r.Data["text"] != taskStartHelp && r.Data["text"] != checkpointHelpText && r.Data["text"] != resumeHelpText && r.Data["text"] != contextHelpText && r.Data["text"] != contextExportHelpText && r.Data["text"] != verifyHelpText && r.Data["text"] != doctorHelpText && r.Data["text"] != policyHelpText && r.Data["text"] != policyEvaluateHelpText && r.Data["text"] != skillHelpText && r.Data["text"] != memoryHelpText && r.Data["text"] != updateHelpText && r.Data["text"] != adapterHelpText) || (tt.command == "version" && r.Data["version"] != "dev") {
					t.Fatalf("unexpected success: %+v", r)
				}
			} else if tt.exit == 0 {
				want := helpText
				if tt.command == "version" {
					want = "wefto dev\n"
				}
				if stdout.String() != want || stderr.Len() != 0 {
					t.Fatal("unexpected success streams")
				}
			} else if stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatal("unexpected error streams")
			}
		})
	}
	content, err := os.ReadFile(config)
	if err != nil || string(content) != sentinel {
		t.Fatal("configuration changed")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("invocation created workspace files")
	}
	t.Run("init adoption preserves Git index", func(t *testing.T) {
		testInitAdoption(t, bin)
	})
	t.Run("init CLI contracts", func(t *testing.T) {
		testInitCLIContracts(t, bin)
	})
	t.Run("task and status CLI contracts", func(t *testing.T) {
		testTaskAndStatusCLI(t, bin)
	})
	t.Run("checkpoint and resume CLI contracts", func(t *testing.T) {
		testCheckpointAndResumeCLI(t, bin)
	})
	t.Run("context export CLI contracts", func(t *testing.T) {
		testContextExportCLI(t, bin)
	})
	t.Run("verify and doctor CLI contracts", func(t *testing.T) {
		testVerifyAndDoctorCLI(t, bin)
	})
	t.Run("policy CLI contracts", func(t *testing.T) {
		testPolicyCLI(t, bin)
	})
	t.Run("skills and memory consolidation CLI contracts", func(t *testing.T) {
		testSkillsAndMemoryConsolidationCLI(t, bin)
	})
	t.Run("update CLI contracts", func(t *testing.T) {
		testUpdateCLI(t, bin)
	})
	t.Run("compat CLI contracts", func(t *testing.T) {
		testCompatCLI(t, bin)
	})
	t.Run("review eval release CLI contracts", func(t *testing.T) {
		testReviewEvalReleaseCLI(t, bin)
	})
	t.Run("MCP and ACP stdio protocol CLI contracts", func(t *testing.T) {
		testProtocolStdioCLI(t, bin)
	})
	t.Run("parallel development CLI contracts", func(t *testing.T) {
		testParallelCLI(t, bin)
	})
	t.Run("connected agent handoff CLI contracts", func(t *testing.T) {
		testConnectedHandoffExecutableCLI(t, bin)
	})
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestOutputFailure(t *testing.T) {
	for _, args := range [][]string{nil, {"--json"}, {"--unknown"}} {
		if code := Run(args, brokenWriter{}, brokenWriter{}, "dev"); code != 1 {
			t.Fatalf("output failure exit %d", code)
		}
	}
}

func TestBuildVersion(t *testing.T) {
	var output bytes.Buffer
	if Run([]string{"--json", "--version"}, &output, io.Discard, "v0.1.0") != 0 || !strings.Contains(output.String(), `"version":"v0.1.0"`) {
		t.Fatal("build version was lost")
	}
}
