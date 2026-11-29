package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

const (
	PoliciesPath          = ".wefto/policies.yaml"
	maxProtectedDiffBytes = 8 << 10
)

var ErrPolicyViolation = errors.New("policy violation or incomplete executable rule")

type ProtectedDiff struct {
	Path       string `json:"path"`
	BaseSource string `json:"base_source"`
	Unified    string `json:"unified,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Note       string `json:"note,omitempty"`
}

type PolicyConfig struct {
	Version        int          `json:"schema_version"`
	ProtectedPaths []string     `json:"protected_paths"`
	Rules          []PolicyRule `json:"rules"`
}

type PolicyRule struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Enforcement string `json:"enforcement"` // "documented_only" or "executable"
	CheckID     string `json:"check_id,omitempty"`
	MinRisk     string `json:"min_risk"` // "low", "medium", "high"
	Description string `json:"description,omitempty"`
}

type RuleEvaluation struct {
	ID          string    `json:"id"`
	Source      string    `json:"source"`
	Enforcement string    `json:"enforcement"`
	CheckID     string    `json:"check_id,omitempty"`
	MinRisk     string    `json:"min_risk"`
	Applicable  bool      `json:"applicable"`
	Evidence    *Evidence `json:"evidence,omitempty"`
	Note        string    `json:"note,omitempty"`
}

type PolicyEvaluation struct {
	ClassifiedRisk      string           `json:"classified_risk"`
	EffectiveRisk       string           `json:"effective_risk"`
	RiskOverride        *string          `json:"risk_override"`
	ChangedPaths        []string         `json:"changed_paths"`
	ProtectedChanges    []string         `json:"protected_changes"`
	Diffs               []ProtectedDiff  `json:"diffs,omitempty"`
	CriteriaChanged     bool             `json:"criteria_changed"`
	RequiresOwnerReview bool             `json:"requires_owner_review"`
	ReviewReasons       []string         `json:"review_reasons"`
	Reviews             []ReviewRecord   `json:"reviews,omitempty"`
	EvidenceStatus      string           `json:"evidence_status"`
	Rules               []RuleEvaluation `json:"rules"`
	Plan                []CheckPlanEntry `json:"plan,omitempty"`
}

var defaultProtectedPaths = []string{
	"AGENTS.md",
	ConfigPath,
	PoliciesPath,
	"docs/product.md",
	"docs/architecture.md",
	"docs/security.md",
}

// ParsePolicies parses an optional .wefto/policies.yaml document using the
// same plain-YAML constraints as config.yaml.
func ParsePolicies(data []byte) (PolicyConfig, error) {
	var cfg PolicyConfig
	if err := textRecord(data); err != nil {
		return cfg, err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil || len(doc.Content) != 1 || decoder.Decode(&extra) != io.EOF {
		return cfg, invalid("expected one valid YAML policy document")
	}
	value, err := yamlValue(doc.Content[0], 0)
	if err == nil {
		err = decodeRecord(value, &cfg, true)
	}
	if err != nil {
		return cfg, err
	}
	for _, p := range cfg.ProtectedPaths {
		if validatePath(p) != nil {
			return cfg, invalid("invalid protected path in policies")
		}
	}
	seen := map[string]bool{}
	for _, r := range cfg.Rules {
		if !uniqueID(seen, r.ID) || !localReference(r.Source) || riskRank(r.MinRisk) == 0 {
			return cfg, invalid("invalid policy rule id, source, or min_risk")
		}
		switch r.Enforcement {
		case "documented_only":
			if r.CheckID != "" {
				return cfg, invalid("documented_only rule cannot bind a check_id")
			}
		case "executable":
			if !idPattern.MatchString(r.CheckID) {
				return cfg, invalid("executable rule requires a valid check_id")
			}
		default:
			return cfg, invalid("invalid policy rule enforcement mode")
		}
	}
	return cfg, nil
}

// EvaluatePolicy classifies change risk, identifies protected criteria or
// policy edits requiring human owner review, and evaluates documented vs
// executable rules through the authorized check runner.
func (w *Workspace) EvaluatePolicy(riskOverride *string, allowRun bool) (PolicyEvaluation, error) {
	if riskOverride != nil && riskRank(*riskOverride) == 0 {
		return PolicyEvaluation{}, fmt.Errorf("%w: risk must be low, medium, or high", ErrArgument)
	}
	records, err := w.ReadRecords()
	if err != nil {
		return PolicyEvaluation{}, err
	}

	var policy PolicyConfig
	if raw, err := w.ReadFile(PoliciesPath); err == nil {
		policy, err = ParsePolicies(raw)
		if err != nil {
			return PolicyEvaluation{}, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return PolicyEvaluation{}, err
	}

	active := findActiveTask(&records.State)
	classification, err := w.classifyPolicyChanges(records.State.Checkpoint, active, policy)
	if err != nil {
		return PolicyEvaluation{}, err
	}

	changedPaths := classification.changedPaths
	protectedChanges := classification.protectedChanges
	criteriaChanged := classification.criteriaChanged
	classified := classification.classifiedRisk
	reviewReasons := classification.reviewReasons
	requiresOwner := classification.requiresOwner
	diffs := w.buildProtectedDiffs(protectedChanges, classification.acceptanceFile, criteriaChanged)

	effective := classified
	if riskOverride != nil {
		effective = *riskOverride
		if riskRank(effective) < riskRank(classified) && requiresOwner {
			reviewReasons = append(reviewReasons, "Risk override cannot waive owner review for protected changes.")
		}
	}

	// Determine applicable rules and collect executable check IDs.
	configuredChecks := map[string]Check{}
	for _, c := range records.Config.Checks {
		configuredChecks[c.ID] = c
	}

	var (
		execCheckIDs     []string
		missingRuleTools = map[string]bool{}
	)
	for _, r := range policy.Rules {
		if riskRank(effective) < riskRank(r.MinRisk) {
			continue
		}
		if r.Enforcement == "executable" {
			if _, ok := configuredChecks[r.CheckID]; ok {
				if !slices.Contains(execCheckIDs, r.CheckID) {
					execCheckIDs = append(execCheckIDs, r.CheckID)
				}
			} else {
				missingRuleTools[r.ID] = true
			}
		}
	}

	reviewTaskFilter := ""
	if active != nil {
		reviewTaskFilter = active.ID
	}
	reviews, err := w.ListReviews(reviewTaskFilter)
	if err != nil {
		return PolicyEvaluation{}, err
	}

	eval := PolicyEvaluation{
		ClassifiedRisk:      classified,
		EffectiveRisk:       effective,
		RiskOverride:        riskOverride,
		ChangedPaths:        changedPaths,
		ProtectedChanges:    protectedChanges,
		Diffs:               diffs,
		CriteriaChanged:     criteriaChanged,
		RequiresOwnerReview: requiresOwner,
		ReviewReasons:       reviewReasons,
		Reviews:             reviews,
		EvidenceStatus:      w.EvidenceStatus(active),
		Rules:               make([]RuleEvaluation, 0, len(policy.Rules)),
	}

	// Execute or plan applicable executable rules through the Verify runner.
	checkOutcomes := map[string]Evidence{}
	var verifyErr error
	if len(execCheckIDs) > 0 {
		vRes, err := w.Verify(execCheckIDs, allowRun)
		if errors.Is(err, ErrAuthorizationRequired) {
			eval.Plan = vRes.Plan
			for _, r := range policy.Rules {
				eval.Rules = append(eval.Rules, RuleEvaluation{
					ID:          r.ID,
					Source:      r.Source,
					Enforcement: r.Enforcement,
					CheckID:     r.CheckID,
					MinRisk:     r.MinRisk,
					Applicable:  riskRank(effective) >= riskRank(r.MinRisk),
					Note:        "Awaiting --allow-run authorization.",
				})
			}
			return eval, ErrAuthorizationRequired
		}
		if err != nil && !errors.Is(err, ErrVerificationIncomplete) {
			return eval, err
		}
		verifyErr = err
		eval.EvidenceStatus = vRes.EvidenceStatus
		for _, c := range vRes.Checks {
			checkOutcomes[c.ID] = c
		}
	}

	hasViolation := verifyErr != nil
	for _, r := range policy.Rules {
		applicable := riskRank(effective) >= riskRank(r.MinRisk)
		re := RuleEvaluation{
			ID:          r.ID,
			Source:      r.Source,
			Enforcement: r.Enforcement,
			CheckID:     r.CheckID,
			MinRisk:     r.MinRisk,
			Applicable:  applicable,
		}
		if !applicable {
			re.Note = "Not required at effective risk level."
			eval.Rules = append(eval.Rules, re)
			continue
		}
		if r.Enforcement == "documented_only" {
			re.Note = "Documented guidance only; requires human or peer review."
			eval.Rules = append(eval.Rules, re)
			continue
		}
		if missingRuleTools[r.ID] {
			hasViolation = true
			ev := Evidence{
				ID:       r.CheckID,
				Command:  r.CheckID,
				Outcome:  "unavailable",
				TestedAt: "1970-01-01T00:00:00Z",
				Inputs:   []Input{},
				Summary:  "Referenced check ID is not configured in .wefto/config.yaml.",
			}
			re.Evidence = &ev
			re.Note = "Missing configured check for executable rule."
			eval.Rules = append(eval.Rules, re)
			continue
		}
		if ev, ok := checkOutcomes[r.CheckID]; ok {
			evCopy := ev
			re.Evidence = &evCopy
			if ev.Outcome != "passed" {
				hasViolation = true
				re.Note = "Executable rule check did not pass."
			}
		}
		eval.Rules = append(eval.Rules, re)
	}

	if hasViolation {
		return eval, ErrPolicyViolation
	}
	return eval, nil
}

type policyClassification struct {
	changedPaths     []string
	protectedChanges []string
	acceptanceFile   string
	criteriaChanged  bool
	classifiedRisk   string
	requiresOwner    bool
	reviewReasons    []string
}

func (w *Workspace) classifyPolicyChanges(saved *Checkpoint, active *Task, policy PolicyConfig) (policyClassification, error) {
	changedPaths, err := w.collectChangedPaths(saved, active)
	if err != nil {
		return policyClassification{}, err
	}

	protectedSet := map[string]bool{}
	for _, p := range defaultProtectedPaths {
		protectedSet[p] = true
	}
	for _, p := range policy.ProtectedPaths {
		protectedSet[p] = true
	}
	acceptanceFile := ""
	if active != nil {
		acceptanceFile, _, _ = strings.Cut(active.Acceptance, "#")
		if acceptanceFile != "" {
			protectedSet[acceptanceFile] = true
		}
	}

	protectedChanges := []string{}
	criteriaChanged := false
	hasCodeChange := false
	hasMigrationChange := false
	for _, p := range changedPaths {
		if protectedSet[p] || strings.HasPrefix(p, "docs/contracts/") {
			protectedChanges = append(protectedChanges, p)
			if p == acceptanceFile {
				criteriaChanged = true
			}
		}
		if strings.HasPrefix(p, "migrations/") || strings.Contains(strings.ToLower(p), "migration") {
			hasMigrationChange = true
			if !slices.Contains(protectedChanges, p) {
				protectedChanges = append(protectedChanges, p)
			}
		}
		if !isDocumentationPath(p) {
			hasCodeChange = true
		}
	}

	// Detect acceptance drift even without Git or after committing via pinned task-start digest.
	if active != nil && acceptanceFile != "" && active.AcceptanceSHA256 != nil {
		liveDigest, err := w.validateAndHashReference(active.Acceptance)
		if err != nil || liveDigest != *active.AcceptanceSHA256 {
			criteriaChanged = true
			if !slices.Contains(changedPaths, acceptanceFile) {
				changedPaths = append(changedPaths, acceptanceFile)
				slices.Sort(changedPaths)
			}
			if !slices.Contains(protectedChanges, acceptanceFile) {
				protectedChanges = append(protectedChanges, acceptanceFile)
			}
		}
	}
	slices.Sort(protectedChanges)

	classified := "low"
	switch {
	case len(protectedChanges) > 0 || hasMigrationChange:
		classified = "high"
	case hasCodeChange:
		classified = "medium"
	default:
		classified = "low"
	}

	reviewReasons := []string{}
	requiresOwner := false
	if criteriaChanged {
		requiresOwner = true
		reviewReasons = append(reviewReasons, "Protected acceptance criteria file changed; owner review is required.")
	}
	if len(protectedChanges) > 0 {
		requiresOwner = true
		reviewReasons = append(reviewReasons, "Protected architecture, policy, contract, or migration files changed; spec and owner review required.")
	}

	return policyClassification{
		changedPaths:     changedPaths,
		protectedChanges: protectedChanges,
		acceptanceFile:   acceptanceFile,
		criteriaChanged:  criteriaChanged,
		classifiedRisk:   classified,
		requiresOwner:    requiresOwner,
		reviewReasons:    reviewReasons,
	}, nil
}

// checkOptionalPolicyGate enforces applicable executable policy rules during
// task finish without spawning subprocesses when .wefto/policies.yaml exists.
func (w *Workspace) checkOptionalPolicyGate(saved *Checkpoint, active *Task) error {
	raw, err := w.ReadFile(PoliciesPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	policy, err := ParsePolicies(raw)
	if err != nil {
		return err
	}
	cls, err := w.classifyPolicyChanges(saved, active, policy)
	if err != nil {
		return err
	}
	passedByID := map[string]bool{}
	for _, ev := range active.Evidence {
		if ev.Outcome == "passed" {
			passedByID[ev.ID] = true
		}
	}
	for _, r := range policy.Rules {
		if r.Enforcement != "executable" || riskRank(cls.classifiedRisk) < riskRank(r.MinRisk) {
			continue
		}
		if !passedByID[r.CheckID] {
			return fmt.Errorf("%w: applicable executable policy rule %s (%s) lacks current passing evidence", ErrConflict, r.ID, r.CheckID)
		}
	}
	return nil
}

func (w *Workspace) buildProtectedDiffs(protectedChanges []string, acceptanceFile string, criteriaChanged bool) []ProtectedDiff {
	if len(protectedChanges) == 0 {
		return nil
	}
	var (
		gitBin   string
		baseArgs []string
		hasHead  bool
	)
	if gitPresent, err := existsAt(w.root, ".git"); err == nil && gitPresent {
		if bin, err := w.findGit(); err == nil {
			if args, err := w.safeGitBaseArgs(bin); err == nil {
				if out, err := w.runGit(bin, append(slices.Clone(args), "rev-parse", "--verify", "-q", "HEAD")...); err == nil && strings.TrimSpace(string(out)) != "" {
					gitBin = bin
					baseArgs = args
					hasHead = true
				}
			}
		}
	}

	diffs := make([]ProtectedDiff, 0, len(protectedChanges))
	for _, p := range protectedChanges {
		if isSensitivePath(p) {
			diffs = append(diffs, ProtectedDiff{
				Path:       p,
				BaseSource: "redacted",
				Note:       "Sensitive path content omitted from diff.",
			})
			continue
		}
		stamp, inspectErr := w.Inspect(p)
		if errors.Is(inspectErr, ErrUnsafePath) {
			diffs = append(diffs, ProtectedDiff{
				Path:       p,
				BaseSource: "unsafe",
				Note:       "Unsafe or linked path omitted from diff.",
			})
			continue
		}
		if hasHead {
			diffArgs := append(slices.Clone(baseArgs), "diff", "--no-ext-diff", "--no-textconv", "--no-color", "-U3", "HEAD", "--", p)
			if out, err := w.runGit(gitBin, diffArgs...); err == nil && len(bytes.TrimSpace(out)) > 0 {
				unified, truncated := sanitizeDiffText(string(out), maxProtectedDiffBytes)
				diffs = append(diffs, ProtectedDiff{
					Path:       p,
					BaseSource: "git_head",
					Unified:    unified,
					Truncated:  truncated,
				})
				continue
			}
			// Check whether p is an untracked/new file absent from HEAD.
			catArgs := append(slices.Clone(baseArgs), "cat-file", "-e", "HEAD:"+p)
			if _, err := w.runGit(gitBin, catArgs...); err != nil && inspectErr == nil && stamp.info != nil {
				if data, err := w.ReadFile(p); err == nil {
					if isBinarySample(data) {
						diffs = append(diffs, ProtectedDiff{
							Path:       p,
							BaseSource: "new_file",
							Note:       "Binary protected file added; diff omitted.",
						})
					} else {
						unified, truncated := sanitizeDiffText(formatAddedFileDiff(p, data), maxProtectedDiffBytes)
						diffs = append(diffs, ProtectedDiff{
							Path:       p,
							BaseSource: "new_file",
							Unified:    unified,
							Truncated:  truncated,
						})
					}
					continue
				}
			}
			if p == acceptanceFile && criteriaChanged {
				diffs = append(diffs, ProtectedDiff{
					Path:       p,
					BaseSource: "acceptance_pin",
					Note:       "Live file matches Git HEAD but differs from pinned task-start acceptance_sha256.",
				})
				continue
			}
			diffs = append(diffs, ProtectedDiff{
				Path:       p,
				BaseSource: "git_head",
				Note:       "No worktree diff against Git HEAD.",
			})
			continue
		}

		note := "Git HEAD is unavailable to compute a unified diff against the prior version."
		baseSource := "unavailable"
		if p == acceptanceFile && criteriaChanged {
			baseSource = "acceptance_pin"
			note = "Git HEAD is unavailable; acceptance file differs from pinned task-start acceptance_sha256."
		}
		diffs = append(diffs, ProtectedDiff{
			Path:       p,
			BaseSource: baseSource,
			Note:       note,
		})
	}
	return diffs
}

func formatAddedFileDiff(rel string, data []byte) string {
	lines := splitLines(string(data))
	var b strings.Builder
	fmt.Fprintf(&b, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", rel, len(lines))
	for _, line := range lines {
		b.WriteByte('+')
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func sanitizeDiffText(raw string, limit int) (string, bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		clean := sanitizeDiffLine(line)
		out = append(out, clean)
	}
	text := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if len(text) > limit {
		return truncateUTF8(text, limit) + "\n...[diff truncated]", true
	}
	return text, false
}

func sanitizeDiffLine(line string) string {
	prefix := ""
	body := line
	if len(line) > 0 && (line[0] == '+' || line[0] == '-' || line[0] == ' ') &&
		!strings.HasPrefix(line, "+++ ") && !strings.HasPrefix(line, "--- ") {
		prefix = line[:1]
		body = line[1:]
	}
	if matchesSecretLine(body) {
		return prefix + "[REDACTED]"
	}
	var b strings.Builder
	b.WriteString(prefix)
	for _, r := range body {
		if r == '\t' || (!unicode.IsControl(r) && r != '\u202e') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (w *Workspace) collectChangedPaths(saved *Checkpoint, active *Task) ([]string, error) {
	pathSet := map[string]struct{}{}
	if saved != nil && active != nil && saved.TaskID == active.ID {
		comp, _, err := w.compareCheckpoint(saved, active)
		if err != nil {
			return nil, err
		}
		for _, p := range comp.Paths {
			pathSet[p] = struct{}{}
		}
	}
	snap, err := w.captureInventory(taskReferencePaths(active))
	if err != nil {
		return nil, err
	}
	for _, entry := range snap.Inventory {
		if isDirtyEntry(entry) {
			pathSet[entry.Path] = struct{}{}
		}
	}
	out := make([]string, 0, len(pathSet))
	for p := range pathSet {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func riskRank(level string) int {
	switch level {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	default:
		return 0
	}
}

func isDocumentationPath(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".md", ".txt", ".rst":
		return true
	default:
		return false
	}
}
