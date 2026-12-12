package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

// Run the actual Action scripts, so status/output regressions are caught without
// pretending that a local shell can validate GitHub's permission or PR APIs.
func actionScript(t *testing.T, id string) string {
	t.Helper()
	raw, err := os.ReadFile("../../action.yml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	found, collecting := false, false
	var script []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "id: "+id {
			found = true
		}
		if found && line == "      run: |" {
			collecting = true
			continue
		}
		if collecting {
			if line != "" && !strings.HasPrefix(line, "        ") {
				break
			}
			script = append(script, strings.TrimPrefix(line, "        "))
		}
	}
	if len(script) == 0 {
		t.Fatalf("no multiline run block for Action step %s", id)
	}
	return strings.Join(script, "\n")
}

func bash(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		// PATH's bash.exe can be WSL; use the shell shipped with Git instead.
		git, err := exec.LookPath("git")
		if err == nil {
			candidate := filepath.Join(filepath.Dir(git), "..", "bin", "bash.exe")
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
		t.Skip("Action shell regression tests require Git Bash on Windows")
	}
	path, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("Action shell regression tests require bash")
	}
	return path
}

func runScript(t *testing.T, shell, script string, env map[string]string) (map[string]string, error) {
	t.Helper()
	dir := t.TempDir()
	// pwd supplies a native POSIX path under Git Bash as well as Linux/macOS.
	cmd := exec.Command(shell, "--noprofile", "--norc", "-c", "export GITHUB_OUTPUT=\"$(pwd)/output\"\n"+script)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("shell: %s", output)
	}
	raw, readErr := os.ReadFile(filepath.Join(dir, "output"))
	if readErr != nil && err == nil {
		t.Fatal(readErr)
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			values[key] = value
		}
	}
	return values, err
}

func TestActionFailClosed(t *testing.T) {
	shell, script := bash(t), actionScript(t, "result")
	cases := []struct {
		name     string
		override map[string]string
		blocked  bool
	}{
		{"read-only", nil, false},
		{"unchanged", map[string]string{"CHANGED": "false", "CREATE_PR": "true", "PREPARE": "skipped"}, false},
		{"published", map[string]string{"CREATE_PR": "true", "PREPARE": "success", "GUARD": "success", "PR": "success"}, false},
		{"prepare-failed", map[string]string{"CREATE_PR": "true", "PREPARE": "failure"}, true},
		{"read-only-projection-failed", map[string]string{"PREPARE": "failure"}, true},
		{"read-only-projection-skipped", map[string]string{"PREPARE": "skipped"}, true},
		{"staged-files-guard-failed", map[string]string{"CREATE_PR": "true", "GUARD": "failure", "PR": "success"}, true},
		{"permission-denied", map[string]string{"CREATE_PR": "true", "PREPARE": "success", "GUARD": "success", "PR": "failure"}, true},
		{"pr-skipped", map[string]string{"CREATE_PR": "true", "PREPARE": "success", "GUARD": "success"}, true},
	}
	for _, stage := range []string{"BASELINE", "CAPTURE", "DIFF", "REPORT", "ARTIFACT"} {
		for _, status := range []string{"failure", "skipped", "cancelled", ""} {
			cases = append(cases, struct {
				name     string
				override map[string]string
				blocked  bool
			}{stage + "-" + status, map[string]string{stage: status}, true})
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"BASELINE": "success", "CAPTURE": "success", "DIFF": "success", "REPORT": "success", "ARTIFACT": "success", "PREPARE": "success", "GUARD": "skipped", "PR": "skipped", "CREATE_PR": "false", "CHANGED": "true"}
			for key, value := range tc.override {
				env[key] = value
			}
			out, err := runScript(t, shell, script, env)
			if (err != nil) != tc.blocked || out["blocked"] != map[bool]string{true: "true", false: "false"}[tc.blocked] {
				t.Fatalf("blocked=%v, outputs=%v, error=%v", tc.blocked, out, err)
			}
			want := env["CHANGED"]
			if tc.blocked {
				want = "false"
			}
			if out["changed"] != want {
				t.Fatalf("changed=%q, want %q", out["changed"], want)
			}
		})
	}
}

func TestActionIsolatesInvocationsAndRejectsUnsafePaths(t *testing.T) {
	shell := bash(t)
	script := "export GITHUB_WORKSPACE=\"$(pwd)\" RUNNER_TEMP=\"$(pwd)\"\n" + actionScript(t, "paths")
	env := map[string]string{"SPEC": "examples/spec.json", "BASELINE": "datasets/baseline.json", "CREATE_PR": "false", "OUTPUT_CONFIG": ""}
	first, err := runScript(t, shell, script, env)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runScript(t, shell, script, env)
	if err != nil {
		t.Fatal(err)
	}
	if first["invocation"] == "" || first["invocation"] == second["invocation"] || first["work"] == second["work"] || first["branch"] != second["branch"] || first["key"] != second["key"] {
		t.Fatalf("invocations must isolate artifacts but reuse PR branch: %v, %v", first, second)
	}
	for _, path := range []string{"../outside.json", "/absolute.json", "-option.json", "data/$(echo unsafe).json", "data/a\nb.json"} {
		env["BASELINE"] = path
		if _, err := runScript(t, shell, script, env); err == nil {
			t.Fatalf("accepted unsafe baseline %q", path)
		}
	}
	env["BASELINE"] = "datasets/baseline.json"
	for _, path := range []string{"../outputs.json", "/outputs.json", "examples/spec.json", "datasets/baseline.json", "a\nb.json"} {
		env["OUTPUT_CONFIG"] = path
		if _, err := runScript(t, shell, script, env); err == nil {
			t.Fatalf("accepted unsafe output config %q", path)
		}
	}
}

func TestActionRefusesWriteModeOnPullRequests(t *testing.T) {
	shell := bash(t)
	script := "export GITHUB_WORKSPACE=\"$(pwd)\" RUNNER_TEMP=\"$(pwd)\"\n" + actionScript(t, "paths")
	env := map[string]string{"SPEC": "examples/spec.json", "BASELINE": "datasets/baseline.json", "CREATE_PR": "true", "OUTPUT_CONFIG": ""}
	for _, event := range []string{"pull_request", "pull_request_target", "pull_request_review", "workflow_dispatch", "schedule"} {
		env["GITHUB_EVENT_NAME"] = event
		_, err := runScript(t, shell, script, env)
		if (err != nil) != strings.HasPrefix(event, "pull_request") {
			t.Fatalf("write mode on %s returned %v", event, err)
		}
	}
}

func TestAcceptanceFixtures(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "examples", "datasets", "transit")
	if err := os.MkdirAll(dest, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"spec.json", "stops.csv", "stops-updated.csv"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "examples", "datasets", "transit", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dest, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	if err := seed(); err != nil {
		t.Fatal(err)
	}
	baseline, err := dataset.Verify(".cache/seed-package")
	if err != nil {
		t.Fatal(err)
	}
	jsonCatalog, err := os.ReadFile("acceptance/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	csvCatalog, err := os.ReadFile("acceptance/catalog.csv")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyCatalogOutputs(baseline, jsonCatalog, csvCatalog); err != nil {
		t.Fatal(err)
	}
	var outputs dataset.OutputConfig
	if err := readJSON("acceptance/outputs.json", &outputs); err != nil || len(outputs.Outputs) != 2 {
		t.Fatalf("seed did not create both managed outputs: %+v %v", outputs, err)
	}
	for _, tc := range []struct {
		name                    string
		valid, changed, blocked bool
	}{
		{"spec", true, false, false},
		{"updated", true, true, false},
		{"rules", true, true, true},
		{"invalid", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(".cache", tc.name)
			snapshot, err := dataset.Capture(context.Background(), "acceptance/"+tc.name+".json", path)
			if (err == nil) != tc.valid {
				t.Fatalf("capture validity: %v", err)
			}
			verified, err := dataset.Verify(path)
			if err != nil || verified.DataHash != snapshot.DataHash || verified.Quality.Valid != tc.valid {
				t.Fatalf("candidate replay: %v", err)
			}
			diff, err := dataset.Compare(baseline, verified)
			if err != nil || diff.Blocked != tc.blocked || (len(diff.Changes) != 0) != tc.changed {
				t.Fatalf("comparison: %+v, %v", diff, err)
			}
		})
	}
	beforeCatalog := append([]byte(nil), jsonCatalog...)
	if paths, err := dataset.PrepareUpdate(dataset.PrepareOptions{Root: ".", Candidate: ".cache/updated", Before: "acceptance/baseline.json", Baseline: "acceptance/baseline.json", Outputs: "acceptance/outputs.json"}); err != nil || len(paths) != 3 {
		t.Fatalf("fixture update did not prepare baseline plus both catalogs: %v %v", paths, err)
	}
	updated, err := dataset.Verify(".cache/updated")
	if err != nil {
		t.Fatal(err)
	}
	jsonCatalog, err = os.ReadFile("acceptance/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	csvCatalog, err = os.ReadFile("acceptance/catalog.csv")
	if err != nil {
		t.Fatal(err)
	}
	if string(jsonCatalog) == string(beforeCatalog) {
		t.Fatal("fixture JSON catalog did not change")
	}
	if err := verifyCatalogOutputs(updated, jsonCatalog, csvCatalog); err != nil {
		t.Fatal(err)
	}
	if err := seed(); err == nil {
		t.Fatal("seed must not overwrite accepted fixture state")
	}
}
