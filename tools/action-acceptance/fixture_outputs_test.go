package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

func TestCatalogOutputAssertionsRejectIncorrectFieldsAndRows(t *testing.T) {
	snapshot := dataset.Snapshot{Records: []dataset.Record{{SourceID: "city", Values: map[string]any{"stop_id": "S01", "name": "Central", "accessible": false}}}}
	jsonRaw := `[{"stop_id":"S01","name":"Central","accessible":false}]`
	csvRaw := "stop_id,name,accessible\nS01,Central,false\n"
	if err := verifyCatalogOutputs(snapshot, []byte(jsonRaw), []byte(csvRaw)); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][2]string{
		"missing bool":      {`[{"stop_id":"S01","name":"Central"}]`, csvRaw},
		"null bool":         {`[{"stop_id":"S01","name":"Central","accessible":null}]`, csvRaw},
		"wrong JSON value":  {strings.Replace(jsonRaw, "Central", "Other", 1), csvRaw},
		"extra JSON field":  {`[{"stop_id":"S01","name":"Central","accessible":false,"extra":1}]`, csvRaw},
		"trailing JSON":     {jsonRaw + " []", csvRaw},
		"wrong CSV bool":    {jsonRaw, strings.Replace(csvRaw, "false", "true", 1)},
		"wrong CSV columns": {jsonRaw, "stop_id,accessible,name\nS01,false,Central\n"},
		"extra CSV row":     {jsonRaw, csvRaw + "S02,River,false\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := verifyCatalogOutputs(snapshot, []byte(input[0]), []byte(input[1])); err == nil {
				t.Fatal("hosted assertion accepted an incorrect managed catalog")
			}
		})
	}
}

func TestChangedFixtureFilesUsesAcceptedBytesForInitialAndUpdates(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	git := func(args ...string) {
		t.Helper()
		args = append([]string{"-c", "user.name=Diffleaf local test", "-c", "user.email=diffleaf-test@example.invalid", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git: %s: %v", out, err)
		}
	}
	git("init", "--quiet")
	if err := os.Mkdir("acceptance", 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range acceptedFixturePaths {
		if err := os.WriteFile(filepath.FromSlash(path), []byte("accepted "+path+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "acceptance")
	git("commit", "--quiet", "-m", "synthetic accepted fixture")
	initial := map[string][]byte{"acceptance/initial.json": []byte("new initial baseline\n")}
	for _, path := range []string{"acceptance/catalog.json", "acceptance/catalog.csv"} {
		raw, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatal(err)
		}
		initial[path] = raw
	}
	got, err := changedFixtureFiles("HEAD", initial)
	if err != nil || strings.Join(got, ",") != "acceptance/initial.json" {
		t.Fatalf("initial PR must not require unchanged catalog files: %v %v", got, err)
	}
	changed := map[string][]byte{}
	for _, path := range acceptedFixturePaths {
		changed[path] = []byte("updated " + path + "\n")
	}
	got, err = changedFixtureFiles("HEAD", changed)
	if err != nil || strings.Join(got, ",") != "acceptance/baseline.json,acceptance/catalog.csv,acceptance/catalog.json" {
		t.Fatalf("update PR must include only baseline and both changed catalogs: %v %v", got, err)
	}
	hashes, err := fixtureGitHashes("HEAD")
	if err != nil || len(hashes) != 3 {
		t.Fatalf("accepted catalog state not recorded: %v %v", hashes, err)
	}
}

func TestHostedFixtureWorkflowConfiguresOutputsAndRestoresAcceptedFiles(t *testing.T) {
	raw, err := os.ReadFile("testdata/dataset-action-acceptance.yml")
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(raw)
	if strings.Count(workflow, "          output-config: acceptance/outputs.json") != 8 {
		t.Fatal("every hosted fixture Action invocation must configure JSON/CSV outputs")
	}
	for _, pair := range [][2]string{{"Assert create", "Exercise repeat"}, {"Assert repeat", "Exercise failed"}} {
		start, end := strings.Index(workflow, "      - name: "+pair[0]), strings.Index(workflow, "      - name: "+pair[1])
		if start < 0 || end <= start || !strings.Contains(workflow[start:end], "git restore --source=HEAD --worktree -- acceptance/baseline.json acceptance/catalog.json acceptance/catalog.csv") {
			t.Fatalf("acceptance must restore accepted files between %s and %s", pair[0], pair[1])
		}
	}
	if !strings.Contains(workflow, "vars.DIFFLEAF_ACCEPTANCE_REPOSITORY == 'true'") {
		t.Fatal("synthetic hosted mutations lost their designated-repository guard")
	}
}
