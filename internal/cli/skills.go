package cli

import (
	"fmt"
	"strings"

	"github.com/rddnv/wefto/internal/workspace"
)

const (
	skillHelpText             = "Usage:\n  wefto [--workspace DIR] [--json] skill list\n  wefto [--workspace DIR] [--json] skill activate --name NAME\n\nDiscover standard Agent Skills metadata and activate selected instructions on demand.\n"
	skillListHelpText         = "Usage:\n  wefto [--workspace DIR] [--json] skill list\n\nDiscover valid SKILL.md metadata inside workspace skill roots.\n"
	skillActivateHelpText     = "Usage:\n  wefto [--workspace DIR] [--json] skill activate --name NAME\n\nLoad a selected skill's instructions and reference paths as untrusted quoted data.\n"
	memoryHelpText            = "Usage:\n  wefto [--workspace DIR] [--json] memory add --class KIND --topic TEXT --claim TEXT --source REF --review TEXT\n  wefto [--workspace DIR] [--json] memory consolidate [--apply]\n\nAuthor durable provenance-bearing lessons or preview/apply safe consolidation on .wefto/memory.md.\n"
	memoryAddHelpText         = "Usage:\n  wefto [--workspace DIR] [--json] memory add --class KIND --topic TEXT --claim TEXT --source REF --review TEXT\n\nAtomically append a validated durable memory entry to .wefto/memory.md.\n"
	memoryConsolidateHelpText = "Usage:\n  wefto [--workspace DIR] [--json] memory consolidate [--apply]\n\nPreview provenance-preserving memory consolidation proposals, or apply safe non-conflicting merges with --apply.\n"
)

type memoryAddOptions struct {
	class  string
	topic  string
	claim  string
	source string
	review string
}

func parseSkill(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing skill subcommand. Use wefto skill --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid skill options. Use wefto skill --help."
		}
		opts.helpText = skillHelpText
		return opts, ""
	}
	switch args[0] {
	case "list":
		opts.command = "skill list"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = skillListHelpText
			return opts, ""
		}
		if len(rest) != 0 {
			return opts, "Invalid skill list options. Use wefto skill list --help."
		}
		return opts, ""
	case "activate":
		opts.command = "skill activate"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = skillActivateHelpText
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--name"})
		if msg != "" {
			return opts, msg
		}
		opts.skillName = vals["--name"]
		return opts, ""
	default:
		return opts, "Unknown skill subcommand. Use wefto skill --help."
	}
}

func parseMemory(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing memory subcommand. Use wefto memory --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid memory options. Use wefto memory --help."
		}
		opts.helpText = memoryHelpText
		return opts, ""
	}
	switch args[0] {
	case "add":
		opts.command = "memory add"
		rest := args[1:]
		if len(rest) == 1 && rest[0] == "--help" {
			opts.helpText = memoryAddHelpText
			return opts, ""
		}
		vals, msg := parseFlags(rest, []string{"--class", "--topic", "--claim", "--source", "--review"})
		if msg != "" {
			return opts, msg
		}
		opts.memoryEntry = memoryAddOptions{
			class:  vals["--class"],
			topic:  vals["--topic"],
			claim:  vals["--claim"],
			source: vals["--source"],
			review: vals["--review"],
		}
		return opts, ""
	case "consolidate":
		opts.command = "memory consolidate"
		rest := args[1:]
		switch {
		case len(rest) == 0:
			return opts, ""
		case len(rest) == 1 && rest[0] == "--apply":
			opts.applyMemory = true
			return opts, ""
		case len(rest) == 1 && rest[0] == "--help":
			opts.helpText = memoryConsolidateHelpText
			return opts, ""
		default:
			return opts, "Invalid memory consolidate options. Use wefto memory consolidate --help."
		}
	default:
		return opts, "Unknown memory subcommand. Use wefto memory --help."
	}
}

func runSkillList(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.DiscoverSkills()
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"skills":   res.Skills,
		"warnings": res.Warnings,
	}
	var out strings.Builder
	for _, s := range res.Skills {
		fmt.Fprintf(&out, "Skill %s (%s): %s\n", s.Name, s.Dir, s.Description)
	}
	if len(res.Skills) == 0 {
		fmt.Fprintln(&out, "No skills discovered.")
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(&out, "Warning: %s\n", w)
	}
	return data, out.String(), nil, 0
}

func runSkillActivate(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	act, err := w.ActivateSkill(opts.skillName)
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"name":            act.Name,
		"description":     act.Description,
		"dir":             act.Dir,
		"path":            act.Path,
		"trust_level":     act.TrustLevel,
		"instructions":    act.Instructions,
		"references":      act.References,
		"bundled_scripts": act.BundledScripts,
		"notice":          act.Notice,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Skill: %s (%s) [%s]\n", act.Name, act.Path, act.TrustLevel)
	fmt.Fprintf(&out, "Notice: %s\n\n", act.Notice)
	out.WriteString(act.Instructions)
	return data, out.String(), nil, 0
}

func runMemoryAdd(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	res, err := w.AddMemoryEntry(workspace.MemoryEntry{
		Classification: opts.memoryEntry.class,
		Topic:          opts.memoryEntry.topic,
		Claim:          opts.memoryEntry.claim,
		Source:         opts.memoryEntry.source,
		ReviewTrigger:  opts.memoryEntry.review,
	})
	if err != nil {
		f, exit := taskFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"entry": res.Entry,
		"line":  res.Line,
		"path":  res.Path,
	}
	return data, fmt.Sprintf("Recorded memory entry in %s:\n%s\n", res.Path, res.Line), nil, 0
}

func runMemoryConsolidate(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	preview, err := w.ConsolidateMemory(opts.applyMemory)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"total_entries":       preview.TotalEntries,
		"unchanged_count":     preview.UnchangedCount,
		"proposals":           preview.Proposals,
		"protected_preserved": preview.ProtectedPreserved,
		"applied":             preview.Applied,
		"applied_count":       preview.AppliedCount,
		"skipped_conflicts":   preview.SkippedConflicts,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Memory entries: %d (unchanged: %d, proposals: %d, applied: %t)\n", preview.TotalEntries, preview.UnchangedCount, len(preview.Proposals), preview.Applied)
	for _, p := range preview.Proposals {
		fmt.Fprintf(&out, "[%s] %s: %s (sources: %s)\n", p.Kind, p.Topic, p.Reason, strings.Join(p.PreservedSources, ", "))
	}
	return data, out.String(), nil, 0
}
