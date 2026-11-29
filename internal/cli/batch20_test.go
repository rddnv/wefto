package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rddnv/wefto/internal/eval"
	"github.com/rddnv/wefto/internal/release"
	"github.com/rddnv/wefto/internal/workspace"
)

func testReviewEvalReleaseCLI(t *testing.T, bin string) {
	execCmd := func(dir string, args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err == nil {
			return stdout.String(), stderr.String(), 0
		}
		var failure *exec.ExitError
		if !errors.As(err, &failure) {
			t.Fatal(err)
		}
		return stdout.String(), stderr.String(), failure.ExitCode()
	}

	// 1. Review record & list integrated with policy evaluate and resume.
	root := t.TempDir()
	if _, _, exit := execCmd(root, "--json", "init"); exit != 0 {
		t.Fatalf("init exit=%d", exit)
	}
	if err := os.WriteFile(filepath.Join(root, "spec.md"), []byte("# Spec\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "task", "start", "--id", "t-b20", "--objective", "Review CLI", "--acceptance", "spec.md"); exit != 0 {
		t.Fatalf("task start exit=%d", exit)
	}

	stdout, stderr, exit := execCmd(root, "--json", "review", "record",
		"--id", "rev-cli-1",
		"--reviewer", "alice-owner",
		"--criteria", "spec.md",
		"--snapshot", "HEAD-abc",
		"--decision", "approved",
		"--evidence", "unit-tests",
		"--finding", "info:f1:Looks good",
		"--limitation", "Local verification only")
	if exit != 0 || stderr != "" {
		t.Fatalf("review record: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var recResp struct {
		Command string
		OK      bool
		Data    struct {
			Review workspace.ReviewRecord `json:"review"`
			Path   string                 `json:"path"`
		}
	}
	if err := json.Unmarshal([]byte(stdout), &recResp); err != nil || !recResp.OK || recResp.Command != "review record" ||
		recResp.Data.Review.ID != "rev-cli-1" || recResp.Data.Review.Decision != "approved" {
		t.Fatalf("review record json: %s %v", stdout, err)
	}

	// Duplicate review ID -> exit 4; invalid decision -> exit 2.
	if _, _, exit := execCmd(root, "--json", "review", "record", "--id", "rev-cli-1", "--reviewer", "bob", "--criteria", "spec.md", "--snapshot", "s", "--decision", "noted", "--evidence", "e1"); exit != 4 {
		t.Fatalf("duplicate review ID exit=%d, want 4", exit)
	}
	if _, _, exit := execCmd(root, "--json", "review", "record", "--id", "rev-cli-2", "--reviewer", "bob", "--criteria", "spec.md", "--snapshot", "s", "--decision", "bad", "--evidence", "e1"); exit != 2 {
		t.Fatalf("invalid decision exit=%d, want 2", exit)
	}

	// Review list (JSON & text), policy evaluate surfacing, and resume surfacing.
	stdout, stderr, exit = execCmd(root, "--json", "review", "list", "--task", "t-b20")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"rev-cli-1"`) {
		t.Fatalf("review list: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	plainOut, plainErr, exit := execCmd(root, "policy", "evaluate")
	if exit != 0 || plainErr != "" || !strings.Contains(plainOut, "Recorded review rev-cli-1 [approved] by alice-owner") {
		t.Fatalf("policy evaluate text missing review: exit=%d stdout=%q stderr=%q", exit, plainOut, plainErr)
	}
	stdout, stderr, exit = execCmd(root, "--json", "resume")
	if exit != 0 || stderr != "" || !strings.Contains(stdout, "rev-cli-1=approved (alice-owner)") {
		t.Fatalf("resume missing review: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	// 2. Eval aggregate via CLI (determinism, disagreements, malformed JSON rejection).
	trialsPath := filepath.Join(root, "trials.json")
	trialsJSON := `[
  {"id":"b1","fixture_version":"v1","condition":"baseline","model":"m","budget_bytes":4096,"software_outcome":"passed","agent_score":0.6,"reviewer_scores":{"r1":0.5,"r2":0.8}},
  {"id":"w1","fixture_version":"v1","condition":"wefto","model":"m","budget_bytes":4096,"software_outcome":"passed","agent_score":0.9}
]`
	if err := os.WriteFile(trialsPath, []byte(trialsJSON), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(root, "--json", "eval", "aggregate", "--input", trialsPath, "--threshold", "0.2")
	if exit != 0 || stderr != "" {
		t.Fatalf("eval aggregate: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var evalResp struct {
		Command string
		OK      bool
		Data    eval.AggregateReport
	}
	if err := json.Unmarshal([]byte(stdout), &evalResp); err != nil || !evalResp.OK || evalResp.Command != "eval aggregate" ||
		evalResp.Data.TotalTrials != 2 || len(evalResp.Data.Disagreements) != 1 || evalResp.Data.Disagreements[0].TrialID != "b1" {
		t.Fatalf("eval aggregate json: %s %v", stdout, err)
	}
	// Text mode and duplicate-key malformed JSON rejection (exit 2).
	plainOut, plainErr, exit = execCmd(root, "eval", "aggregate", "--input", trialsPath)
	if exit != 0 || plainErr != "" || !strings.Contains(plainOut, "Total trials: 2") || !strings.Contains(plainOut, "Disagreements: 1") {
		t.Fatalf("eval aggregate text: exit=%d stdout=%q stderr=%q", exit, plainOut, plainErr)
	}
	badTrials := filepath.Join(root, "bad.json")
	if err := os.WriteFile(badTrials, []byte(`[{"id":"a","id":"b"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, exit := execCmd(root, "--json", "eval", "aggregate", "--input", badTrials); exit != 2 {
		t.Fatalf("duplicate key trials exit=%d, want 2", exit)
	}

	// 3. Release build & verify end-to-end through the compiled binary (host target + tamper rejection).
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "dist")
	hostTarget := fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)
	stdout, stderr, exit = execCmd(repoRoot, "--workspace", repoRoot, "--json", "release", "build", "--version", "v0.1.0-cli-test", "--out", outDir, "--target", hostTarget)
	if exit != 0 || stderr != "" {
		t.Fatalf("release build: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
	var relResp struct {
		Command string
		OK      bool
		Data    release.ReleaseManifest
	}
	if err := json.Unmarshal([]byte(stdout), &relResp); err != nil || !relResp.OK || relResp.Command != "release build" ||
		len(relResp.Data.Artifacts) != 1 || relResp.Data.PublishAuthorized {
		t.Fatalf("release build json: %s %v", stdout, err)
	}

	stdout, stderr, exit = execCmd(repoRoot, "--json", "release", "verify", "--dir", outDir)
	if exit != 0 || stderr != "" || !strings.Contains(stdout, `"verified":true`) {
		t.Fatalf("release verify: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}

	empty := t.TempDir()
	for name, contents := range map[string]string{"release-manifest.json": "{}", "SHA256SUMS.txt": "unused  missing.zip\n"} {
		if err := os.WriteFile(filepath.Join(empty, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	stdout, _, exit = execCmd(repoRoot, "--json", "release", "verify", "--dir", empty)
	if exit == 0 || !strings.Contains(stdout, `"ok":false`) {
		t.Fatalf("empty manifest verified: %s", stdout)
	}

	// Tamper archive -> release verify must fail with exit 4 (conflict).
	archivePath := filepath.Join(outDir, relResp.Data.Artifacts[0].Archive)
	if err := os.WriteFile(archivePath, []byte("corrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, exit = execCmd(repoRoot, "--json", "release", "verify", "--dir", outDir)
	if exit != 4 || stderr != "" || !strings.Contains(stdout, `"code":"conflict"`) {
		t.Fatalf("tampered release verify: exit=%d stdout=%q stderr=%q", exit, stdout, stderr)
	}
}
