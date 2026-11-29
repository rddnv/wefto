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

	"go.yaml.in/yaml/v3"
)

const PoliciesPath = ".wefto/policies.yaml"

var ErrPolicyViolation = errors.New("policy violation or incomplete executable rule")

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
	CriteriaChanged     bool             `json:"criteria_changed"`
	RequiresOwnerReview bool             `json:"requires_owner_review"`
	ReviewReasons       []string         `json:"review_reasons"`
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
	changedPaths, err := w.collectChangedPaths(records.State.Checkpoint, active)
	if err != nil {
		return PolicyEvaluation{}, err
	}

	// Build protected path set (defaults + policy config + active task acceptance file).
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
	slices.Sort(protectedChanges)

	classified := "low"
	reviewReasons := []string{}
	switch {
	case len(protectedChanges) > 0 || hasMigrationChange:
		classified = "high"
	case hasCodeChange:
		classified = "medium"
	default:
		classified = "low"
	}

	requiresOwner := false
	if criteriaChanged {
		requiresOwner = true
		reviewReasons = append(reviewReasons, "Protected acceptance criteria file changed; owner review is required.")
	}
	if len(protectedChanges) > 0 {
		requiresOwner = true
		reviewReasons = append(reviewReasons, "Protected architecture, policy, contract, or migration files changed; spec and owner review required.")
	}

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

	eval := PolicyEvaluation{
		ClassifiedRisk:      classified,
		EffectiveRisk:       effective,
		RiskOverride:        riskOverride,
		ChangedPaths:        changedPaths,
		ProtectedChanges:    protectedChanges,
		CriteriaChanged:     criteriaChanged,
		RequiresOwnerReview: requiresOwner,
		ReviewReasons:       reviewReasons,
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
