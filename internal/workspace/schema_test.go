package workspace

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestBootstrapRecords(t *testing.T) {
	config := fixture(t, ConfigPath)
	state := fixture(t, StatePath)
	manifest := fixture(t, ManifestPath)
	if _, err := parseConfig(config, true); err != nil {
		t.Fatal(err)
	}
	if _, err := parseState(state, true); err != nil {
		t.Fatal(err)
	}
	if _, err := parseManifest(manifest, true); err != nil {
		t.Fatal(err)
	}
	if policies, err := os.ReadFile("../../" + PoliciesPath); err == nil {
		if _, err := ParsePolicies(policies); err != nil {
			t.Fatal(err)
		}
	}
	w, err := Open("../..")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Doctor(); err != nil {
		t.Fatalf("self-hosted repository doctor failed: %v", err)
	}
}

func TestSchemaRejections(t *testing.T) {
	config := string(fixture(t, ConfigPath))
	state := string(fixture(t, StatePath))
	manifest := string(fixture(t, ManifestPath))
	tests := []struct {
		name, data string
		parse      func([]byte) error
		want       error
	}{
		{"future config", strings.Replace(config, "schema_version: 1", "schema_version: 2", 1), configError, ErrVersion},
		{"nested duplicate", strings.Replace(config, "stack_overrides: {}", "stack_overrides: {languages: [], languages: []}", 1), configError, ErrInvalid},
		{"yaml anchor", config + "extra: &anchor []\n", configError, ErrInvalid},
		{"yaml alias", config + "extra: *anchor\n", configError, ErrInvalid},
		{"yaml merge", config + "extra: {<<: {x: y}}\n", configError, ErrInvalid},
		{"yaml tag", config + "extra: !private text\n", configError, ErrInvalid},
		{"yaml trailing document", config + "---\n{}\n", configError, ErrInvalid},
		{"yaml wrong type", strings.Replace(config, "stack_overrides: {}", "stack_overrides: null", 1), configError, ErrInvalid},
		{"future state", strings.Replace(state, "\"schema_version\": 1", "\"schema_version\": 2", 1), stateError, ErrVersion},
		{"json nested duplicate", strings.Replace(state, "\"id\": \"foundation\",", "\"id\": \"foundation\", \"id\": \"foundation\",", 1), stateError, ErrInvalid},
		{"json truncation", state[:len(state)/2], stateError, ErrInvalid},
		{"json trailing record", state + "{}", stateError, ErrInvalid},
		{"json nullable missing", `{"schema_version":1,"revision":1,"active_task":null,"tasks":[],"next_batch":null}`, stateError, ErrInvalid},
		{"json case mismatch", strings.Replace(state, "\"revision\"", "\"Revision\"", 1), stateError, ErrInvalid},
		{"json null revision", strings.Replace(state, "\"revision\":", "\"revision\":null,\"ignored_revision\":", 1), stateError, ErrInvalid},
		{"manifest traversal", strings.Replace(manifest, "README.md", "../README.md", 1), manifestError, ErrInvalid},
		{"unknown ownership", strings.Replace(manifest, "\"project\"", "\"other\"", 1), manifestError, ErrInvalid},
		{"unknown format", strings.Replace(manifest, "\"memory\": 1", "\"memory\": 2", 1), manifestError, ErrVersion},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.parse([]byte(test.data)); !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}

func TestUnknownSchemaKeysAreReadOnly(t *testing.T) {
	state := []byte(strings.Replace(string(fixture(t, StatePath)), "\"id\": \"foundation\",", "\"id\": \"foundation\", \"extra\": {\"new\": true},", 1))
	if _, err := ParseState(state); err != nil {
		t.Fatal(err)
	}
	if _, err := parseState(state, true); !errors.Is(err, ErrUnknown) {
		t.Fatalf("strict state: %v", err)
	}
	config := append(fixture(t, ConfigPath), []byte("extra: {flag: true}\n")...)
	if _, err := ParseConfig(config); err != nil {
		t.Fatal(err)
	}
	if _, err := parseConfig(config, true); !errors.Is(err, ErrUnknown) {
		t.Fatalf("strict config: %v", err)
	}
}

func fixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../" + path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func configError(data []byte) error   { _, err := ParseConfig(data); return err }
func stateError(data []byte) error    { _, err := ParseState(data); return err }
func manifestError(data []byte) error { _, err := ParseManifest(data); return err }
