package workspace

import (
	"fmt"
	"slices"
	"strings"
)

type ConsolidationProposal struct {
	Kind             string        `json:"kind"` // "duplicate", "supersession", "conflict"
	Topic            string        `json:"topic"`
	OldEntries       []MemoryEntry `json:"old_entries"`
	ProposedEntry    *MemoryEntry  `json:"proposed_entry,omitempty"`
	PreservedSources []string      `json:"preserved_sources"`
	Reason           string        `json:"reason"`
	RequiresReview   bool          `json:"requires_review"`
}

type MemoryConsolidationPreview struct {
	TotalEntries       int                     `json:"total_entries"`
	UnchangedCount     int                     `json:"unchanged_count"`
	Proposals          []ConsolidationProposal `json:"proposals"`
	ProtectedPreserved bool                    `json:"protected_preserved"`
	Applied            bool                    `json:"applied"`
	AppliedCount       int                     `json:"applied_count"`
	SkippedConflicts   int                     `json:"skipped_conflicts"`
}

// PreviewMemoryConsolidation inspects .wefto/memory.md read-only and proposes
// traceable deduplications, supersessions, and conflicts for human review
// without mutating files or dropping provenance.
func (w *Workspace) PreviewMemoryConsolidation() (MemoryConsolidationPreview, error) {
	return w.ConsolidateMemory(false)
}

// ConsolidateMemory previews consolidation proposals by default. When apply is
// true, it atomically applies only non-conflicting duplicate and supersession
// proposals to .wefto/memory.md while preserving manual prose, provenance, and
// leaving conflict entries untouched.
func (w *Workspace) ConsolidateMemory(apply bool) (MemoryConsolidationPreview, error) {
	if !apply {
		records, err := w.ReadRecords()
		if err != nil {
			return MemoryConsolidationPreview{}, err
		}
		return BuildMemoryConsolidationPreview(records.Memory), nil
	}
	raw, stamp, err := w.inspect(MemoryPath)
	if err != nil {
		return MemoryConsolidationPreview{}, err
	}
	markdown := string(raw)
	preview := BuildMemoryConsolidationPreview(markdown)

	replacements := map[string]string{}
	for _, prop := range preview.Proposals {
		key := strings.ToLower(strings.TrimSpace(prop.Topic))
		if prop.Kind == "conflict" || prop.ProposedEntry == nil {
			preview.SkippedConflicts++
			continue
		}
		candidate := *prop.ProposedEntry
		if strings.TrimSpace(candidate.ReviewTrigger) == "" {
			for _, old := range prop.OldEntries {
				if strings.TrimSpace(old.ReviewTrigger) != "" {
					candidate.ReviewTrigger = old.ReviewTrigger
					break
				}
			}
			if strings.TrimSpace(candidate.ReviewTrigger) == "" {
				candidate.ReviewTrigger = "Recheck when this topic changes."
			}
		}
		formatted, err := FormatMemoryEntry(candidate)
		if err != nil {
			return MemoryConsolidationPreview{}, err
		}
		replacements[key] = formatted
	}
	if len(replacements) == 0 {
		return preview, nil
	}

	hadTrailingNL := strings.HasSuffix(markdown, "\n")
	trimmed := strings.TrimSuffix(markdown, "\n")
	lines := strings.Split(trimmed, "\n")
	emitted := map[string]bool{}
	outLines := make([]string, 0, len(lines))
	for _, line := range lines {
		if entry, ok := parseMemoryLine(line); ok {
			key := strings.ToLower(strings.TrimSpace(entry.Topic))
			if replacement, applyTopic := replacements[key]; applyTopic {
				if !emitted[key] {
					outLines = append(outLines, replacement)
					emitted[key] = true
				}
				continue
			}
		}
		outLines = append(outLines, line)
	}
	next := strings.Join(outLines, "\n")
	if hadTrailingNL || next != "" {
		next += "\n"
	}
	if err := w.WriteMemory(stamp, []byte(next)); err != nil {
		return MemoryConsolidationPreview{}, err
	}
	preview.Applied = true
	preview.AppliedCount = len(emitted)
	return preview, nil
}

// BuildMemoryConsolidationPreview computes deterministic, provenance-preserving
// consolidation proposals from Markdown memory content.
func BuildMemoryConsolidationPreview(markdown string) MemoryConsolidationPreview {
	entries := ParseMemoryEntries(markdown)
	preview := MemoryConsolidationPreview{
		TotalEntries:       len(entries),
		Proposals:          []ConsolidationProposal{},
		ProtectedPreserved: true,
	}

	// Group entries by normalized topic preserving deterministic sorted topic order.
	byTopic := map[string][]MemoryEntry{}
	var topics []string
	for _, e := range entries {
		key := strings.ToLower(strings.TrimSpace(e.Topic))
		if _, exists := byTopic[key]; !exists {
			topics = append(topics, key)
		}
		byTopic[key] = append(byTopic[key], e)
	}
	slices.Sort(topics)

	affected := 0
	for _, key := range topics {
		group := byTopic[key]
		if len(group) < 2 {
			continue
		}
		affected += len(group)
		sources := collectPreservedSources(group)
		displayTopic := group[0].Topic

		// Check if all entries share the same normalized claim -> duplicate deduplication.
		firstClaim := normalizeClaim(group[0].Claim)
		allSameClaim := true
		for _, e := range group[1:] {
			if normalizeClaim(e.Claim) != firstClaim {
				allSameClaim = false
				break
			}
		}
		if allSameClaim {
			merged := group[0]
			merged.Source = strings.Join(sources, "; ")
			preview.Proposals = append(preview.Proposals, ConsolidationProposal{
				Kind:             "duplicate",
				Topic:            displayTopic,
				OldEntries:       group,
				ProposedEntry:    &merged,
				PreservedSources: sources,
				Reason:           fmt.Sprintf("Merged %d duplicate entries while preserving all sources.", len(group)),
				RequiresReview:   true,
			})
			continue
		}

		// Check for Assumption superseded by a later Verified fact or Lesson.
		hasAssumption := slices.ContainsFunc(group, func(e MemoryEntry) bool { return e.Classification == "Assumption" })
		last := group[len(group)-1]
		if hasAssumption && (last.Classification == "Verified fact" || last.Classification == "Lesson") {
			superseded := last
			superseded.Source = strings.Join(sources, "; ")
			preview.Proposals = append(preview.Proposals, ConsolidationProposal{
				Kind:             "supersession",
				Topic:            displayTopic,
				OldEntries:       group,
				ProposedEntry:    &superseded,
				PreservedSources: sources,
				Reason:           "Earlier assumption is superseded by a verified fact or lesson; retain prior provenance in history.",
				RequiresReview:   true,
			})
			continue
		}

		// Otherwise distinct claims on the same topic require human conflict resolution.
		preview.Proposals = append(preview.Proposals, ConsolidationProposal{
			Kind:             "conflict",
			Topic:            displayTopic,
			OldEntries:       group,
			ProposedEntry:    nil,
			PreservedSources: sources,
			Reason:           "Conflicting or distinct durable claims share this topic; explicit human review is required before editing.",
			RequiresReview:   true,
		})
	}

	preview.UnchangedCount = len(entries) - affected
	return preview
}

func collectPreservedSources(entries []MemoryEntry) []string {
	var sources []string
	for _, e := range entries {
		s := strings.TrimSpace(strings.TrimSuffix(e.Source, "."))
		if s != "" && !slices.Contains(sources, s) {
			sources = append(sources, s)
		}
	}
	return sources
}

func normalizeClaim(s string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")))
	return strings.Join(fields, " ")
}
