package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareUpdateCLI(t *testing.T) {
	_, candidate, err := captured(t, testSpec(), `[{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	config := `{"version":1,"outputs":[{"path":"data/catalog.json","source":"public","format":"json","fields":[{"name":"id","field":"id"},{"name":"capacity","field":"value"}]}]}`
	configPath := filepath.Join(root, "outputs.json")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	baseArgs := []string{"prepare-update", "--candidate", candidate, "--initial", "--root", root, "--baseline", "data/baseline.json", "--outputs", configPath}
	if err := Run(context.Background(), append(append([]string{}, baseArgs...), "--dry-run"), &stdout); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
		t.Fatal("dry run created output directory")
	}
	if !strings.Contains(stdout.String(), `"dry_run": true`) || !strings.Contains(stdout.String(), "data/catalog.json") {
		t.Fatal(stdout.String())
	}
	outputPath := filepath.Join(root, "github-output")
	stdout.Reset()
	if err := Run(context.Background(), append(append([]string{}, baseArgs...), "--github-output", outputPath), &stdout); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "data", "catalog.json"))
	if err != nil || !strings.Contains(string(raw), `"capacity": 2`) {
		t.Fatalf("projection: %s %v", raw, err)
	}
	githubRaw, err := os.ReadFile(outputPath)
	if err != nil || !strings.Contains(string(githubRaw), "paths<<DIFFLEAF_MANAGED_PATHS\n") || !strings.Contains(string(githubRaw), "data/catalog.json\n") {
		t.Fatalf("github paths: %s %v", githubRaw, err)
	}
	if err := Run(context.Background(), baseArgs, &stdout); err == nil {
		t.Fatal("initial must refuse an existing accepted baseline")
	}
}

func TestPrepareUpdateCLIProtectsSelectedFile(t *testing.T) {
	_, candidate, err := captured(t, testSpec(), `[{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	protected := filepath.Join(root, "selected-spec.json")
	if err := os.WriteFile(protected, []byte("selected configuration"), 0600); err != nil {
		t.Fatal(err)
	}
	config := `{"version":1,"outputs":[{"path":"selected-spec.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}]}`
	configPath := filepath.Join(root, "outputs.json")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	args := []string{"prepare-update", "--candidate", candidate, "--initial", "--root", root, "--baseline", "baseline.json", "--outputs", configPath, "--protect", protected}
	if err := Run(context.Background(), args, &stdout); err == nil {
		t.Fatal("protected config was accepted as a managed output")
	}
	raw, err := os.ReadFile(protected)
	if err != nil || string(raw) != "selected configuration" {
		t.Fatal("protected source was changed")
	}
	if _, err := os.Stat(filepath.Join(root, "baseline.json")); !os.IsNotExist(err) {
		t.Fatal("failed preparation wrote a baseline")
	}
}

func TestPrepareUpdateCLIProtectsSpecLocalInput(t *testing.T) {
	_, candidate, err := captured(t, testSpec(), `[{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	specPath := filepath.Join(root, "source.json")
	specRaw, _ := json.Marshal(testSpec())
	if err := os.WriteFile(specPath, specRaw, 0600); err != nil {
		t.Fatal(err)
	}
	inputPath := filepath.Join(root, "input.json")
	if err := os.WriteFile(inputPath, []byte("original local input"), 0600); err != nil {
		t.Fatal(err)
	}
	config := `{"version":1,"outputs":[{"path":"input.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}]}`
	if err := os.WriteFile(filepath.Join(root, "outputs.json"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	args := []string{"prepare-update", "--candidate", candidate, "--initial", "--root", root, "--baseline", "baseline.json", "--outputs", "outputs.json", "--spec", "source.json"}
	if err := Run(context.Background(), args, &stdout); err == nil {
		t.Fatal("source input was accepted as a managed output")
	}
	raw, err := os.ReadFile(inputPath)
	if err != nil || string(raw) != "original local input" {
		t.Fatal("source input was overwritten")
	}
}

func TestPrepareUpdateCLIRunnerOutputCannotCreateBaseline(t *testing.T) {
	_, candidate, err := captured(t, testSpec(), `[{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	baseline := filepath.Join(root, "baseline.json")
	var stdout bytes.Buffer
	args := []string{"prepare-update", "--candidate", candidate, "--initial", "--root", root, "--baseline", "baseline.json", "--github-output", baseline}
	if err := Run(context.Background(), args, &stdout); err == nil {
		t.Fatal("runner output was allowed to overlap the baseline")
	}
	if _, err := os.Stat(baseline); !os.IsNotExist(err) {
		t.Fatal("rejected runner output created a managed baseline")
	}
}

func TestPrepareRunnerOutputThroughAncestorAlias(t *testing.T) {
	_, candidate, err := captured(t, testSpec(), `[{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "checkout")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	for _, rel := range []string{"baseline.json", "new/sub/data.json"} {
		runner := filepath.Join(alias, "checkout", rel)
		args := []string{"prepare-update", "--initial", "--root", root, "--candidate", candidate, "--baseline", rel, "--github-output", runner}
		err := Run(context.Background(), args, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "overlaps protected input") {
			t.Fatalf("missing preflight rejection for %q: %v", rel, err)
		}
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
			t.Fatalf("preflight changed the worktree: %v, %v", entries, err)
		}
	}
}
