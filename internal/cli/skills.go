package cli

import (
	"fmt"
	"strings"
)

const (
	skillHelpText             = "Usage:\n  wefto [--workspace DIR] [--json] skill list\n  wefto [--workspace DIR] [--json] skill activate --name NAME\n\nDiscover standard Agent Skills metadata and activate selected instructions on demand.\n"
	skillListHelpText         = "Usage:\n  wefto [--workspace DIR] [--json] skill list\n\nDiscover valid SKILL.md metadata inside workspace skill roots.\n"
	skillActivateHelpText     = "Usage:\n  wefto [--workspace DIR] [--json] skill activate --name NAME\n\nLoad a selected skill's instructions and reference paths as untrusted quoted data.\n"
	memoryHelpText            = "Usage:\n  wefto [--workspace DIR] [--json] memory consolidate\n\nPreview traceable deduplication, supersession, and conflict proposals for .wefto/memory.md.\n"
	memoryConsolidateHelpText = "Usage:\n  wefto [--workspace DIR] [--json] memory consolidate\n\nPreview provenance-preserving memory consolidation proposals without modifying files.\n"
)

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
	if args[0] != "consolidate" {
		return opts, "Unknown memory subcommand. Use wefto memory --help."
	}
	opts.command = "memory consolidate"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = memoryConsolidateHelpText
		return opts, ""
	}
	if len(rest) != 0 {
		return opts, "Invalid memory consolidate options. Use wefto memory consolidate --help."
	}
	return opts, ""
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

func runMemoryConsolidate(opts options) (map[string]any, string, *failure, int) {
	w, err := discoverWorkspace(opts)
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	defer w.Close()

	preview, err := w.PreviewMemoryConsolidation()
	if err != nil {
		f, exit := workspaceFailure(err)
		return nil, "", f, exit
	}
	data := map[string]any{
		"total_entries":       preview.TotalEntries,
		"unchanged_count":     preview.UnchangedCount,
		"proposals":           preview.Proposals,
		"protected_preserved": preview.ProtectedPreserved,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Memory entries: %d (unchanged: %d, proposals: %d)\n", preview.TotalEntries, preview.UnchangedCount, len(preview.Proposals))
	for _, p := range preview.Proposals {
		fmt.Fprintf(&out, "[%s] %s: %s (sources: %s)\n", p.Kind, p.Topic, p.Reason, strings.Join(p.PreservedSources, ", "))
	}
	return data, out.String(), nil, 0
}
