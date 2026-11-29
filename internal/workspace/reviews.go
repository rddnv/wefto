package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

const ReviewsDir = ".wefto/reviews"

type ReviewFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"` // "info", "warning", "error"
	Message  string `json:"message"`
}

type ReviewRecord struct {
	SchemaVersion int             `json:"schema_version"`
	ID            string          `json:"id"`
	TaskID        string          `json:"task_id,omitempty"`
	Reviewer      string          `json:"reviewer"`
	CriteriaRef   string          `json:"criteria_ref"`
	SnapshotRef   string          `json:"snapshot_ref"`
	Decision      string          `json:"decision"` // "approved", "changes_requested", "noted"
	RecordedAt    string          `json:"recorded_at"`
	EvidenceIDs   []string        `json:"evidence_ids"`
	Findings      []ReviewFinding `json:"findings"`
	Limitations   []string        `json:"limitations"`
}

// ParseReviewRecord strictly validates one persisted v1 review JSON record.
func ParseReviewRecord(data []byte) (ReviewRecord, error) {
	var r ReviewRecord
	if err := parseJSONRecord(data, &r, true); err != nil {
		return r, err
	}
	if err := validateReviewRecord(r); err != nil {
		return ReviewRecord{}, err
	}
	return r, nil
}

func validateReviewRecord(r ReviewRecord) error {
	if !idPattern.MatchString(r.ID) {
		return invalid("invalid review ID")
	}
	if r.TaskID != "" && !idPattern.MatchString(r.TaskID) {
		return invalid("invalid review task_id")
	}
	if strings.TrimSpace(r.Reviewer) == "" || !localReference(r.CriteriaRef) || strings.TrimSpace(r.SnapshotRef) == "" {
		return invalid("review requires reviewer, valid criteria_ref, and snapshot_ref")
	}
	switch r.Decision {
	case "approved", "changes_requested", "noted":
	default:
		return invalid("review decision must be approved, changes_requested, or noted")
	}
	if !utcTimestamp(r.RecordedAt) {
		return invalid("invalid review recorded_at timestamp")
	}
	if len(r.EvidenceIDs) == 0 {
		return invalid("review requires at least one evidence_id")
	}
	seenEv := map[string]bool{}
	for _, evID := range r.EvidenceIDs {
		if !uniqueID(seenEv, evID) {
			return invalid("invalid or duplicate evidence_id in review")
		}
	}
	seenFind := map[string]bool{}
	for _, f := range r.Findings {
		if !uniqueID(seenFind, f.ID) || strings.TrimSpace(f.Message) == "" {
			return invalid("invalid review finding id or message")
		}
		switch f.Severity {
		case "info", "warning", "error":
		default:
			return invalid("invalid review finding severity")
		}
	}
	for _, lim := range r.Limitations {
		if strings.TrimSpace(lim) == "" {
			return invalid("review limitation must be nonblank")
		}
	}
	return nil
}

// RecordReview validates and atomically persists an immutable review record
// under .wefto/reviews/<id>.json.
func (w *Workspace) RecordReview(in ReviewRecord) (ReviewRecord, string, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return ReviewRecord{}, "", err
	}
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	rec := ReviewRecord{
		SchemaVersion: 1,
		ID:            strings.TrimSpace(in.ID),
		TaskID:        strings.TrimSpace(in.TaskID),
		Reviewer:      sanitizeReviewText(in.Reviewer),
		CriteriaRef:   strings.TrimSpace(in.CriteriaRef),
		SnapshotRef:   sanitizeReviewText(in.SnapshotRef),
		Decision:      strings.TrimSpace(in.Decision),
		RecordedAt:    strings.TrimSpace(in.RecordedAt),
		EvidenceIDs:   make([]string, 0, len(in.EvidenceIDs)),
		Findings:      make([]ReviewFinding, 0, len(in.Findings)),
		Limitations:   make([]string, 0, len(in.Limitations)),
	}
	if rec.RecordedAt == "" {
		rec.RecordedAt = now().UTC().Format(time.RFC3339)
	}
	if rec.TaskID == "" {
		if active := findActiveTask(&records.State); active != nil {
			rec.TaskID = active.ID
		}
	}
	for _, id := range in.EvidenceIDs {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(rec.EvidenceIDs, id) {
			rec.EvidenceIDs = append(rec.EvidenceIDs, id)
		}
	}
	for _, f := range in.Findings {
		rec.Findings = append(rec.Findings, ReviewFinding{
			ID:       strings.TrimSpace(f.ID),
			Severity: strings.TrimSpace(f.Severity),
			Message:  sanitizeReviewText(f.Message),
		})
	}
	for _, lim := range in.Limitations {
		clean := sanitizeReviewText(lim)
		if clean != "" {
			rec.Limitations = append(rec.Limitations, clean)
		}
	}

	if err := validateReviewRecord(rec); err != nil {
		return ReviewRecord{}, "", fmt.Errorf("%w: %v", ErrArgument, err)
	}
	if err := w.ValidateReference(rec.CriteriaRef); err != nil {
		return ReviewRecord{}, "", err
	}

	rel := path.Join(ReviewsDir, rec.ID+".json")
	if err := validatePath(rel); err != nil {
		return ReviewRecord{}, "", err
	}

	encoded, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return ReviewRecord{}, "", err
	}
	encoded = append(encoded, '\n')
	if _, err := ParseReviewRecord(encoded); err != nil {
		return ReviewRecord{}, "", err
	}

	unlock, err := w.beginWrite()
	if err != nil {
		return ReviewRecord{}, "", err
	}
	defer unlock()
	if err := w.requireIdle(); err != nil {
		return ReviewRecord{}, "", err
	}
	_, manifestStamp, err := w.writeManifest()
	if err != nil {
		return ReviewRecord{}, "", err
	}
	if err := w.ensureSafeParentDir(rel); err != nil {
		return ReviewRecord{}, "", err
	}
	stamp, err := w.Inspect(rel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ReviewRecord{}, "", err
	}
	if stamp.info != nil {
		return ReviewRecord{}, "", fmt.Errorf("%w: review ID %q already exists", ErrConflict, rec.ID)
	}
	change := Change{Path: rel, After: encoded}
	if err := w.replace(change, newFileMode(), w.manifestGuard(manifestStamp)); err != nil {
		return ReviewRecord{}, "", err
	}
	return rec, rel, nil
}

// ListReviews loads and validates persisted review records under .wefto/reviews/,
// optionally filtered by taskID.
func (w *Workspace) ListReviews(taskID string) ([]ReviewRecord, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID != "" && !idPattern.MatchString(taskID) {
		return nil, fmt.Errorf("%w: invalid task ID filter", ErrArgument)
	}
	weftoDir, err := openAt(w.root, ".wefto", true)
	if err != nil {
		return nil, err
	}
	defer weftoDir.Close()
	revDir, err := openAt(weftoDir, "reviews", true)
	if errors.Is(err, fs.ErrNotExist) {
		return []ReviewRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer revDir.Close()

	entries, err := revDir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	reviews := []ReviewRecord{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 || !entry.Type().IsRegular() {
			return nil, ErrUnsafePath
		}
		rel := path.Join(ReviewsDir, name)
		raw, err := w.ReadFile(rel)
		if err != nil {
			return nil, err
		}
		rec, err := ParseReviewRecord(raw)
		if err != nil {
			return nil, err
		}
		if taskID != "" && rec.TaskID != taskID {
			continue
		}
		reviews = append(reviews, rec)
	}
	slices.SortFunc(reviews, func(a, b ReviewRecord) int {
		if c := strings.Compare(a.RecordedAt, b.RecordedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return reviews, nil
}

func sanitizeReviewText(raw string) string {
	return sanitizeCheckOutput(raw)
}
