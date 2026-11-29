package workspace

import (
	"errors"
	"strings"
	"testing"
)

func TestReviewPersistenceValidationAndSurfacing(t *testing.T) {
	dir := t.TempDir()
	w := openFixture(t, dir)
	if _, err := w.Init(false); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "spec.md", []byte("# Spec\n"))
	if _, _, err := w.StartTask("t-rev", "Review persistence", "spec.md"); err != nil {
		t.Fatal(err)
	}

	// Empty reviews directory returns empty slice cleanly.
	list, err := w.ListReviews("")
	if err != nil || len(list) != 0 {
		t.Fatalf("empty ListReviews: %+v %v", list, err)
	}

	// Record a valid review with a synthetic secret in a finding message -> redacted on persist.
	rec, rel, err := w.RecordReview(ReviewRecord{
		ID:          "rev-01",
		Reviewer:    "independent-reviewer",
		CriteriaRef: "spec.md",
		SnapshotRef: "abc1234",
		Decision:    "approved",
		EvidenceIDs: []string{"unit-tests"},
		Findings: []ReviewFinding{
			{ID: "f1", Severity: "info", Message: "API_KEY=SYNTHETIC_REVIEW_SECRET_77"},
		},
		Limitations: []string{"Offline review only."},
	})
	if err != nil || rel != ".wefto/reviews/rev-01.json" || rec.TaskID != "t-rev" || strings.Contains(rec.Findings[0].Message, "SYNTHETIC_REVIEW_SECRET_77") || !strings.Contains(rec.Findings[0].Message, "[REDACTED]") {
		t.Fatalf("RecordReview failed: %+v rel=%q err=%v", rec, rel, err)
	}

	// Duplicate review ID is rejected (immutable history).
	if _, _, err := w.RecordReview(ReviewRecord{
		ID:          "rev-01",
		Reviewer:    "other",
		CriteriaRef: "spec.md",
		SnapshotRef: "abc1234",
		Decision:    "noted",
		EvidenceIDs: []string{"unit-tests"},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate review ID accepted: %v", err)
	}

	// Invalid decision or finding severity rejected.
	if _, _, err := w.RecordReview(ReviewRecord{
		ID:          "rev-02",
		Reviewer:    "other",
		CriteriaRef: "spec.md",
		SnapshotRef: "abc1234",
		Decision:    "maybe",
		EvidenceIDs: []string{"unit-tests"},
	}); !errors.Is(err, ErrArgument) {
		t.Fatalf("invalid decision accepted: %v", err)
	}

	// Reject duplicate JSON keys in persisted review parser.
	dupJSON := `{"schema_version":1,"id":"rev-dup","id":"rev-dup","reviewer":"r","criteria_ref":"spec.md","snapshot_ref":"s","decision":"noted","recorded_at":"2026-11-29T21:00:00Z","evidence_ids":["e1"],"findings":[],"limitations":[]}`
	if _, err := ParseReviewRecord([]byte(dupJSON)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate JSON key in review accepted: %v", err)
	}

	// ListReviews returns persisted record and filters by task ID.
	list, err = w.ListReviews("t-rev")
	if err != nil || len(list) != 1 || list[0].ID != "rev-01" {
		t.Fatalf("ListReviews(t-rev): %+v %v", list, err)
	}
	otherList, err := w.ListReviews("other-task")
	if err != nil || len(otherList) != 0 {
		t.Fatalf("ListReviews(other-task): %+v %v", otherList, err)
	}

	// Surfacing in EvaluatePolicy and Resume handoff.
	pol, err := w.EvaluatePolicy(nil, false)
	if err != nil || len(pol.Reviews) != 1 || pol.Reviews[0].ID != "rev-01" {
		t.Fatalf("EvaluatePolicy did not surface review: %+v %v", pol, err)
	}
	res, err := w.Resume()
	if err != nil || !strings.Contains(res.Handoff, "- Reviews: rev-01=approved (independent-reviewer)") {
		t.Fatalf("Resume handoff did not surface review: %v\n%s", err, res.Handoff)
	}
}
