package release

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildReleaseMatrixChecksumsAndSmokeInstall(t *testing.T) {
	repoRoot, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	const ver = "v0.1.0-rc.1"

	manifest, err := BuildArtifacts(repoRoot, outDir, ver, SupportedTargets)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Artifacts) != len(SupportedTargets) || manifest.PublishAuthorized || !strings.HasPrefix(manifest.LicenseStatus, "Apache-2.0") {
		t.Fatalf("unexpected release manifest: %+v", manifest)
	}
	if err := VerifyChecksums(outDir, manifest); err != nil {
		t.Fatalf("checksum verification failed: %v", err)
	}

	// Find and extract the native host target archive into a clean install dir.
	var nativeArtifact *Artifact
	for i := range manifest.Artifacts {
		if manifest.Artifacts[i].OS == runtime.GOOS && manifest.Artifacts[i].Arch == runtime.GOARCH {
			nativeArtifact = &manifest.Artifacts[i]
			break
		}
	}
	if nativeArtifact == nil {
		t.Fatalf("native target %s/%s not in matrix", runtime.GOOS, runtime.GOARCH)
	}

	installDir := t.TempDir()
	installedBin := filepath.Join(installDir, nativeArtifact.Binary)
	archivePath := filepath.Join(outDir, nativeArtifact.Archive)
	if nativeArtifact.OS == "windows" {
		extractZipBinary(t, archivePath, installedBin)
	} else {
		extractTarGzBinary(t, archivePath, installedBin)
	}

	// T13: Smoke test embedded version and JSON envelope on extracted release binary.
	out, err := exec.Command(installedBin, "--version").CombinedOutput()
	if err != nil || string(out) != "wefto "+ver+"\n" {
		t.Fatalf("release --version: %q %v", out, err)
	}
	jsonOut, err := exec.Command(installedBin, "--json", "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(jsonOut), `"version":"`+ver+`"`) {
		t.Fatalf("release --json --version: %q %v", jsonOut, err)
	}

	// T12 & T09: Smoke test clean init + v0-to-v1 migration + clean uninstall preserving workspace.
	workDir := filepath.Join(t.TempDir(), "release smoke テスト")
	if err := os.MkdirAll(filepath.Join(workDir, ".wefto"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# Agents\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# Readme\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".wefto", "memory.md"), []byte("# Memory\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".wefto", "config.yaml"), []byte("schema_version: 0\ncontext_budget_bytes: 4096\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".wefto", "state.json"), []byte(`{"schema_version":0,"revision":1,"tasks":[]}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, ".wefto", "manifest.json"), []byte(`{"schema_version":0,"formats":{"config":0,"state":0,"memory":0},"files":{"AGENTS.md":{"ownership":"project"},"README.md":{"ownership":"project"},".wefto/config.yaml":{"ownership":"project"},".wefto/state.json":{"ownership":"project"},".wefto/memory.md":{"ownership":"project"},".wefto/manifest.json":{"ownership":"project"}}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(installedBin, "--workspace", workDir, "--json", "update", "--apply")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), `"applied":true`) {
		t.Fatalf("release binary v0 migration failed: %v\n%s", err, out)
	}
	cmd = exec.Command(installedBin, "--workspace", workDir, "--json", "doctor")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), `"ok":true`) {
		t.Fatalf("release binary post-migration doctor failed: %v\n%s", err, out)
	}

	// Clean uninstall: remove installed binary and verify user workspace stays intact.
	if err := os.Remove(installedBin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(workDir, ".wefto", "state.json")); err != nil {
		t.Fatalf("uninstall affected workspace state: %v", err)
	}

	// Corrupt download detection: flip a byte in an archive -> VerifyChecksums rejects it.
	raw, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(raw)
	tampered[len(tampered)-1] ^= 0xff
	if err := os.WriteFile(archivePath, tampered, 0600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyChecksums(outDir, manifest); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("corrupted archive was not rejected: %v", err)
	}
}

func extractTarGzBinary(t *testing.T, archivePath, dstPath string) {
	t.Helper()
	f, err := os.Open(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gr.Close()
	tr := tar.NewReader(gr)
	if _, err := tr.Next(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(tr)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstPath, data, 0755); err != nil {
		t.Fatal(err)
	}
}

func extractZipBinary(t *testing.T, archivePath, dstPath string) {
	t.Helper()
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstPath, data, 0755); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyReleaseInventory(t *testing.T) {
	dir := t.TempDir()
	target := Target{"linux", "amd64"}
	binary, archive := target.names("v1")
	path := filepath.Join(dir, archive)
	if err := os.WriteFile(path, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	sum, size, err := hashFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := Artifact{target.OS, target.Arch, binary, archive, sum, size}
	m := ReleaseManifest{1, "v1", "go1.24.3", "Apache-2.0", false, []Artifact{a}}
	line := sum + "  " + archive + "\n"
	sums := filepath.Join(dir, "SHA256SUMS.txt")
	for _, tc := range []struct {
		name      string
		artifacts []Artifact
		sums      string
		extra     bool
		valid     bool
	}{
		{"single target", []Artifact{a}, line, false, true},
		{"no artifacts", nil, line, false, false},
		{"duplicate artifact", []Artifact{a, a}, line, false, false},
		{"duplicate checksum", []Artifact{a}, line + line, false, false},
		{"extra checksum", []Artifact{a}, line + sum + "  missing.zip\n", false, false},
		{"unlisted archive", []Artifact{a}, line, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.Artifacts = tc.artifacts
			if err := os.WriteFile(sums, []byte(tc.sums), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.extra {
				extra := filepath.Join(dir, "old.zip")
				if err := os.WriteFile(extra, nil, 0600); err != nil {
					t.Fatal(err)
				}
				defer os.Remove(extra)
			}
			err := VerifyChecksums(dir, m)
			if tc.valid && err != nil || !tc.valid && !errors.Is(err, ErrChecksumMismatch) {
				t.Fatalf("verify: %v", err)
			}
		})
	}
}
