// Package release builds reproducible versioned archives, checksum files,
// and release manifests for Wefto's supported OS/architecture matrix.
package release

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

var ErrChecksumMismatch = errors.New("release artifact checksum mismatch")

type Target struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

var SupportedTargets = []Target{
	{OS: "darwin", Arch: "amd64"},
	{OS: "darwin", Arch: "arm64"},
	{OS: "linux", Arch: "amd64"},
	{OS: "linux", Arch: "arm64"},
	{OS: "windows", Arch: "amd64"},
	{OS: "windows", Arch: "arm64"},
}

type Artifact struct {
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Binary    string `json:"binary"`
	Archive   string `json:"archive"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

type ReleaseManifest struct {
	SchemaVersion     int        `json:"schema_version"`
	Version           string     `json:"version"`
	GoVersion         string     `json:"go_version"`
	LicenseStatus     string     `json:"license_status"`
	PublishAuthorized bool       `json:"publish_authorized"`
	Artifacts         []Artifact `json:"artifacts"`
}

var versionLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

func (t Target) names(version string) (binary, archive string) {
	binary, ext := "wefto", ".tar.gz"
	if t.OS == "windows" {
		binary, ext = "wefto.exe", ".zip"
	}
	return binary, fmt.Sprintf("wefto_%s_%s_%s%s", version, t.OS, t.Arch, ext)
}

// BuildArtifacts compiles reproducible CGO_ENABLED=0 release binaries for each
// target, packages deterministic archives, and writes SHA256SUMS.txt and
// release-manifest.json into outDir.
func BuildArtifacts(repoRoot, outDir, version string, targets []Target) (ReleaseManifest, error) {
	if !versionLabel.MatchString(version) {
		return ReleaseManifest{}, errors.New("invalid release version label")
	}
	if len(targets) == 0 {
		targets = SupportedTargets
	}
	seen := map[Target]bool{}
	for _, t := range targets {
		if !slices.Contains(SupportedTargets, t) || seen[t] {
			return ReleaseManifest{}, errors.New("unsupported or duplicate release target")
		}
		seen[t] = true
	}
	if err := os.MkdirAll(outDir, 0700); err != nil {
		return ReleaseManifest{}, err
	}
	manifest := ReleaseManifest{
		SchemaVersion:     1,
		Version:           version,
		GoVersion:         runtime.Version(),
		LicenseStatus:     "Apache-2.0 (docs/decisions.md#adr-006)",
		PublishAuthorized: false,
		Artifacts:         make([]Artifact, 0, len(targets)),
	}

	var checksumLines strings.Builder
	stageDir, err := os.MkdirTemp("", "wefto-release-stage-*")
	if err != nil {
		return ReleaseManifest{}, err
	}
	defer os.RemoveAll(stageDir)

	for _, target := range targets {
		binName, archiveName := target.names(version)
		binPath := filepath.Join(stageDir, fmt.Sprintf("%s-%s-%s", target.OS, target.Arch, binName))
		cmd := exec.Command("go", "build",
			"-trimpath",
			"-buildvcs=false",
			"-ldflags", "-s -w -X main.version="+version,
			"-o", binPath,
			"./cmd/wefto",
		)
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(),
			"CGO_ENABLED=0",
			"GOOS="+target.OS,
			"GOARCH="+target.Arch,
			"GOTOOLCHAIN=local",
			"GOPROXY=off",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			return ReleaseManifest{}, fmt.Errorf("build %s/%s: %w\n%s", target.OS, target.Arch, err, out)
		}

		archivePath := filepath.Join(outDir, archiveName)
		if target.OS == "windows" {
			err = writeDeterministicZip(archivePath, binPath, binName)
		} else {
			err = writeDeterministicTarGz(archivePath, binPath, binName)
		}
		if err != nil {
			return ReleaseManifest{}, err
		}

		sum, size, err := hashFile(archivePath)
		if err != nil {
			return ReleaseManifest{}, err
		}
		manifest.Artifacts = append(manifest.Artifacts, Artifact{
			OS:        target.OS,
			Arch:      target.Arch,
			Binary:    binName,
			Archive:   archiveName,
			SHA256:    sum,
			SizeBytes: size,
		})
		fmt.Fprintf(&checksumLines, "%s  %s\n", sum, archiveName)
	}

	if err := os.WriteFile(filepath.Join(outDir, "SHA256SUMS.txt"), []byte(checksumLines.String()), 0600); err != nil {
		return ReleaseManifest{}, err
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return ReleaseManifest{}, err
	}
	if err := os.WriteFile(filepath.Join(outDir, "release-manifest.json"), append(manifestBytes, '\n'), 0600); err != nil {
		return ReleaseManifest{}, err
	}
	return manifest, nil
}

// VerifyChecksums validates every archive in outDir against both the manifest
// and SHA256SUMS.txt.
func VerifyChecksums(outDir string, manifest ReleaseManifest) error {
	if manifest.SchemaVersion != 1 || !versionLabel.MatchString(manifest.Version) ||
		strings.TrimSpace(manifest.GoVersion) == "" || strings.TrimSpace(manifest.LicenseStatus) == "" || len(manifest.Artifacts) == 0 {
		return fmt.Errorf("%w: incomplete or unsupported release manifest", ErrChecksumMismatch)
	}
	sumsData, err := os.ReadFile(filepath.Join(outDir, "SHA256SUMS.txt"))
	if err != nil {
		return err
	}
	byName := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(sumsData)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 || byName[fields[1]] != "" {
			return fmt.Errorf("%w: malformed checksum line", ErrChecksumMismatch)
		}
		byName[fields[1]] = fields[0]
	}
	archives := map[string]bool{}
	for _, a := range manifest.Artifacts {
		target := Target{a.OS, a.Arch}
		binary, archive := target.names(manifest.Version)
		if !slices.Contains(SupportedTargets, target) || archives[archive] || a.Archive != archive || a.Binary != binary || a.SizeBytes <= 0 || a.SHA256 == "" {
			return fmt.Errorf("%w: invalid or duplicate artifact", ErrChecksumMismatch)
		}
		archives[archive] = true
		info, err := os.Lstat(filepath.Join(outDir, archive))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: missing or non-regular archive %s", ErrChecksumMismatch, archive)
		}
		if byName[a.Archive] != a.SHA256 {
			return fmt.Errorf("%w: SHA256SUMS.txt mismatch for %s", ErrChecksumMismatch, a.Archive)
		}
		actual, size, err := hashFile(filepath.Join(outDir, a.Archive))
		if err != nil {
			return err
		}
		if actual != a.SHA256 || size != a.SizeBytes {
			return fmt.Errorf("%w: archive %s corrupted or modified", ErrChecksumMismatch, a.Archive)
		}
	}
	if len(byName) != len(archives) {
		return fmt.Errorf("%w: checksum inventory differs from manifest", ErrChecksumMismatch)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		lower := strings.ToLower(name)
		if (strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.gz")) && !archives[name] {
			return fmt.Errorf("%w: unlisted archive %s", ErrChecksumMismatch, name)
		}
	}
	return nil
}

func writeDeterministicTarGz(archivePath, srcPath, entryName string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	gw.ModTime = time.Unix(0, 0).UTC()
	tw := tar.NewWriter(gw)
	hdr := &tar.Header{
		Name:    entryName,
		Mode:    0755,
		Size:    int64(len(data)),
		ModTime: time.Unix(0, 0).UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if _, err := tw.Write(data); err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gw.Close()
}

func writeDeterministicZip(archivePath, srcPath, entryName string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	hdr := &zip.FileHeader{
		Name:     entryName,
		Method:   zip.Deflate,
		Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	hdr.SetMode(0755)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return zw.Close()
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), n, nil
}
