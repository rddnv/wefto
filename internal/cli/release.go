package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rddnv/wefto/internal/release"
)

const (
	releaseHelpText = `Usage:
  wefto [--workspace DIR] [--json] release build --version VER --out DIR [--target OS/ARCH]...
  wefto [--workspace DIR] [--json] release verify --dir DIR

Build reproducible offline release archives and verify checksums against release-manifest.json.
`
	releaseBuildHelpText  = "Usage:\n  wefto [--workspace DIR] [--json] release build --version VER --out DIR [--target OS/ARCH]...\n\nBuild deterministic CGO_ENABLED=0 release archives, SHA256SUMS.txt, and release-manifest.json offline.\n"
	releaseVerifyHelpText = "Usage:\n  wefto [--workspace DIR] [--json] release verify --dir DIR\n\nVerify release archive integrity against SHA256SUMS.txt and release-manifest.json.\n"
)

type releaseOptions struct {
	version string
	outDir  string
	dir     string
	targets []release.Target
}

func parseRelease(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing release subcommand. Use wefto release --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid release options. Use wefto release --help."
		}
		opts.helpText = releaseHelpText
		return opts, ""
	}
	switch args[0] {
	case "build":
		opts.command = "release build"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = releaseBuildHelpText
			return opts, ""
		}
		vals, multi, msg := parseFlagsWithExtras(rest, []string{"--version", "--out"}, nil, []string{"--target"})
		if msg != "" {
			return opts, msg
		}
		var targets []release.Target
		for _, raw := range multi["--target"] {
			osName, archName, ok := strings.Cut(raw, "/")
			if !ok {
				return opts, "Target must use OS/ARCH format (e.g. linux/amd64)."
			}
			t := release.Target{OS: strings.TrimSpace(osName), Arch: strings.TrimSpace(archName)}
			supported := false
			for _, st := range release.SupportedTargets {
				if st == t {
					supported = true
					break
				}
			}
			if !supported {
				return opts, "Unsupported release target. Supported targets: darwin/amd64, darwin/arm64, linux/amd64, linux/arm64, windows/amd64, windows/arm64."
			}
			targets = append(targets, t)
		}
		opts.release = releaseOptions{
			version: vals["--version"],
			outDir:  vals["--out"],
			targets: targets,
		}
		return opts, ""
	case "verify":
		opts.command = "release verify"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = releaseVerifyHelpText
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--dir"})
		if msg != "" {
			return opts, msg
		}
		opts.release = releaseOptions{dir: vals["--dir"]}
		return opts, ""
	default:
		return opts, "Unknown release subcommand. Use wefto release --help."
	}
}

func runReleaseBuild(opts options) (map[string]any, string, *failure, int) {
	repoRoot := opts.workspace
	if repoRoot == "" {
		repoRoot = "."
	}
	manifest, err := release.BuildArtifacts(repoRoot, opts.release.outDir, opts.release.version, opts.release.targets)
	if err != nil {
		return nil, "", &failure{"operational_error", "Release build failed: " + err.Error()}, 1
	}
	data := map[string]any{
		"schema_version":     manifest.SchemaVersion,
		"version":            manifest.Version,
		"go_version":         manifest.GoVersion,
		"license_status":     manifest.LicenseStatus,
		"publish_authorized": manifest.PublishAuthorized,
		"artifacts":          manifest.Artifacts,
		"out_dir":            opts.release.outDir,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Built %d release artifact(s) for %s in %s\n", len(manifest.Artifacts), manifest.Version, opts.release.outDir)
	for _, a := range manifest.Artifacts {
		fmt.Fprintf(&out, "  %s (%s/%s) sha256=%s\n", a.Archive, a.OS, a.Arch, a.SHA256)
	}
	return data, out.String(), nil, 0
}

func runReleaseVerify(opts options) (map[string]any, string, *failure, int) {
	manifestPath := filepath.Join(opts.release.dir, "release-manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, "", &failure{"workspace_error", "Unable to read release-manifest.json in target directory."}, 3
	}
	if err := checkJSONDuplicateKeys(raw); err != nil {
		return nil, "", &failure{"workspace_error", "release-manifest.json is malformed or contains duplicate keys."}, 3
	}
	var document struct {
		release.ReleaseManifest
		Published *bool `json:"publish_authorized"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&document); err != nil || document.Published == nil {
		return nil, "", &failure{"workspace_error", "Invalid release-manifest.json schema."}, 3
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, "", &failure{"workspace_error", "release-manifest.json contains trailing data."}, 3
	}

	manifest := document.ReleaseManifest
	manifest.PublishAuthorized = *document.Published
	if err := release.VerifyChecksums(opts.release.dir, manifest); err != nil {
		code := "workspace_error"
		exit := 3
		if errors.Is(err, release.ErrChecksumMismatch) {
			code = "conflict"
			exit = 4
		}
		return map[string]any{
			"verified": false,
			"dir":      opts.release.dir,
			"version":  manifest.Version,
		}, "", &failure{code, err.Error()}, exit
	}
	data := map[string]any{
		"verified":  true,
		"dir":       opts.release.dir,
		"version":   manifest.Version,
		"artifacts": manifest.Artifacts,
	}
	return data, fmt.Sprintf("Verified %d release artifact(s) for %s in %s\n", len(manifest.Artifacts), manifest.Version, opts.release.dir), nil, 0
}
