package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

// Exercise the spec and output mapping selected by the consumer workflow.
// Replace only the remote transport with a local Models.dev-shaped response.
func TestConsumerWorkflowProjectsLiveModelSource(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := os.ReadFile(filepath.Join(root, "examples/datasets/update-workflow.yml"))
	if err != nil {
		t.Fatal(err)
	}
	input := func(key string) string {
		t.Helper()
		for _, line := range strings.Split(string(workflow), "\n") {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), key+": "); ok {
				return filepath.Join(root, filepath.FromSlash(value))
			}
		}
		t.Fatalf("missing workflow input %s", key)
		return ""
	}
	spec, err := dataset.ReadSpec(input("spec"))
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Sources) != 1 || spec.Sources[0].URL != "https://models.dev/api.json" {
		t.Fatal("expected the live Models.dev source")
	}
	dir := t.TempDir()
	spec.Sources[0].URL, spec.Sources[0].File = "", "response.json"
	if err := writeJSON(filepath.Join(dir, "spec.json"), spec); err != nil {
		t.Fatal(err)
	}
	response := `{"anthropic":{"models":{"fixture":{"name":"Synthetic","limit":{"context":12345},"tool_call":true}}}}`
	if err := os.WriteFile(filepath.Join(dir, "response.json"), []byte(response), 0600); err != nil {
		t.Fatal(err)
	}
	candidate := filepath.Join(dir, "candidate")
	if _, err := dataset.Capture(context.Background(), filepath.Join(dir, "spec.json"), candidate); err != nil {
		t.Fatal(err)
	}
	if _, err := dataset.PrepareUpdate(dataset.PrepareOptions{
		Root: dir, Candidate: candidate, Baseline: "baseline.json", Outputs: input("output-config"),
	}); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := readJSON(filepath.Join(dir, "catalog/models.json"), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["id"] != "fixture" || rows[0]["context_window"] != float64(12345) || rows[0]["tool_call"] != true {
		t.Fatalf("unexpected projected catalog: %v", rows)
	}
}
