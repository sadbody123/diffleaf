package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

// Execute the actual composite prepare script with the actual Go binary.
// This checks working-tree behavior, not GitHub's permission or PR APIs.
func TestActionManagedPreparation(t *testing.T) {
	shell := bash(t)
	buildDir := t.TempDir()
	binary := filepath.Join(buildDir, "diffleaf")
	build := exec.Command("go", "build", "-o", binary, "./cmd/diffleaf")
	build.Dir = filepath.Join("..", "..")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("CLI build: %v\n%s", err, output)
	}
	for _, tc := range []struct {
		name, createPR string
		invalid, drift bool
	}{
		{name: "read-only", createPR: "false"},
		{name: "write-json-and-csv", createPR: "true"},
		{name: "invalid-output-config", createPR: "true", invalid: true},
		{name: "baseline-drift", createPR: "true", drift: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, root := t.TempDir(), t.TempDir()
			copyBinary, err := os.ReadFile(binary)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(work, "diffleaf"), copyBinary, 0755); err != nil {
				t.Fatal(err)
			}
			demo := filepath.Join(work, "demo")
			if err := dataset.Demo(context.Background(), demo); err != nil {
				t.Fatal(err)
			}
			if err := os.CopyFS(filepath.Join(work, "candidate"), os.DirFS(filepath.Join(demo, "after"))); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(filepath.Join(demo, "before", "snapshot.json"))
			if err != nil {
				t.Fatal(err)
			}
			baseline := before
			if tc.drift {
				baseline = append(append([]byte{}, before...), '\n')
			}
			specBytes, err := os.ReadFile(filepath.Join(demo, "after-input", "spec.json"))
			if err != nil {
				t.Fatal(err)
			}
			for path, raw := range map[string][]byte{
				filepath.Join(work, "baseline.json"): before,
				filepath.Join(root, "baseline.json"): baseline,
				filepath.Join(root, "spec.json"):     specBytes,
				filepath.Join(root, "catalog.json"):  []byte("existing JSON catalog"),
				filepath.Join(root, "catalog.csv"):   []byte("existing CSV catalog"),
			} {
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			source := "catalog"
			if tc.invalid {
				source = "missing-source"
			}
			config := `{"version":1,"outputs":[{"path":"catalog.json","source":"` + source + `","format":"json","fields":[{"name":"id","field":"id"},{"name":"capacity","field":"context"}]},{"path":"catalog.csv","source":"catalog","format":"csv","fields":[{"name":"id","field":"id"},{"name":"capacity","field":"context"}]}]}`
			if err := os.WriteFile(filepath.Join(root, "outputs.json"), []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			outputPath := filepath.Join(work, "github-output")
			cmd := exec.Command(shell, "--noprofile", "--norc", "-c", actionScript(t, "prepare"))
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "WORK="+filepath.ToSlash(work), "GITHUB_WORKSPACE="+filepath.ToSlash(root), "GITHUB_OUTPUT="+filepath.ToSlash(outputPath), "SPEC=spec.json", "BASELINE=baseline.json", "OUTPUT_CONFIG=outputs.json", "CREATE_PR="+tc.createPR)
			output, runErr := cmd.CombinedOutput()
			if (runErr != nil) != (tc.invalid || tc.drift) {
				t.Fatalf("prepare error=%v\n%s", runErr, output)
			}
			newBaseline, err := os.ReadFile(filepath.Join(root, "baseline.json"))
			if err != nil {
				t.Fatal(err)
			}
			jsonData, _ := os.ReadFile(filepath.Join(root, "catalog.json"))
			csvData, _ := os.ReadFile(filepath.Join(root, "catalog.csv"))
			writes := tc.createPR == "true" && !tc.invalid && !tc.drift
			if !writes {
				if !bytes.Equal(newBaseline, baseline) || string(jsonData) != "existing JSON catalog" || string(csvData) != "existing CSV catalog" {
					t.Fatal("read-only or rejected preparation changed files")
				}
				return
			}
			var rows []map[string]any
			if err := json.Unmarshal(jsonData, &rows); err != nil || len(rows) != 2 || rows[0]["capacity"] != float64(64000) {
				t.Fatalf("JSON output: %s %v", jsonData, err)
			}
			if string(csvData) != "id,capacity\natlas,64000\nnova,128000\n" {
				t.Fatalf("CSV output: %s", csvData)
			}
			after, _ := os.ReadFile(filepath.Join(work, "candidate", "snapshot.json"))
			if !bytes.Equal(newBaseline, after) {
				t.Fatal("baseline differs from verified candidate")
			}
			paths, err := os.ReadFile(outputPath)
			if err != nil || !strings.Contains(string(paths), "catalog.json\n") || !strings.Contains(string(paths), "catalog.csv\n") || !strings.Contains(string(paths), "baseline.json\n") {
				t.Fatalf("managed allowlist: %s %v", paths, err)
			}
		})
	}
}

func TestActionRefusesUnrelatedIndex(t *testing.T) {
	shell := bash(t)
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	runGit("init", "--quiet")
	if err := os.WriteFile(filepath.Join(dir, "managed.json"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	guard := func() error {
		cmd := exec.Command(shell, "--noprofile", "--norc", "-c", actionScript(t, "guard"))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "MANAGED_PATHS=managed.json")
		return cmd.Run()
	}
	if err := guard(); err != nil {
		t.Fatal("empty index rejected", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("unrelated staged change"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "--", "unrelated.txt")
	if err := guard(); err == nil {
		t.Fatal("pre-staged unrelated file was allowed into PR preparation")
	}
	// The guard must preserve the user's index rather than resetting it.
	cmd := exec.Command("git", "diff", "--cached", "--name-only")
	cmd.Dir = dir
	raw, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(raw)) != "unrelated.txt" {
		t.Fatalf("guard changed the index: %s %v", raw, err)
	}
}

func TestActionRefusesIgnoredOutput(t *testing.T) {
	shell := bash(t)
	dir := t.TempDir()
	for name, raw := range map[string]string{".gitignore": "ignored.json\n", "ignored.json": "[]\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	init := exec.Command("git", "init", "--quiet")
	init.Dir = dir
	if output, err := init.CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, output)
	}
	guard := exec.Command(shell, "--noprofile", "--norc", "-c", actionScript(t, "guard"))
	guard.Dir = dir
	guard.Env = append(os.Environ(), "MANAGED_PATHS=ignored.json")
	if output, err := guard.CombinedOutput(); err == nil {
		t.Fatalf("ignored data file could silently be left out of the PR: %s", output)
	}
	index := exec.Command("git", "diff", "--cached", "--quiet")
	index.Dir = dir
	if err := index.Run(); err != nil {
		t.Fatal("dry-run guard modified the index", err)
	}
}
