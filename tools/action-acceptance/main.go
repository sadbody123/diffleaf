// Hosted acceptance helper. Mutations are limited to local synthetic fixtures;
// GitHub assertions use read-only gh api calls. The Action under test creates PRs.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/sadbody123/diffleaf/internal/dataset"
)

type pullRequest struct {
	Number  int                       `json:"number"`
	State   string                    `json:"state"`
	Head    struct{ Ref, SHA string } `json:"head"`
	Base    struct{ Ref string }      `json:"base"`
	HTMLURL string                    `json:"html_url"`
}

var acceptedFixturePaths = []string{"acceptance/baseline.json", "acceptance/catalog.json", "acceptance/catalog.csv"}

type acceptanceState struct {
	DefaultSHA    string            `json:"default_sha"`
	PRs           []pullRequest     `json:"prs"`
	AcceptedFiles map[string]string `json:"accepted_files"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: action-acceptance seed|begin|no-change|read-only|create|repeat|failed|rules|initial|denied")
	}
	mode := os.Args[1]
	if mode == "seed" {
		return seed()
	}
	repo := os.Getenv("GITHUB_REPOSITORY")
	if repo == "" {
		return errors.New("GITHUB_REPOSITORY is required")
	}
	branch := os.Getenv("DEFAULT_BRANCH")
	if branch == "" {
		return errors.New("DEFAULT_BRANCH is required")
	}
	statePath := filepath.Join(os.Getenv("RUNNER_TEMP"), "diffleaf-acceptance-state.json")
	if mode == "begin" {
		var ref struct {
			SHA string `json:"sha"`
		}
		if err := api(repo, "/commits/"+branch, &ref); err != nil {
			return err
		}
		prs, err := openPRs(repo)
		if err != nil {
			return err
		}
		accepted, err := fixtureGitHashes(ref.SHA)
		if err != nil {
			return err
		}
		return writeJSON(statePath, acceptanceState{DefaultSHA: ref.SHA, PRs: prs, AcceptedFiles: accepted})
	}
	var state acceptanceState
	if err := readJSON(statePath, &state); err != nil {
		return err
	}
	var ref struct {
		SHA string `json:"sha"`
	}
	if err := api(repo, "/commits/"+branch, &ref); err != nil {
		return err
	}
	if ref.SHA != state.DefaultSHA {
		return errors.New("accepted default branch changed during acceptance")
	}
	accepted, err := fixtureGitHashes(ref.SHA)
	if err != nil || len(state.AcceptedFiles) != len(acceptedFixturePaths) {
		return errors.New("accepted catalog state missing or unreadable")
	}
	for path, hash := range state.AcceptedFiles {
		if accepted[path] != hash {
			return fmt.Errorf("accepted catalog changed: %s", path)
		}
	}
	blocked := mode == "failed" || mode == "rules" || mode == "denied"
	if os.Getenv("BLOCKED") != strconv.FormatBool(blocked) {
		return fmt.Errorf("%s: incorrect blocked output %q", mode, os.Getenv("BLOCKED"))
	}
	expectedOutcome := "success"
	if blocked {
		expectedOutcome = "failure"
	}
	if os.Getenv("OUTCOME") != expectedOutcome {
		return fmt.Errorf("%s: unexpected Action outcome %q", mode, os.Getenv("OUTCOME"))
	}
	expectChanged := mode == "read-only" || mode == "create" || mode == "repeat" || mode == "initial"
	if os.Getenv("CHANGED") != strconv.FormatBool(expectChanged) {
		return errors.New("incorrect changed output")
	}
	snapshot, err := dataset.Verify(os.Getenv("PACKAGE_PATH"))
	if err != nil {
		return err
	}
	if snapshot.Quality.Valid != (mode != "failed") {
		return errors.New("incorrect candidate quality")
	}
	var diff dataset.Diff
	if mode != "failed" {
		if err := readJSON(os.Getenv("DIFF_PATH"), &diff); err != nil {
			return err
		}
		if diff.Blocked != (mode == "rules") {
			return errors.New("incorrect comparison blocking")
		}
		if mode == "no-change" && len(diff.Changes) != 0 {
			return errors.New("unchanged input produced a diff")
		}
		if mode == "create" || mode == "repeat" || mode == "read-only" {
			var baseline dataset.Snapshot
			if err := readJSON("acceptance/baseline.json", &baseline); err != nil {
				return err
			}
			// Read the accepted baseline through Git, since the PR action may leave
			// a candidate in the runner's working tree.
			raw, err := exec.Command("git", "show", "HEAD:acceptance/baseline.json").Output()
			if err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &baseline); err != nil {
				return err
			}
			if diff.BeforeHash != baseline.DataHash || len(diff.Changes) == 0 {
				return errors.New("comparison did not use accepted default-branch baseline")
			}
		}
		if mode == "rules" && !diff.RulesChanged {
			return errors.New("rules change was not disclosed")
		}
	}
	prs, err := openPRs(repo)
	if err != nil {
		return err
	}
	if mode == "create" || mode == "repeat" || mode == "initial" {
		n, err := strconv.Atoi(os.Getenv("PR_NUMBER"))
		if err != nil || n < 1 {
			return errors.New("Action did not return a PR number")
		}
		baseline := "acceptance/baseline.json"
		if mode == "initial" {
			baseline = "acceptance/initial.json"
		}
		hash := sha256.Sum256([]byte(baseline))
		wantBranch := "diffleaf/update-" + hex.EncodeToString(hash[:])[:16]
		found := false
		for _, pr := range prs {
			if pr.Number != n {
				continue
			}
			found = true
			if pr.Base.Ref != branch || pr.Head.Ref != wantBranch {
				return errors.New("incorrect PR branch/base")
			}
			var files []struct {
				Filename string `json:"filename"`
			}
			if err := api(repo, fmt.Sprintf("/pulls/%d/files", n), &files); err != nil {
				return err
			}
			proposed := map[string][]byte{}
			for _, path := range []string{baseline, "acceptance/catalog.json", "acceptance/catalog.csv"} {
				raw, err := remoteContent(repo, path, pr.Head.SHA)
				if err != nil {
					return err
				}
				proposed[path] = raw
			}
			candidateRaw, err := os.ReadFile(filepath.Join(os.Getenv("PACKAGE_PATH"), "snapshot.json"))
			if err != nil || !bytes.Equal(proposed[baseline], candidateRaw) {
				return errors.New("PR baseline differs from the verified candidate bytes")
			}
			if err := verifyCatalogOutputs(snapshot, proposed["acceptance/catalog.json"], proposed["acceptance/catalog.csv"]); err != nil {
				return err
			}
			wantFiles, err := changedFixtureFiles(state.DefaultSHA, proposed)
			if err != nil {
				return err
			}
			gotFiles := []string{}
			for _, file := range files {
				gotFiles = append(gotFiles, file.Filename)
			}
			sort.Strings(gotFiles)
			if strings.Join(gotFiles, "\n") != strings.Join(wantFiles, "\n") || ((mode == "create" || mode == "repeat") && len(wantFiles) != 3) {
				return fmt.Errorf("PR files differ from expected baseline/catalog updates: got %v, want %v", gotFiles, wantFiles)
			}
			fmt.Printf("Verified %s: %s; candidate baseline and JSON/CSV catalogs match, changed files %v\n", mode, pr.HTMLURL, gotFiles)
		}
		if !found {
			return errors.New("expected PR was not found")
		}
		for _, old := range state.PRs {
			if old.Head.Ref == wantBranch && old.Number != n {
				return errors.New("repeat created a duplicate PR")
			}
		}
	} else {
		if os.Getenv("PR_NUMBER") != "" {
			return errors.New("unexpected PR output for blocked/read-only/no-change case")
		}
		if len(prs) != len(state.PRs) {
			return errors.New("PR inventory changed unexpectedly")
		}
		for _, pr := range prs {
			matched := false
			for _, old := range state.PRs {
				if old.Number == pr.Number && old.Head.SHA == pr.Head.SHA {
					matched = true
				}
			}
			if !matched {
				return errors.New("pending PR changed in a blocked/read-only/no-change run")
			}
		}
		fmt.Printf("Verified %s: accepted baseline and pending PRs unchanged\n", mode)
	}
	if mode == "read-only" || mode == "no-change" || mode == "failed" || mode == "rules" {
		args := append([]string{"status", "--porcelain", "--"}, acceptedFixturePaths...)
		raw, err := exec.Command("git", args...).Output()
		if err != nil || len(raw) != 0 {
			return errors.New("read-only or blocked capture modified local baseline/catalog")
		}
	}
	state.PRs = prs
	return writeJSON(statePath, state)
}

func fixtureGitHashes(ref string) (map[string]string, error) {
	result := map[string]string{}
	for _, path := range acceptedFixturePaths {
		raw, err := exec.Command("git", "show", ref+":"+path).Output()
		if err != nil {
			return nil, fmt.Errorf("cannot read accepted fixture %s: %w", path, err)
		}
		hash := sha256.Sum256(raw)
		result[path] = hex.EncodeToString(hash[:])
	}
	return result, nil
}

func remoteContent(repo, path, ref string) ([]byte, error) {
	var content struct {
		Content string `json:"content"`
	}
	if err := api(repo, "/contents/"+path+"?ref="+ref, &content); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(strings.ReplaceAll(content.Content, "\n", ""))
}

func changedFixtureFiles(ref string, proposed map[string][]byte) ([]string, error) {
	changed := []string{}
	for path, candidate := range proposed {
		if err := exec.Command("git", "cat-file", "-e", ref+":"+path).Run(); err != nil {
			changed = append(changed, path)
			continue
		}
		accepted, err := exec.Command("git", "show", ref+":"+path).Output()
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(accepted, candidate) {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	return changed, nil
}

// Independently compare parsed output values against the verified candidate,
// rather than asking the projection writer to validate its own output.
func verifyCatalogOutputs(snapshot dataset.Snapshot, jsonRaw, csvRaw []byte) error {
	type stop struct {
		ID         string `json:"stop_id"`
		Name       string `json:"name"`
		Accessible bool   `json:"accessible"`
	}
	want := []stop{}
	for _, record := range snapshot.Records {
		if record.SourceID != "city" {
			continue
		}
		id, idOK := record.Values["stop_id"].(string)
		name, nameOK := record.Values["name"].(string)
		accessible, accessOK := record.Values["accessible"].(bool)
		if !idOK || !nameOK || !accessOK {
			return errors.New("candidate catalog field types differ from fixture contract")
		}
		want = append(want, stop{ID: id, Name: name, Accessible: accessible})
	}
	if len(want) == 0 {
		return errors.New("candidate has no fixture catalog rows")
	}
	var got []stop
	decoder := json.NewDecoder(bytes.NewReader(jsonRaw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("JSON catalog contains trailing input")
	}
	var fieldRows []map[string]json.RawMessage
	if err := json.Unmarshal(jsonRaw, &fieldRows); err != nil {
		return err
	}
	for _, row := range fieldRows {
		if len(row) != 3 || row["stop_id"] == nil || row["name"] == nil || row["accessible"] == nil {
			return errors.New("JSON catalog fields differ from fixture contract")
		}
		for _, value := range row {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return errors.New("JSON fixture catalog requires non-null scalar fields")
			}
		}
	}
	if len(got) != len(want) {
		return errors.New("JSON catalog row count differs from candidate")
	}
	for i := range want {
		if got[i] != want[i] {
			return errors.New("JSON catalog values/order differ from candidate")
		}
	}
	rows, err := csv.NewReader(bytes.NewReader(csvRaw)).ReadAll()
	if err != nil {
		return err
	}
	if len(rows) != len(want)+1 || strings.Join(rows[0], ",") != "stop_id,name,accessible" {
		return errors.New("CSV catalog header/count differs from candidate")
	}
	for i, expected := range want {
		row := rows[i+1]
		if len(row) != 3 || row[0] != expected.ID || row[1] != expected.Name || row[2] != strconv.FormatBool(expected.Accessible) {
			return errors.New("CSV catalog values/order differ from candidate")
		}
	}
	return nil
}

func api(repo, path string, out any) error {
	cmd := exec.Command("gh", "api", "repos/"+repo+path)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("GitHub assertion query failed: %w", err)
	}
	return json.Unmarshal(raw, out)
}

func openPRs(repo string) ([]pullRequest, error) {
	var prs []pullRequest
	err := api(repo, "/pulls?state=open&per_page=100", &prs)
	return prs, err
}

func readJSON(path string, value any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0600)
}

func seed() error {
	if _, err := os.Stat("acceptance"); !os.IsNotExist(err) {
		return errors.New("seed requires a new acceptance directory")
	}
	if err := os.Mkdir("acceptance", 0755); err != nil {
		return err
	}
	spec, err := dataset.ReadSpec("examples/datasets/transit/spec.json")
	if err != nil {
		return err
	}
	spec.Sources[0].File = "../examples/datasets/transit/stops.csv"
	if err := writeJSON("acceptance/spec.json", spec); err != nil {
		return err
	}
	if err := os.MkdirAll(".cache", 0755); err != nil {
		return err
	}
	_, err = dataset.Capture(context.Background(), "acceptance/spec.json", ".cache/seed-package")
	if err != nil {
		return err
	}
	fields := []dataset.OutputField{{Name: "stop_id", Field: "stop_id"}, {Name: "name", Field: "name"}, {Name: "accessible", Field: "accessible"}}
	outputs := dataset.OutputConfig{Version: 1, Outputs: []dataset.ManagedOutput{
		{Path: "acceptance/catalog.json", Source: "city", Format: "json", Fields: fields},
		{Path: "acceptance/catalog.csv", Source: "city", Format: "csv", Fields: fields},
	}}
	if err := writeJSON("acceptance/outputs.json", outputs); err != nil {
		return err
	}
	if _, err := dataset.PrepareUpdate(dataset.PrepareOptions{Root: ".", Candidate: ".cache/seed-package", Baseline: "acceptance/baseline.json", Outputs: "acceptance/outputs.json", Protected: []string{"acceptance/spec.json"}}); err != nil {
		return err
	}
	spec.Sources[0].File = "../examples/datasets/transit/stops-updated.csv"
	if err := writeJSON("acceptance/updated.json", spec); err != nil {
		return err
	}
	var schema map[string]any
	if err := json.Unmarshal(spec.Schema, &schema); err != nil {
		return err
	}
	schema["description"] = "Deliberate rule revision for hosted acceptance"
	raw, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	rules := spec
	rules.Schema = raw
	if err := writeJSON("acceptance/rules.json", rules); err != nil {
		return err
	}
	spec.Sources[0].File = "empty.csv"
	if err := writeJSON("acceptance/invalid.json", spec); err != nil {
		return err
	}
	return os.WriteFile("acceptance/empty.csv", []byte("stop_id,name,accessible\n"), 0600)
}
