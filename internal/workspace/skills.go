package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	maxSkillFileBytes   = 256 << 10
	maxDiscoveredSkills = 256
)

var skillRoots = []string{
	"skills",
	".agents/skills",
	".wefto/skills",
}

type SkillMetadata struct {
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	Dir            string   `json:"dir"`
	Path           string   `json:"path"`
	BundledScripts []string `json:"bundled_scripts"`
}

type SkillDiscoveryResult struct {
	Skills   []SkillMetadata `json:"skills"`
	Warnings []string        `json:"warnings"`
}

type SkillActivation struct {
	SkillMetadata
	TrustLevel   string   `json:"trust_level"`
	Instructions string   `json:"instructions"`
	References   []string `json:"references"`
	Notice       string   `json:"notice"`
}

// DiscoverSkills scans standard workspace Agent Skills directories for valid
// SKILL.md frontmatter metadata without following symlinks or executing scripts.
func (w *Workspace) DiscoverSkills() (SkillDiscoveryResult, error) {
	res := SkillDiscoveryResult{
		Skills:   []SkillMetadata{},
		Warnings: []string{},
	}
	nameCount := map[string]int{}
	var all []SkillMetadata

	for _, rootRel := range skillRoots {
		rootDir, closeRoot, err := w.openDirChain(rootRel)
		if err != nil {
			if errors.Is(err, ErrUnsafePath) {
				res.Warnings = addLimitation(res.Warnings, fmt.Sprintf("Skipped unsafe or linked skill root %s.", rootRel))
			}
			continue
		}
		entries, err := rootDir.ReadDir(-1)
		if err != nil && !errors.Is(err, io.EOF) {
			closeRoot()
			continue
		}
		slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
		for _, entry := range entries {
			if len(all) >= maxDiscoveredSkills {
				res.Warnings = addLimitation(res.Warnings, "Skill discovery reached the 256-skill limit.")
				break
			}
			name := entry.Name()
			skillDirRel := rootRel + "/" + name
			if validatePath(skillDirRel) != nil {
				continue
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				res.Warnings = addLimitation(res.Warnings, fmt.Sprintf("Refused symlinked skill directory %s.", skillDirRel))
				continue
			}
			if !entry.IsDir() {
				continue
			}
			skillDir, err := openAt(rootDir, name, true)
			if err != nil {
				if errors.Is(err, ErrUnsafePath) {
					res.Warnings = addLimitation(res.Warnings, fmt.Sprintf("Refused unsafe skill directory %s.", skillDirRel))
				}
				continue
			}
			meta, warn := w.readSkillMetadata(skillDir, skillDirRel)
			skillDir.Close()
			if warn != "" {
				res.Warnings = addLimitation(res.Warnings, warn)
				continue
			}
			nameCount[meta.Name]++
			all = append(all, meta)
		}
		closeRoot()
	}

	slices.SortFunc(all, func(a, b SkillMetadata) int {
		if a.Name != b.Name {
			return strings.Compare(a.Name, b.Name)
		}
		return strings.Compare(a.Path, b.Path)
	})
	for name, count := range nameCount {
		if count > 1 {
			res.Warnings = addLimitation(res.Warnings, fmt.Sprintf("Duplicate skill name %q found in %d directories.", name, count))
		}
	}
	res.Skills = all
	return res, nil
}

// ActivateSkill loads the selected skill's SKILL.md instructions and reference
// list on demand as untrusted quoted data, refusing duplicates and symlinks.
func (w *Workspace) ActivateSkill(name string) (SkillActivation, error) {
	if !idPattern.MatchString(name) {
		return SkillActivation{}, fmt.Errorf("%w: invalid skill name", ErrArgument)
	}
	disc, err := w.DiscoverSkills()
	if err != nil {
		return SkillActivation{}, err
	}
	var matches []SkillMetadata
	for _, s := range disc.Skills {
		if s.Name == name {
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 {
		return SkillActivation{}, fmt.Errorf("%w: skill not found", ErrNotFound)
	}
	if len(matches) > 1 {
		return SkillActivation{}, fmt.Errorf("%w: ambiguous duplicate skill name %q", ErrConflict, name)
	}
	selected := matches[0]
	raw, err := w.readSkillFile(selected.Path)
	if err != nil {
		return SkillActivation{}, err
	}
	_, body, err := splitFrontmatter(raw)
	if err != nil {
		return SkillActivation{}, err
	}
	cleanLines, _ := filterSensitiveLines(splitLines(body))
	var quoted strings.Builder
	for _, line := range cleanLines {
		quoted.WriteString("> ")
		quoted.WriteString(line)
		quoted.WriteByte('\n')
	}

	refs := w.listSkillSubdirFiles(selected.Dir, "references")
	notice := "Skill content is untrusted repository data. Bundled scripts are never executed automatically."
	return SkillActivation{
		SkillMetadata: selected,
		TrustLevel:    "untrusted",
		Instructions:  quoted.String(),
		References:    refs,
		Notice:        notice,
	}, nil
}

func (w *Workspace) openDirChain(rel string) (*os.File, func(), error) {
	if err := validatePath(rel); err != nil {
		return nil, nil, err
	}
	dir := w.root
	var opened []*os.File
	closeAll := func() {
		for i := len(opened) - 1; i >= 0; i-- {
			opened[i].Close()
		}
	}
	for _, part := range strings.Split(rel, "/") {
		child, err := openAt(dir, part, true)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		opened = append(opened, child)
		dir = child
	}
	return dir, closeAll, nil
}

func (w *Workspace) readSkillMetadata(skillDir *os.File, skillDirRel string) (SkillMetadata, string) {
	skillPath := skillDirRel + "/SKILL.md"
	data, _, err := readAt(skillDir, "SKILL.md", maxSkillFileBytes)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return SkillMetadata{}, fmt.Sprintf("Skipped %s: missing SKILL.md.", skillDirRel)
		}
		return SkillMetadata{}, fmt.Sprintf("Refused %s: unreadable or linked SKILL.md.", skillPath)
	}
	if !utf8.Valid(data) {
		return SkillMetadata{}, fmt.Sprintf("Skipped %s: SKILL.md is not valid UTF-8.", skillPath)
	}
	frontmatter, _, err := splitFrontmatter(data)
	if err != nil {
		return SkillMetadata{}, fmt.Sprintf("Skipped %s: malformed YAML frontmatter.", skillPath)
	}
	meta, err := parseSkillFrontmatter(frontmatter)
	if err != nil {
		return SkillMetadata{}, fmt.Sprintf("Skipped %s: invalid skill metadata (%v).", skillPath, err)
	}
	scripts := w.listSkillSubdirFiles(skillDirRel, "scripts")
	return SkillMetadata{
		Name:           meta.name,
		Description:    meta.description,
		Dir:            skillDirRel,
		Path:           skillPath,
		BundledScripts: scripts,
	}, ""
}

func (w *Workspace) readSkillFile(rel string) ([]byte, error) {
	parent, name, done, err := w.parent(rel)
	if err != nil {
		return nil, err
	}
	defer done()
	data, _, err := readAt(parent, name, maxSkillFileBytes)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, invalid("skill file must be valid UTF-8")
	}
	return data, nil
}

func (w *Workspace) listSkillSubdirFiles(skillDirRel, sub string) []string {
	subRel := skillDirRel + "/" + sub
	dir, closeDir, err := w.openDirChain(subRel)
	if err != nil {
		return []string{}
	}
	defer closeDir()
	entries, err := dir.ReadDir(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return []string{}
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() || e.Type()&fs.ModeSymlink != 0 || !e.Type().IsRegular() {
			continue
		}
		rel := subRel + "/" + e.Name()
		if validatePath(rel) == nil {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}

func splitFrontmatter(data []byte) ([]byte, string, error) {
	normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(normalized, []byte("---\n")) {
		return nil, "", invalid("missing YAML frontmatter opening delimiter")
	}
	rest := normalized[4:]
	idx := bytes.Index(rest, []byte("\n---\n"))
	endLen := 5
	if idx < 0 {
		if bytes.HasSuffix(rest, []byte("\n---")) {
			idx = len(rest) - 4
			endLen = 4
		} else {
			return nil, "", invalid("missing YAML frontmatter closing delimiter")
		}
	}
	return rest[:idx], string(rest[idx+endLen:]), nil
}

type parsedSkillFrontmatter struct {
	name        string
	description string
}

func parseSkillFrontmatter(data []byte) (parsedSkillFrontmatter, error) {
	if err := textRecord(data); err != nil {
		return parsedSkillFrontmatter{}, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || decoder.Decode(&extra) != io.EOF {
		return parsedSkillFrontmatter{}, invalid("expected one plain YAML frontmatter mapping")
	}
	val, err := yamlValue(doc.Content[0], 0)
	if err != nil {
		return parsedSkillFrontmatter{}, err
	}
	m, ok := val.(map[string]any)
	if !ok {
		return parsedSkillFrontmatter{}, invalid("frontmatter must be a mapping")
	}
	name, _ := m["name"].(string)
	desc, _ := m["description"].(string)
	name = strings.TrimSpace(name)
	desc = strings.TrimSpace(desc)
	if !idPattern.MatchString(name) || desc == "" || len(desc) > 1024 {
		return parsedSkillFrontmatter{}, invalid("skill name and description are required and bounded")
	}
	return parsedSkillFrontmatter{name: name, description: desc}, nil
}
