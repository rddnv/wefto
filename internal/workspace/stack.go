package workspace

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

type Finding struct {
	Category string `json:"category"`
	Value    string `json:"value"`
	Source   string `json:"source"`
}

type marker struct{ category, value string }

var markers = map[string][]marker{
	"go.mod":            {{"languages", "Go"}, {"packages", "Go modules"}},
	"go.work":           {{"packages", "Go workspaces"}},
	"package.json":      {{"languages", "JavaScript"}},
	"tsconfig.json":     {{"languages", "TypeScript"}},
	"package-lock.json": {{"packages", "npm"}},
	"pnpm-lock.yaml":    {{"packages", "pnpm"}},
	"yarn.lock":         {{"packages", "Yarn"}},
	"bun.lock":          {{"packages", "Bun"}},
	"bun.lockb":         {{"packages", "Bun"}},
	"pyproject.toml":    {{"languages", "Python"}},
	"requirements.txt":  {{"languages", "Python"}, {"packages", "pip"}},
	"uv.lock":           {{"packages", "uv"}},
	"poetry.lock":       {{"packages", "Poetry"}},
	"pytest.ini":        {{"tests", "pytest"}},
	"Cargo.toml":        {{"languages", "Rust"}, {"packages", "Cargo"}},
	"pom.xml":           {{"languages", "Java"}, {"packages", "Maven"}},
	"build.gradle":      {{"packages", "Gradle"}},
	"build.gradle.kts":  {{"packages", "Gradle"}},
	"Gemfile":           {{"languages", "Ruby"}, {"packages", "Bundler"}},
	"composer.json":     {{"languages", "PHP"}, {"packages", "Composer"}},
	"Package.swift":     {{"languages", "Swift"}, {"packages", "Swift Package Manager"}},
	"CMakeLists.txt":    {{"packages", "CMake"}},
	"Makefile":          {{"conventions", "Make"}},
	".editorconfig":     {{"conventions", "EditorConfig"}},
	".prettierrc":       {{"conventions", "Prettier"}},
	"eslint.config.js":  {{"conventions", "ESLint"}},
	"eslint.config.mjs": {{"conventions", "ESLint"}},
}

var npmMarkers = map[string]marker{
	"next": {"frameworks", "Next.js"}, "react": {"frameworks", "React"},
	"vue": {"frameworks", "Vue"}, "@sveltejs/kit": {"frameworks", "SvelteKit"},
	"express": {"frameworks", "Express"}, "@angular/core": {"frameworks", "Angular"},
	"vitest": {"tests", "Vitest"}, "jest": {"tests", "Jest"}, "@playwright/test": {"tests", "Playwright"},
	"eslint": {"conventions", "ESLint"}, "prettier": {"conventions", "Prettier"},
}

const maxStackEntries = 4096
const maxStackDepth = 8
const maxMarkerBytes = 128 << 10
const maxIgnoreRules = 2048

func (w *Workspace) detectStack(overrides map[string][]string) ([]Finding, error) {
	dir, err := openRoot(w.path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if err := sameDirectory(w.root, dir); err != nil {
		return nil, err
	}

	var rules []ignoreRule
	if git, err := openAt(dir, ".git", true); err == nil {
		if info, err := openAt(git, "info", true); err == nil {
			var readable bool
			rules, readable = readIgnore(info, "exclude", "", nil)
			info.Close()
			if !readable {
				return stackFindings(nil, overrides), nil
			}
		}
		git.Close()
	}

	findings := map[Finding]struct{}{}
	budget := maxStackEntries
	scanStack(dir, "", 0, &budget, rules, findings)
	return stackFindings(findings, overrides), nil
}

func stackFindings(findings map[Finding]struct{}, overrides map[string][]string) []Finding {
	if findings == nil {
		findings = map[Finding]struct{}{}
	}
	for category, values := range overrides {
		for _, value := range values {
			findings[Finding{Category: category, Value: value, Source: "override"}] = struct{}{}
		}
	}
	result := make([]Finding, 0, len(findings))
	for finding := range findings {
		if _, overridden := overrides[finding.Category]; !overridden || finding.Source == "override" {
			result = append(result, finding)
		}
	}
	slices.SortFunc(result, func(a, b Finding) int {
		if a.Category != b.Category {
			return strings.Compare(a.Category, b.Category)
		}
		if a.Value != b.Value {
			return strings.Compare(a.Value, b.Value)
		}
		return strings.Compare(a.Source, b.Source)
	})
	return result
}

func scanStack(dir *os.File, prefix string, depth int, budget *int, rules []ignoreRule, findings map[Finding]struct{}) {
	if depth > maxStackDepth || *budget <= 0 {
		return
	}
	if depth != 0 {
		nested, err := existsAt(dir, ".git")
		if err != nil || nested {
			return
		}
		nested, err = existsAt(dir, ".wefto")
		if err != nil || nested {
			return
		}
	}
	rules, readable := readIgnore(dir, ".gitignore", prefix, rules)
	if !readable {
		return
	}
	entries, err := dir.ReadDir(*budget + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	// A directory larger than the remaining budget has no stable partial
	// enumeration order across filesystems.
	if len(entries) > *budget {
		*budget = 0
		return
	}
	*budget -= len(entries)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		name := entry.Name()
		rel := prefix + name
		if validatePath(rel) != nil || ignored(rules, rel, entry.IsDir()) {
			continue
		}
		if entry.IsDir() {
			if skipStackDir(name) {
				continue
			}
			child, err := openAt(dir, name, true)
			if err == nil {
				scanStack(child, rel+"/", depth+1, budget, rules, findings)
				child.Close()
			}
			continue
		}
		matches := markers[name]
		if strings.HasSuffix(name, "_test.go") {
			matches = []marker{{"tests", "Go test"}}
		}
		if len(matches) == 0 {
			continue
		}
		file, err := openAt(dir, name, false)
		if err != nil {
			continue
		}
		for _, match := range matches {
			findings[Finding{match.category, match.value, rel}] = struct{}{}
		}
		if name == "package.json" {
			detectNPM(file, rel, findings)
		}
		file.Close()
	}
}

func skipStackDir(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "__pycache__", "venv":
		return true
	}
	return false
}

func detectNPM(file *os.File, rel string, findings map[Finding]struct{}) {
	data, err := io.ReadAll(io.LimitReader(file, maxMarkerBytes+1))
	if err != nil || len(data) > maxMarkerBytes {
		return
	}
	var manifest struct {
		Dependencies    map[string]json.RawMessage
		DevDependencies map[string]json.RawMessage
		PackageManager  string
	}
	if json.Unmarshal(data, &manifest) != nil {
		return
	}
	for dependency, match := range npmMarkers {
		if manifest.Dependencies[dependency] != nil || manifest.DevDependencies[dependency] != nil {
			findings[Finding{match.category, match.value, rel}] = struct{}{}
		}
	}
	manager, _, _ := strings.Cut(manifest.PackageManager, "@")
	switch manager {
	case "npm", "pnpm", "yarn", "bun":
		findings[Finding{"packages", manager, rel}] = struct{}{}
	}
}

type ignoreRule struct {
	prefix   string
	pattern  []string
	anchored bool
	dirOnly  bool
	include  bool
}

func readIgnore(dir *os.File, name, prefix string, rules []ignoreRule) ([]ignoreRule, bool) {
	data, _, err := readAt(dir, name, maxMarkerBytes)
	if err != nil {
		return rules, errors.Is(err, fs.ErrNotExist)
	}
	out := slices.Clone(rules)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		for strings.HasSuffix(line, " ") {
			slashes := len(line) - 2
			for slashes >= 0 && line[slashes] == '\\' {
				slashes--
			}
			if (len(line)-2-slashes)%2 != 0 {
				break
			}
			line = line[:len(line)-1]
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, include := strings.CutPrefix(line, "!")
		line, dirOnly := strings.CutSuffix(line, "/")
		line, rooted := strings.CutPrefix(line, "/")
		if line != "" {
			if len(out) >= maxIgnoreRules {
				return nil, false
			}
			pattern := strings.Split(line, "/")
			if len(pattern) > 2*(maxStackDepth+1) {
				return nil, false
			}
			out = append(out, ignoreRule{prefix, pattern, rooted || strings.Contains(line, "/"), dirOnly, include})
		}
	}
	return out, true
}

func ignored(rules []ignoreRule, rel string, dir bool) bool {
	for i := len(rules) - 1; i >= 0; i-- {
		rule := rules[i]
		if (rule.dirOnly && !dir) || !strings.HasPrefix(rel, rule.prefix) {
			continue
		}
		tail := strings.TrimPrefix(rel, rule.prefix)
		var match bool
		if rule.anchored {
			match = matchIgnore(rule.pattern, strings.Split(tail, "/"))
		} else {
			match, _ = path.Match(rule.pattern[0], path.Base(tail))
		}
		if match {
			return !rule.include
		}
	}
	return false
}

func matchIgnore(pattern, names []string) bool {
	// Dynamic programming bounds wildcard matching even with many ** segments.
	var matches [maxStackDepth + 2]bool
	matches[len(names)] = true
	for i := len(pattern) - 1; i >= 0; i-- {
		if pattern[i] == "**" {
			for j := len(names) - 1; j >= 0; j-- {
				matches[j] = matches[j] || matches[j+1]
			}
			if i == len(pattern)-1 {
				// A trailing /** matches descendants, not the directory itself.
				matches[len(names)] = false
			}
			continue
		}
		for j := 0; j < len(names); j++ {
			match, _ := path.Match(pattern[i], names[j])
			matches[j] = match && matches[j+1]
		}
		matches[len(names)] = false
	}
	return matches[0]
}
