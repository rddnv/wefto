package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/rddnv/wefto/internal/eval"
)

const (
	evalHelpText          = "Usage:\n  wefto [--workspace DIR] [--json] eval aggregate --input FILE [--threshold N]\n\nAggregate pinned evaluation trial records deterministically offline.\n"
	evalAggregateHelpText = "Usage:\n  wefto [--workspace DIR] [--json] eval aggregate --input FILE [--threshold N]\n\nCompute deterministic software outcomes, separate agent scores, disagreements, and limitations from a JSON trial array.\n"
)

type evalOptions struct {
	inputPath string
	threshold float64
}

func parseEval(opts options, args []string) (options, string) {
	if len(args) == 0 {
		return opts, "Missing eval subcommand. Use wefto eval --help."
	}
	if args[0] == "--help" {
		if len(args) != 1 {
			return opts, "Invalid eval options. Use wefto eval --help."
		}
		opts.helpText = evalHelpText
		return opts, ""
	}
	if args[0] != "aggregate" {
		return opts, "Unknown eval subcommand. Use wefto eval --help."
	}
	opts.command = "eval aggregate"
	rest := args[1:]
	if len(rest) == 1 && rest[0] == "--help" {
		opts.helpText = evalAggregateHelpText
		return opts, ""
	}
	vals, _, msg := parseFlagsWithExtras(rest, []string{"--input"}, []string{"--threshold"}, nil)
	if msg != "" {
		return opts, msg
	}
	threshold := 0.2
	if raw, ok := vals["--threshold"]; ok {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			return opts, "The threshold option requires a non-negative number."
		}
		threshold = v
	}
	opts.eval = evalOptions{
		inputPath: vals["--input"],
		threshold: threshold,
	}
	return opts, ""
}

func runEvalAggregate(opts options) (map[string]any, string, *failure, int) {
	raw, err := os.ReadFile(opts.eval.inputPath)
	if err != nil {
		return nil, "", &failure{"workspace_error", "Unable to read evaluation trials input file."}, 3
	}
	if err := checkJSONDuplicateKeys(raw); err != nil {
		return nil, "", &failure{"usage_error", "Evaluation trials JSON is malformed or contains duplicate keys."}, 2
	}
	var trials []eval.TrialRecord
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&trials); err != nil {
		return nil, "", &failure{"usage_error", "Evaluation trials input must be a valid JSON array of trial records."}, 2
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, "", &failure{"usage_error", "Evaluation trials JSON contains trailing data."}, 2
	}

	report, err := eval.AggregateTrials(trials, opts.eval.threshold)
	if err != nil {
		if errors.Is(err, eval.ErrInvalidRecord) {
			return nil, "", &failure{"usage_error", err.Error()}, 2
		}
		return nil, "", &failure{"operational_error", "Unable to aggregate evaluation trials."}, 1
	}

	data := map[string]any{
		"schema_version": report.SchemaVersion,
		"fixtures":       report.Fixtures,
		"total_trials":   report.TotalTrials,
		"conditions":     report.Conditions,
		"disagreements":  report.Disagreements,
		"limitations":    report.Limitations,
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Total trials: %d (fixtures: %s)\n", report.TotalTrials, strings.Join(report.Fixtures, ", "))
	for _, c := range report.Conditions {
		mean := "n/a"
		if c.MeanAgentScore != nil {
			mean = fmt.Sprintf("%.4f", *c.MeanAgentScore)
		}
		fmt.Fprintf(&out, "Condition %s: total=%d software_passed=%d failed=%d incomplete=%d scored=%d missing=%d mean_score=%s\n",
			c.Condition, c.TotalTrials, c.SoftwarePassed, c.SoftwareFailed, c.SoftwareIncomplete, c.ScoredTrials, c.MissingAgentScores, mean)
	}
	fmt.Fprintf(&out, "Disagreements: %d\n", len(report.Disagreements))
	for _, lim := range report.Limitations {
		fmt.Fprintf(&out, "Limitation: %s\n", lim)
	}
	return data, out.String(), nil, 0
}

func checkJSONDuplicateKeys(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	return walkJSONTokens(dec)
}

func walkJSONTokens(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			kTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := kTok.(string)
			if !ok {
				return errors.New("expected string key")
			}
			if seen[key] {
				return fmt.Errorf("duplicate JSON key %q", key)
			}
			seen[key] = true
			if err := walkJSONTokens(dec); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := walkJSONTokens(dec); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	}
	return nil
}
