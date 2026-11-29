// Package eval implements reproducible local scoring and independent review
// structures around Wefto's documented evaluation methodology.
package eval

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

var ErrInvalidRecord = errors.New("invalid evaluation or review record")

type ReviewFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // "info", "warning", "error"
	Message  string `json:"message"`
}

// IndependentReview captures a human or independent agent assessment bound to
// the original acceptance criteria, code snapshot, and check evidence.
type IndependentReview struct {
	Reviewer    string          `json:"reviewer"`
	CriteriaRef string          `json:"criteria_ref"`
	SnapshotRef string          `json:"snapshot_ref"`
	EvidenceIDs []string        `json:"evidence_ids"`
	Findings    []ReviewFinding `json:"findings"`
	Limitations []string        `json:"limitations"`
}

// TrialRecord represents one consented evaluation run on a pinned fixture.
type TrialRecord struct {
	ID              string             `json:"id"`
	FixtureVersion  string             `json:"fixture_version"`
	Condition       string             `json:"condition"` // "baseline" or "wefto"
	Model           string             `json:"model"`
	BudgetBytes     int                `json:"budget_bytes"`
	SoftwareOutcome string             `json:"software_outcome"` // "passed", "failed", "incomplete"
	AgentScore      *float64           `json:"agent_score"`      // nil when incomplete or unavailable
	ReviewerScores  map[string]float64 `json:"reviewer_scores,omitempty"`
	Limitations     []string           `json:"limitations,omitempty"`
}

type ConditionAggregate struct {
	Condition          string   `json:"condition"`
	TotalTrials        int      `json:"total_trials"`
	SoftwarePassed     int      `json:"software_passed"`
	SoftwareFailed     int      `json:"software_failed"`
	SoftwareIncomplete int      `json:"software_incomplete"`
	ScoredTrials       int      `json:"scored_trials"`
	MissingAgentScores int      `json:"missing_agent_scores"`
	MeanAgentScore     *float64 `json:"mean_agent_score"`
	MedianAgentScore   *float64 `json:"median_agent_score"`
}

type Disagreement struct {
	TrialID  string  `json:"trial_id"`
	MinScore float64 `json:"min_score"`
	MaxScore float64 `json:"max_score"`
	Spread   float64 `json:"spread"`
}

type AggregateReport struct {
	SchemaVersion int                  `json:"schema_version"`
	Fixtures      []string             `json:"fixtures"`
	TotalTrials   int                  `json:"total_trials"`
	Conditions    []ConditionAggregate `json:"conditions"`
	Disagreements []Disagreement       `json:"disagreements"`
	Limitations   []string             `json:"limitations"`
}

// ValidateReview ensures an independent review identifies its reviewer,
// original criteria, code snapshot, and check evidence.
func ValidateReview(r IndependentReview) error {
	if strings.TrimSpace(r.Reviewer) == "" || strings.TrimSpace(r.CriteriaRef) == "" ||
		strings.TrimSpace(r.SnapshotRef) == "" || len(r.EvidenceIDs) == 0 {
		return fmt.Errorf("%w: reviewer, criteria_ref, snapshot_ref, and evidence_ids are required", ErrInvalidRecord)
	}
	for _, f := range r.Findings {
		switch f.Severity {
		case "info", "warning", "error":
		default:
			return fmt.Errorf("%w: invalid finding severity %q", ErrInvalidRecord, f.Severity)
		}
		if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.Message) == "" {
			return fmt.Errorf("%w: finding requires id and message", ErrInvalidRecord)
		}
	}
	return nil
}

// AggregateTrials deterministically computes software outcomes, separate
// agent-performance denominators/statistics, reviewer disagreements, and
// study limitations from raw trial records.
func AggregateTrials(trials []TrialRecord, disagreementThreshold float64) (AggregateReport, error) {
	if disagreementThreshold < 0 {
		return AggregateReport{}, fmt.Errorf("%w: negative disagreement threshold", ErrInvalidRecord)
	}
	report := AggregateReport{
		SchemaVersion: 1,
		Fixtures:      []string{},
		TotalTrials:   len(trials),
		Conditions:    []ConditionAggregate{},
		Disagreements: []Disagreement{},
		Limitations:   []string{},
	}

	seenIDs := map[string]bool{}
	fixtureSet := map[string]bool{}
	budgetsByCondition := map[string]map[int]bool{}
	grouped := map[string][]TrialRecord{}

	for _, t := range trials {
		if strings.TrimSpace(t.ID) == "" || seenIDs[t.ID] || strings.TrimSpace(t.FixtureVersion) == "" || t.BudgetBytes <= 0 {
			return AggregateReport{}, fmt.Errorf("%w: invalid or duplicate trial id, fixture, or budget", ErrInvalidRecord)
		}
		seenIDs[t.ID] = true
		if t.Condition != "baseline" && t.Condition != "wefto" {
			return AggregateReport{}, fmt.Errorf("%w: unsupported condition %q", ErrInvalidRecord, t.Condition)
		}
		switch t.SoftwareOutcome {
		case "passed", "failed", "incomplete":
		default:
			return AggregateReport{}, fmt.Errorf("%w: unsupported software_outcome %q", ErrInvalidRecord, t.SoftwareOutcome)
		}
		if t.AgentScore != nil && (math.IsNaN(*t.AgentScore) || math.IsInf(*t.AgentScore, 0)) {
			return AggregateReport{}, fmt.Errorf("%w: non-finite agent score", ErrInvalidRecord)
		}

		fixtureSet[t.FixtureVersion] = true
		if budgetsByCondition[t.Condition] == nil {
			budgetsByCondition[t.Condition] = map[int]bool{}
		}
		budgetsByCondition[t.Condition][t.BudgetBytes] = true
		grouped[t.Condition] = append(grouped[t.Condition], t)

		for _, lim := range t.Limitations {
			if lim != "" && !slices.Contains(report.Limitations, lim) {
				report.Limitations = append(report.Limitations, lim)
			}
		}

		if len(t.ReviewerScores) >= 2 {
			minS, maxS := math.Inf(1), math.Inf(-1)
			for _, score := range t.ReviewerScores {
				if score < minS {
					minS = score
				}
				if score > maxS {
					maxS = score
				}
			}
			spread := round4(maxS - minS)
			if spread > disagreementThreshold {
				report.Disagreements = append(report.Disagreements, Disagreement{
					TrialID:  t.ID,
					MinScore: round4(minS),
					MaxScore: round4(maxS),
					Spread:   spread,
				})
			}
		}
	}

	for f := range fixtureSet {
		report.Fixtures = append(report.Fixtures, f)
	}
	slices.Sort(report.Fixtures)

	for _, cond := range []string{"baseline", "wefto"} {
		list := grouped[cond]
		if len(list) == 0 {
			continue
		}
		if len(budgetsByCondition[cond]) > 1 {
			msg := fmt.Sprintf("Condition %q mixed multiple byte budgets across trials.", cond)
			if !slices.Contains(report.Limitations, msg) {
				report.Limitations = append(report.Limitations, msg)
			}
		}
		agg := ConditionAggregate{
			Condition:   cond,
			TotalTrials: len(list),
		}
		var scores []float64
		for _, t := range list {
			switch t.SoftwareOutcome {
			case "passed":
				agg.SoftwarePassed++
			case "failed":
				agg.SoftwareFailed++
			case "incomplete":
				agg.SoftwareIncomplete++
			}
			if t.AgentScore == nil {
				agg.MissingAgentScores++
			} else {
				scores = append(scores, *t.AgentScore)
			}
		}
		agg.ScoredTrials = len(scores)
		if len(scores) > 0 {
			slices.Sort(scores)
			sum := 0.0
			for _, s := range scores {
				sum += s
			}
			mean := round4(sum / float64(len(scores)))
			var median float64
			mid := len(scores) / 2
			if len(scores)%2 == 1 {
				median = round4(scores[mid])
			} else {
				median = round4((scores[mid-1] + scores[mid]) / 2.0)
			}
			agg.MeanAgentScore = &mean
			agg.MedianAgentScore = &median
		}
		if agg.MissingAgentScores > 0 {
			msg := fmt.Sprintf("Condition %q has %d trial(s) without agent scores; denominators exclude missing scores.", cond, agg.MissingAgentScores)
			if !slices.Contains(report.Limitations, msg) {
				report.Limitations = append(report.Limitations, msg)
			}
		}
		report.Conditions = append(report.Conditions, agg)
	}

	slices.SortFunc(report.Disagreements, func(a, b Disagreement) int {
		return strings.Compare(a.TrialID, b.TrialID)
	})
	slices.Sort(report.Limitations)
	return report, nil
}

// RenderReportJSON renders a byte-identical canonical JSON report.
func RenderReportJSON(report AggregateReport) ([]byte, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
