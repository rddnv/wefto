package workspace

import (
	"fmt"
	"strings"
)

// MemoryEntry represents a provenance-bearing durable lesson or fact in .wefto/memory.md.
type MemoryEntry struct {
	Classification string `json:"classification"`
	Topic          string `json:"topic"`
	Claim          string `json:"claim"`
	Source         string `json:"source"`
	ReviewTrigger  string `json:"review_trigger"`
}

type MemoryAddResult struct {
	Entry MemoryEntry `json:"entry"`
	Line  string      `json:"line"`
	Path  string      `json:"path"`
}

// NormalizeMemoryClass normalizes user-facing classification aliases to canonical names.
func NormalizeMemoryClass(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "verified fact", "verified-fact", "verified_fact":
		return "Verified fact", true
	case "assumption":
		return "Assumption", true
	case "lesson":
		return "Lesson", true
	default:
		return "", false
	}
}

// AddMemoryEntry validates and atomically appends a provenance-bearing durable
// memory entry to .wefto/memory.md while preserving all existing prose and entries.
func (w *Workspace) AddMemoryEntry(e MemoryEntry) (MemoryAddResult, error) {
	if class, ok := NormalizeMemoryClass(e.Classification); ok {
		e.Classification = class
	} else {
		return MemoryAddResult{}, fmt.Errorf("%w: memory classification must be Verified fact, Assumption, or Lesson", ErrArgument)
	}
	for _, field := range []string{e.Topic, e.Claim, e.Source, e.ReviewTrigger} {
		if strings.ContainsAny(field, "\r\n") {
			return MemoryAddResult{}, fmt.Errorf("%w: memory fields must be single-line text", ErrArgument)
		}
	}
	line, err := FormatMemoryEntry(e)
	if err != nil {
		return MemoryAddResult{}, fmt.Errorf("%w: %v", ErrArgument, err)
	}
	raw, stamp, err := w.inspect(MemoryPath)
	if err != nil {
		return MemoryAddResult{}, err
	}
	var next strings.Builder
	next.Write(raw)
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		next.WriteByte('\n')
	}
	next.WriteString(line)
	next.WriteByte('\n')
	if err := w.WriteMemory(stamp, []byte(next.String())); err != nil {
		return MemoryAddResult{}, err
	}
	parsed, _ := parseMemoryLine(line)
	return MemoryAddResult{
		Entry: parsed,
		Line:  line,
		Path:  MemoryPath,
	}, nil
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
		if entry, ok := parseMemoryLine(raw); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

func parseMemoryLine(raw string) (MemoryEntry, bool) {
	line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
	if !strings.HasPrefix(line, "- **") {
		return MemoryEntry{}, false
	}
	rest := strings.TrimPrefix(line, "- **")
	header, body, ok := strings.Cut(rest, "**")
	if !ok {
		return MemoryEntry{}, false
	}
	class, topic, ok := strings.Cut(header, "·")
	if !ok {
		return MemoryEntry{}, false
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
	return entry, true
}
