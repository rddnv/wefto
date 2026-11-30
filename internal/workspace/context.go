package workspace

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxContextFileBytes  = 256 << 10
	maxContextCandidates = 1000
	maxContextDepth      = 16
	contextWindowRadius  = 4
)

var ErrBudgetTooSmall = errors.New("context byte budget is below the minimum required handoff packet")

type ContextExportResult struct {
	Text         string `json:"text"`
	Bytes        int    `json:"bytes"`
	BudgetBytes  int    `json:"budget_bytes"`
	OmittedCount int    `json:"omitted_count"`
}

type contextCandidate struct {
	path         string
	heading      string
	tier         int // 1 = explicit/decision ref, 2 = changed/drifted, 3 = objective match
	reason       string
	matchedWords int
	startLine    int
	endLine      int
	lines        []string
}

var secretLinePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b[A-Z0-9_]*(?:SECRET|API_?KEY|ACCESS_?KEY|AUTH_?TOKEN|PRIVATE_?KEY|PASSWORD|PASSWD|CREDENTIAL)[A-Z0-9_]*\s*[:=]\s*\S+`),
	regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`),
	regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{16,}\b`),
}

// IsSensitivePath reports whether rel targets a credential, key, env, or log
// file that must never be disclosed by read-only context or protocol adapters.
func IsSensitivePath(rel string) bool { return isSensitivePath(rel) }

// RedactText masks any line matching secret patterns while preserving normal lines.
func RedactText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		if matchesSecretLine(line) {
			lines[i] = "[REDACTED]"
		}
	}
	return strings.Join(lines, "\n")
}

// ExportContext builds a deterministic, UTF-8 byte-budgeted Markdown handoff
// packet from canonical workspace state without modifying any files.
func (w *Workspace) ExportContext(budgetOverride *int) (ContextExportResult, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return ContextExportResult{}, err
	}
	budget := records.Config.BudgetBytes
	if budgetOverride != nil {
		if *budgetOverride <= 0 {
			return ContextExportResult{}, fmt.Errorf("%w: budget_bytes must be a positive integer", ErrArgument)
		}
		budget = *budgetOverride
	}
	active := findActiveTask(&records.State)
	var (
		comp       Comparison
		currentGit *Git
	)
	if active != nil {
		comp, currentGit, err = w.compareCheckpoint(records.State.Checkpoint, active)
		if err != nil {
			return ContextExportResult{}, err
		}
	} else {
		comp = Comparison{
			Status:      "unknown",
			Paths:       []string{},
			Limitations: []string{"No active task."},
		}
	}
	return w.buildContinuityPacket(records, active, comp, currentGit, budget)
}

func (w *Workspace) buildContinuityPacket(records Records, active *Task, comp Comparison, currentGit *Git, budget int) (ContextExportResult, error) {
	candidates, scanLimitations := w.discoverContextCandidates(active, comp)
	allLimitations := slices.Clone(comp.Limitations)
	for _, lim := range scanLimitations {
		allLimitations = addLimitation(allLimitations, lim)
	}
	evidenceStatus := w.EvidenceStatus(active)
	header := w.renderContextHeader(records, active, currentGit, comp, evidenceStatus, allLimitations, budget)

	formatFooter := func(omitted int) string {
		return fmt.Sprintf("\n---\nOmitted excerpts: %d\n", omitted)
	}

	// Minimum packet must include header and footer (with all candidates omitted).
	if len(header)+len(formatFooter(len(candidates))) > budget {
		return ContextExportResult{}, ErrBudgetTooSmall
	}

	var body strings.Builder

	// Progressive disclosure: surface compact discovered Agent Skills metadata
	// (names, sanitized descriptions, paths — never full instructions) within budget.
	if skillDisc, err := w.DiscoverSkills(); err == nil && len(skillDisc.Skills) > 0 {
		skillsBlock := formatBudgetedSkillsIndex(skillDisc.Skills, budget-len(header)-len(formatFooter(len(candidates))))
		if skillsBlock != "" {
			body.WriteString(skillsBlock)
		}
	}

	included := 0
	omitted := 0
	for i, cand := range candidates {
		remainingAfterThis := len(candidates) - i - 1
		prefix := ""
		if included == 0 {
			prefix = "\n## Context excerpts\n"
		}
		block := formatExcerpt(cand, cand.lines)
		footerIfIncluded := formatFooter(omitted + remainingAfterThis)
		if len(header)+body.Len()+len(prefix)+len(block)+len(footerIfIncluded) <= budget {
			body.WriteString(prefix)
			body.WriteString(block)
			included++
			continue
		}

		// Try trimming this excerpt at line boundaries, then at UTF-8 rune boundaries.
		available := budget - len(header) - body.Len() - len(prefix) - len(footerIfIncluded)
		if trimmed, ok := trimExcerptToBudget(cand, available); ok {
			body.WriteString(prefix)
			body.WriteString(trimmed)
			included++
			// After trimming to fit the remaining budget, omit all lower-ranked entries.
			omitted += remainingAfterThis
			break
		}
		// Omit this candidate and all lower-ranked entries to preserve priority order.
		omitted += remainingAfterThis + 1
		break
	}

	packet := header + body.String() + formatFooter(omitted)
	if len(packet) > budget || !utf8.ValidString(packet) {
		return ContextExportResult{}, ErrBudgetTooSmall
	}
	return ContextExportResult{
		Text:         packet,
		Bytes:        len(packet),
		BudgetBytes:  budget,
		OmittedCount: omitted,
	}, nil
}

func formatBudgetedSkillsIndex(skills []SkillMetadata, maxBytes int) string {
	if len(skills) == 0 || maxBytes <= 0 {
		return ""
	}
	const heading = "\n## Available skills\n"
	if len(heading) >= maxBytes {
		return ""
	}
	var b strings.Builder
	b.WriteString(heading)
	added := 0
	for _, s := range skills {
		desc := sanitizeSkillSummary(s.Description)
		line := fmt.Sprintf("- `%s` (`%s`): %s\n", s.Name, s.Path, desc)
		if b.Len()+len(line) > maxBytes {
			break
		}
		b.WriteString(line)
		added++
	}
	if added == 0 {
		return ""
	}
	return b.String()
}

func sanitizeSkillSummary(raw string) string {
	line := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r", " "), "\n", " "))
	if matchesSecretLine(line) {
		return "[REDACTED]"
	}
	var b strings.Builder
	for _, r := range line {
		if r == '\t' || (!unicode.IsControl(r) && r != '\u202e') {
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if len(s) > 160 {
		s = truncateUTF8(s, 157) + "..."
	}
	return s
}

func (w *Workspace) renderContextHeader(records Records, active *Task, currentGit *Git, comp Comparison, evidenceStatus string, limitations []string, budget int) string {
	var b strings.Builder
	b.WriteString("# Wefto continuity handoff\n\n")
	if active == nil {
		fmt.Fprintf(&b, "- Workspace revision: %d\n", records.State.Revision)
		b.WriteString("- Active task: none\n")
		if len(limitations) > 0 {
			b.WriteString("- Limitations:\n")
			for _, lim := range limitations {
				fmt.Fprintf(&b, "  - %s\n", lim)
			}
		}
		b.WriteString("\nNext action: Start a task with `wefto task start --id ID --objective TEXT --acceptance REF`.\n")
		return b.String()
	}

	fmt.Fprintf(&b, "- Task: `%s` (%s)\n", active.ID, active.Status)
	fmt.Fprintf(&b, "- Objective: %s\n", active.Objective)
	fmt.Fprintf(&b, "- Acceptance: `%s`\n", active.Acceptance)
	if budget >= 2048 && strings.HasPrefix(active.Acceptance, ".wefto/tasks/") {
		if raw, err := w.ReadFile(active.Acceptance); err == nil {
			crit := strings.TrimSpace(RedactText(string(raw)))
			if len(crit) > 1024 {
				crit = truncateUTF8(crit, 1021) + "..."
			}
			if crit != "" {
				b.WriteString("- Acceptance criteria:\n")
				for _, line := range strings.Split(crit, "\n") {
					fmt.Fprintf(&b, "  %s\n", line)
				}
			}
		}
	}
	var refs []string
	for _, ref := range active.References {
		if ref != active.Acceptance && !slices.Contains(refs, ref) {
			refs = append(refs, "`"+ref+"`")
		}
	}
	if len(refs) > 0 {
		fmt.Fprintf(&b, "- Task references: %s\n", strings.Join(refs, ", "))
	}
	fmt.Fprintf(&b, "- State revision: %d", records.State.Revision)
	if cp := records.State.Checkpoint; cp != nil && cp.TaskID == active.ID {
		fmt.Fprintf(&b, " (checkpoint revision: %d)", cp.StateRevision)
		if cp.StateRevision != records.State.Revision {
			b.WriteString(" — state revision advanced since checkpoint")
		}
	}
	b.WriteByte('\n')
	if len(active.Completed) == 0 {
		b.WriteString("- Completed steps: none\n")
	} else {
		fmt.Fprintf(&b, "- Completed steps: %s\n", strings.Join(active.Completed, ", "))
	}
	if len(active.Blockers) > 0 {
		fmt.Fprintf(&b, "- Known issues / blockers: %s\n", strings.Join(active.Blockers, "; "))
	} else {
		b.WriteString("- Known issues / blockers: none\n")
	}

	// Verification summary and references.
	fmt.Fprintf(&b, "- Verification status: %s", evidenceStatus)
	if len(active.Evidence) > 0 {
		parts := make([]string, 0, len(active.Evidence))
		for _, e := range active.Evidence {
			parts = append(parts, fmt.Sprintf("%s=%s", e.ID, e.Outcome))
		}
		fmt.Fprintf(&b, " (%s)", strings.Join(parts, ", "))
	} else if len(records.Config.Checks) == 0 {
		b.WriteString(" (no configured checks in .wefto/config.yaml)")
	}
	b.WriteByte('\n')

	// Recorded independent reviews for the active task (when present).
	if reviews, err := w.ListReviews(active.ID); err == nil && len(reviews) > 0 {
		parts := make([]string, 0, len(reviews))
		for _, r := range reviews {
			parts = append(parts, fmt.Sprintf("%s=%s (%s)", r.ID, r.Decision, r.Reviewer))
		}
		fmt.Fprintf(&b, "- Reviews: %s\n", strings.Join(parts, ", "))
	}

	// Decisions / durable memory references.
	var decisionRefs []string
	for _, candidate := range []string{"docs/decisions.md", MemoryPath} {
		if _, err := w.ReadFile(candidate); err == nil {
			decisionRefs = append(decisionRefs, "`"+candidate+"`")
		}
	}
	if len(decisionRefs) > 0 {
		fmt.Fprintf(&b, "- Decisions and memory: %s\n", strings.Join(decisionRefs, ", "))
	}

	if cp := records.State.Checkpoint; cp != nil && cp.TaskID == active.ID && (cp.Git != nil || currentGit != nil) {
		fmt.Fprintf(&b, "- Saved Git state: %s\n", formatGitSummary(cp.Git))
		fmt.Fprintf(&b, "- Current Git state: %s\n", formatGitSummary(currentGit))
	}
	fmt.Fprintf(&b, "- Comparison: %s\n", comp.Status)
	if len(comp.Paths) > 0 {
		b.WriteString("- Modified / drifted paths:\n")
		for _, p := range comp.Paths {
			fmt.Fprintf(&b, "  - `%s`\n", p)
		}
	}
	if len(limitations) > 0 {
		b.WriteString("- Limitations:\n")
		for _, lim := range limitations {
			fmt.Fprintf(&b, "  - %s\n", lim)
		}
	}
	fmt.Fprintf(&b, "\nNext action: %s\n", active.NextAction)
	return b.String()
}

func (w *Workspace) discoverContextCandidates(active *Task, comp Comparison) ([]contextCandidate, []string) {
	if active == nil {
		return nil, nil
	}

	var limitations []string
	objectiveWords := extractObjectiveWords(active.Objective)

	// Track already selected path ranges to deduplicate normalized paths and overlapping excerpts.
	type lineRange struct{ start, end int }
	seenRanges := map[string][]lineRange{}
	overlaps := func(rel string, start, end int) bool {
		for _, r := range seenRanges[rel] {
			if start <= r.end && end >= r.start {
				return true
			}
		}
		return false
	}
	var candidates []contextCandidate

	addCandidate := func(rel, heading string, tier int, reason string) bool {
		if !isContextEligiblePath(rel) {
			return false
		}
		if heading == "" && len(seenRanges[rel]) > 0 {
			return false
		}
		data, err := w.readContextTextFile(rel)
		if err != nil {
			return false
		}
		// Fast pre-filter for Tier 3: skip regex line scanning when no objective word appears anywhere in the file.
		if tier == 3 && len(objectiveWords) > 0 {
			lower := strings.ToLower(string(data))
			hasAny := false
			for _, w := range objectiveWords {
				if strings.Contains(lower, w) {
					hasAny = true
					break
				}
			}
			if !hasAny {
				return false
			}
		}
		rawLines := splitLines(string(data))
		cleanLines, redacted := filterSensitiveLines(rawLines)
		if redacted {
			limitations = addLimitation(limitations, "Lines matching secret patterns were excluded from exported excerpts.")
		}
		if len(cleanLines) == 0 {
			return false
		}
		var (
			anchorLine   = 1
			matchedWords = 0
		)
		if heading != "" {
			if line := findHeadingLine(cleanLines, heading); line > 0 {
				anchorLine = line
			}
		} else if len(objectiveWords) > 0 {
			firstMatch, distinct := matchObjectiveWords(cleanLines, objectiveWords)
			matchedWords = distinct
			if firstMatch > 0 {
				anchorLine = firstMatch
			}
		}
		if tier == 3 && matchedWords == 0 {
			return false
		}
		start := max(1, anchorLine-contextWindowRadius)
		end := min(len(cleanLines), anchorLine+contextWindowRadius)
		if overlaps(rel, start, end) {
			return false
		}
		excerptLines := make([]string, 0, end-start+1)
		for ln := start; ln <= end; ln++ {
			excerptLines = append(excerptLines, cleanLines[ln-1])
		}
		seenRanges[rel] = append(seenRanges[rel], lineRange{start, end})
		candidates = append(candidates, contextCandidate{
			path:         rel,
			heading:      heading,
			tier:         tier,
			reason:       reason,
			matchedWords: matchedWords,
			startLine:    start,
			endLine:      end,
			lines:        excerptLines,
		})
		return true
	}

	// Tier 1: Explicit task references (acceptance + references) and decisions/memory.
	addRef := func(ref, reason string) {
		p, heading, _ := strings.Cut(ref, "#")
		addCandidate(p, heading, 1, reason)
	}
	addRef(active.Acceptance, "acceptance")
	for _, ref := range active.References {
		addRef(ref, "reference")
	}
	addCandidate("docs/decisions.md", "", 1, "decisions")
	addCandidate(MemoryPath, "", 1, "memory")

	// Tier 2: Modified / drifted paths.
	changedPaths := slices.Clone(comp.Paths)
	slices.Sort(changedPaths)
	for _, p := range changedPaths {
		addCandidate(p, "", 2, "changed")
	}

	// Tier 3: Eligible repository files in deterministic UTF-8 slash-path byte order.
	if len(objectiveWords) > 0 {
		scanned, truncated := w.enumerateContextPaths()
		if truncated {
			limitations = addLimitation(limitations, "Candidate discovery reached the 1,000-file scan limit.")
		}
		for _, p := range scanned {
			addCandidate(p, "", 3, "objective match")
		}
	}

	// Deterministic ranking: tier asc, distinct matched words desc (within tier 3),
	// workspace-relative UTF-8 path bytes asc, source line number asc.
	slices.SortFunc(candidates, func(a, b contextCandidate) int {
		if a.tier != b.tier {
			return a.tier - b.tier
		}
		if a.tier == 3 && a.matchedWords != b.matchedWords {
			return b.matchedWords - a.matchedWords
		}
		if a.path != b.path {
			return strings.Compare(a.path, b.path)
		}
		return a.startLine - b.startLine
	})

	return candidates, limitations
}

func (w *Workspace) enumerateContextPaths() ([]string, bool) {
	dir, err := openRoot(w.path)
	if err != nil {
		return nil, false
	}
	defer dir.Close()
	if err := sameDirectory(w.root, dir); err != nil {
		return nil, false
	}

	var rules []ignoreRule
	if git, err := openAt(dir, ".git", true); err == nil {
		if info, err := openAt(git, "info", true); err == nil {
			var readable bool
			rules, readable = readIgnore(info, "exclude", "", nil)
			info.Close()
			if !readable {
				git.Close()
				return nil, false
			}
		}
		git.Close()
	}

	var paths []string
	truncated := false
	w.walkContextDir(dir, "", 0, rules, &paths, &truncated)
	slices.Sort(paths)
	return paths, truncated
}

func (w *Workspace) walkContextDir(dir *os.File, prefix string, depth int, rules []ignoreRule, paths *[]string, truncated *bool) {
	if depth > maxContextDepth || *truncated {
		return
	}
	if depth != 0 {
		nestedGit, err := existsAt(dir, ".git")
		if err != nil || nestedGit {
			return
		}
		nestedWefto, err := existsAt(dir, ".wefto")
		if err != nil || nestedWefto {
			return
		}
	}
	rules, readable := readIgnore(dir, ".gitignore", prefix, rules)
	if !readable {
		return
	}
	entries, err := dir.ReadDir(-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		if len(*paths) >= maxContextCandidates {
			*truncated = true
			return
		}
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
				w.walkContextDir(child, rel+"/", depth+1, rules, paths, truncated)
				child.Close()
			}
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			continue
		}
		if !isContextEligiblePath(rel) {
			continue
		}
		*paths = append(*paths, rel)
	}
}

func isContextEligiblePath(rel string) bool {
	if !isInventoryPath(rel) || isSensitivePath(rel) {
		return false
	}
	if rel == ManifestPath || rel == ConfigPath {
		return false
	}
	return true
}

func (w *Workspace) readContextTextFile(rel string) ([]byte, error) {
	parent, name, done, err := w.parent(rel)
	if err != nil {
		return nil, err
	}
	defer done()
	data, _, err := readAt(parent, name, maxContextFileBytes)
	if err != nil {
		return nil, err
	}
	if isBinarySample(data) || !utf8.Valid(data) {
		return nil, ErrInvalid
	}
	return data, nil
}

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func filterSensitiveLines(lines []string) ([]string, bool) {
	out := make([]string, 0, len(lines))
	inPrivateKey := false
	redacted := false
	for _, line := range lines {
		upper := strings.ToUpper(line)
		if strings.Contains(upper, "-----BEGIN ") && strings.Contains(upper, "PRIVATE KEY-----") {
			inPrivateKey = true
			redacted = true
			continue
		}
		if inPrivateKey {
			redacted = true
			if strings.Contains(upper, "-----END ") && strings.Contains(upper, "PRIVATE KEY-----") {
				inPrivateKey = false
			}
			continue
		}
		if matchesSecretLine(line) {
			redacted = true
			continue
		}
		out = append(out, line)
	}
	return out, redacted
}

func matchesSecretLine(line string) bool {
	for _, pat := range secretLinePatterns {
		if pat.MatchString(line) {
			return true
		}
	}
	return false
}

func extractObjectiveWords(objective string) []string {
	seen := map[string]bool{}
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		w := strings.ToLower(cur.String())
		cur.Reset()
		if utf8.RuneCountInString(w) < 3 || seen[w] {
			return
		}
		seen[w] = true
		words = append(words, w)
	}
	for _, r := range objective {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	slices.Sort(words)
	return words
}

func matchObjectiveWords(lines []string, words []string) (firstLine int, distinct int) {
	matched := map[string]bool{}
	for idx, line := range lines {
		lower := strings.ToLower(line)
		for _, word := range words {
			if strings.Contains(lower, word) {
				if firstLine == 0 {
					firstLine = idx + 1
				}
				matched[word] = true
			}
		}
	}
	return firstLine, len(matched)
}

func findHeadingLine(lines []string, target string) int {
	inFence := false
	var fenceChar byte
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if len(trimmed) >= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			ch := trimmed[0]
			if !inFence {
				inFence = true
				fenceChar = ch
			} else if ch == fenceChar {
				inFence = false
			}
			continue
		}
		if inFence || !strings.HasPrefix(line, "#") {
			continue
		}
		hashes := 0
		for hashes < len(line) && line[hashes] == '#' {
			hashes++
		}
		if hashes == 0 || hashes > 6 || hashes >= len(line) || line[hashes] != ' ' {
			continue
		}
		title := strings.TrimSpace(line[hashes+1:])
		if title != "" && headingSlug(title) == target {
			return i + 1
		}
	}
	return 0
}

func formatExcerpt(c contextCandidate, lines []string) string {
	var b strings.Builder
	endLine := c.startLine + len(lines) - 1
	fmt.Fprintf(&b, "\n### `%s` (L%d-L%d · %s · quoted repository data)\n", c.path, c.startLine, endLine, c.reason)
	for _, line := range lines {
		b.WriteString("> ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func trimExcerptToBudget(c contextCandidate, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(c.lines) == 0 {
		return "", false
	}
	// First try trimming at whole-line boundaries.
	for count := len(c.lines) - 1; count >= 1; count-- {
		candidate := formatExcerpt(c, c.lines[:count])
		if len(candidate) <= maxBytes {
			return candidate, true
		}
	}
	// Next try trimming the first line at a valid UTF-8 rune boundary with ellipsis.
	header := fmt.Sprintf("\n### `%s` (L%d-L%d · %s · quoted repository data)\n", c.path, c.startLine, c.startLine, c.reason)
	const prefix = "> "
	const suffix = "...\n"
	room := maxBytes - len(header) - len(prefix) - len(suffix)
	if room <= 0 {
		return "", false
	}
	trimmed := truncateUTF8(c.lines[0], room)
	if trimmed == "" {
		return "", false
	}
	return header + prefix + trimmed + suffix, true
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	written := 0
	for _, r := range s {
		size := utf8.RuneLen(r)
		if size < 0 || written+size > maxBytes {
			break
		}
		written += size
	}
	return s[:written]
}
