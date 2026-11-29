package workspace

import (
	"fmt"
	"strings"
)

// MemoryEntry represents a provenance-bearing durable lesson or fact in .wefto/memory.md.
type MemoryEntry struct {
	Classification string
	Topic          string
	Claim          string
	Source         string
	ReviewTrigger  string
}

// FormatMemoryEntry renders a single durable memory bullet following the
// repository convention: "- **<Classification> · <Topic>.** <Claim> Source: <Source>. Review: <ReviewTrigger>."
func FormatMemoryEntry(e MemoryEntry) (string, error) {
	class := strings.TrimSpace(e.Classification)
	topic := strings.TrimSpace(e.Topic)
	claim := strings.TrimSpace(e.Claim)
	source := strings.TrimSpace(e.Source)
	trigger := strings.TrimSpace(e.ReviewTrigger)
	switch class {
	case "Verified fact", "Assumption", "Lesson":
	default:
		return "", invalid("memory classification must be Verified fact, Assumption, or Lesson")
	}
	if topic == "" || claim == "" || source == "" || trigger == "" {
		return "", invalid("memory entry requires topic, claim, source, and review trigger")
	}
	if !strings.HasSuffix(claim, ".") {
		claim += "."
	}
	if !strings.HasSuffix(source, ".") {
		source += "."
	}
	if !strings.HasSuffix(trigger, ".") {
		trigger += "."
	}
	return fmt.Sprintf("- **%s · %s.** %s Source: %s Review: %s", class, topic, claim, source, trigger), nil
}

// ParseMemoryEntries extracts structured bullet entries from a memory Markdown document.
func ParseMemoryEntries(markdown string) []MemoryEntry {
	var entries []MemoryEntry
	for _, raw := range strings.Split(markdown, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if !strings.HasPrefix(line, "- **") {
			continue
		}
		rest := strings.TrimPrefix(line, "- **")
		header, body, ok := strings.Cut(rest, "**")
		if !ok {
			continue
		}
		class, topic, ok := strings.Cut(header, "·")
		if !ok {
			continue
		}
		entry := MemoryEntry{
			Classification: strings.TrimSpace(class),
			Topic:          strings.TrimSuffix(strings.TrimSpace(topic), "."),
			Claim:          strings.TrimSpace(body),
		}
		if claim, afterSource, found := strings.Cut(entry.Claim, "Source:"); found {
			entry.Claim = strings.TrimSpace(claim)
			if source, trigger, hasTrigger := strings.Cut(afterSource, "Review:"); hasTrigger {
				entry.Source = strings.TrimSpace(source)
				entry.ReviewTrigger = strings.TrimSpace(trigger)
			} else {
				entry.Source = strings.TrimSpace(afterSource)
			}
		}
		entries = append(entries, entry)
	}
	return entries
}
