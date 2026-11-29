package eval

import (
	"bytes"
	"errors"
	"testing"
)

func ptrFloat(v float64) *float64 { return &v }

func TestAggregateTrialsDeterminismDenominatorsAndDisagreements(t *testing.T) {
	trials := []TrialRecord{
		{
			ID: "trial-1", FixtureVersion: "v1-offline", Condition: "baseline", Model: "synthetic-a",
			BudgetBytes: 8192, SoftwareOutcome: "passed", AgentScore: ptrFloat(0.6),
			ReviewerScores: map[string]float64{"r1": 0.6, "r2": 0.6},
		},
		{
			ID: "trial-2", FixtureVersion: "v1-offline", Condition: "baseline", Model: "synthetic-a",
			BudgetBytes: 8192, SoftwareOutcome: "incomplete", AgentScore: nil,
			Limitations: []string{"Model unavailable during trial-2."},
		},
		{
			ID: "trial-3", FixtureVersion: "v1-offline", Condition: "wefto", Model: "synthetic-a",
			BudgetBytes: 8192, SoftwareOutcome: "passed", AgentScore: ptrFloat(0.9),
			ReviewerScores: map[string]float64{"r1": 0.9, "r2": 0.5},
		},
		{
			ID: "trial-4", FixtureVersion: "v1-offline", Condition: "wefto", Model: "synthetic-a",
			BudgetBytes: 16384, SoftwareOutcome: "failed", AgentScore: ptrFloat(0.7),
		},
	}

	first, err := AggregateTrials(trials, 0.2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := AggregateTrials(trials, 0.2)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := RenderReportJSON(first)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := RenderReportJSON(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("aggregate JSON not deterministic:\n%s\n---\n%s", b1, b2)
	}

	if len(first.Conditions) != 2 {
		t.Fatalf("expected 2 conditions, got %+v", first.Conditions)
	}
	base, wefto := first.Conditions[0], first.Conditions[1]
	if base.TotalTrials != 2 || base.SoftwarePassed != 1 || base.SoftwareIncomplete != 1 || base.ScoredTrials != 1 || base.MissingAgentScores != 1 || *base.MeanAgentScore != 0.6 {
		t.Fatalf("baseline denominators wrong: %+v", base)
	}
	if wefto.TotalTrials != 2 || wefto.SoftwarePassed != 1 || wefto.SoftwareFailed != 1 || wefto.ScoredTrials != 2 || *wefto.MeanAgentScore != 0.8 || *wefto.MedianAgentScore != 0.8 {
		t.Fatalf("wefto stats wrong: %+v", wefto)
	}
	if len(first.Disagreements) != 1 || first.Disagreements[0].TrialID != "trial-3" || first.Disagreements[0].Spread != 0.4 {
		t.Fatalf("disagreements wrong: %+v", first.Disagreements)
	}
	if len(first.Limitations) < 3 {
		t.Fatalf("expected mixed-budget, missing-score, and trial limitations, got %+v", first.Limitations)
	}
}

func TestValidateIndependentReview(t *testing.T) {
	valid := IndependentReview{
		Reviewer:    "independent-human-1",
		CriteriaRef: "docs/roadmap.md#batch-13",
		SnapshotRef: "abc1234",
		EvidenceIDs: []string{"ev-1"},
		Findings:    []ReviewFinding{{ID: "f1", Severity: "info", Message: "Reproduced scoring from raw JSON."}},
		Limitations: []string{"Synthetic data only; no live effectiveness claim."},
	}
	if err := ValidateReview(valid); err != nil {
		t.Fatalf("valid review rejected: %v", err)
	}
	invalid := valid
	invalid.EvidenceIDs = nil
	if err := ValidateReview(invalid); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("review without evidence accepted: %v", err)
	}
}
