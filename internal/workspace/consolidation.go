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
}

// PreviewMemoryConsolidation inspects .wefto/memory.md read-only and proposes
// traceable deduplications, supersessions, and conflicts for human review
// without mutating files or dropping provenance.
func (w *Workspace) PreviewMemoryConsolidation() (MemoryConsolidationPreview, error) {
	records, err := w.ReadRecords()
	if err != nil {
		return MemoryConsolidationPreview{}, err
	}
	return BuildMemoryConsolidationPreview(records.Memory), nil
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
