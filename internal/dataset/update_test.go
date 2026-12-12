package dataset

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeUpdateFixture(t *testing.T, root, path string, raw []byte) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, raw, 0644); err != nil {
		t.Fatal(err)
	}
	return full
}

func updateFixture(t *testing.T) (PrepareOptions, Snapshot, string) {
	t.Helper()
	before, beforeRoot, err := captured(t, testSpec(), `[{"id":"a","value":1},{"id":"retired","value":3}]`)
	if err != nil {
		t.Fatal(err)
	}
	after, afterRoot, err := captured(t, testSpec(), `[{"id":"new","value":4},{"id":"a","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeUpdateFixture(t, root, "baseline.json", encoded(before))
	config := OutputConfig{Version: Version, Outputs: []ManagedOutput{
		{Path: "data/catalog.json", Source: "public", Format: "json", Fields: []OutputField{{Name: "model_id", Field: "id"}, {Name: "score", Field: "value"}}},
		{Path: "data/catalog.csv", Source: "public", Format: "csv", Fields: []OutputField{{Name: "model_id", Field: "id"}, {Name: "score", Field: "value"}}},
	}}
	writeUpdateFixture(t, root, "outputs.json", encoded(config))
	return PrepareOptions{Root: root, Candidate: afterRoot, Before: filepath.Join(beforeRoot, "snapshot.json"), Baseline: "baseline.json", Outputs: "outputs.json"}, after, beforeRoot
}

func readUpdateFile(t *testing.T, root, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPrepareManagedJSONCSV(t *testing.T) {
	opts, after, _ := updateFixture(t)
	writeUpdateFixture(t, opts.Root, "data/catalog.json", []byte("existing authored content\n"))
	writeUpdateFixture(t, opts.Root, "data/catalog.csv", []byte("old,content\n"))
	changed, err := PrepareUpdate(opts)
	if err != nil {
		t.Fatal(err)
	}
	wantPaths := []string{"data/catalog.json", "data/catalog.csv", "baseline.json"}
	if !reflect.DeepEqual(changed, wantPaths) {
		t.Fatalf("changed %v, want %v", changed, wantPaths)
	}
	wantJSON := "[\n  {\"model_id\": \"a\", \"score\": 2},\n  {\"model_id\": \"new\", \"score\": 4}\n]\n"
	if got := string(readUpdateFile(t, opts.Root, "data/catalog.json")); got != wantJSON {
		t.Fatalf("JSON projection: %s", got)
	}
	if got := string(readUpdateFile(t, opts.Root, "data/catalog.csv")); got != "model_id,score\na,2\nnew,4\n" {
		t.Fatalf("CSV projection: %q", got)
	}
	if got := readUpdateFile(t, opts.Root, "baseline.json"); !bytes.Equal(got, encoded(after)) {
		t.Fatal("candidate baseline not installed")
	}
	if _, err := Verify(opts.Candidate); err != nil {
		t.Fatal("preparation modified the evidence package", err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(opts.Root, ".diffleaf*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary files remain: %v", leftovers)
	}
}

func TestPrepareDryRunDoesNotCreateOrWrite(t *testing.T) {
	opts, _, _ := updateFixture(t)
	before := readUpdateFile(t, opts.Root, "baseline.json")
	opts.DryRun = true
	paths, err := PrepareUpdate(opts)
	if err != nil || len(paths) != 3 {
		t.Fatalf("dry run: %v %v", paths, err)
	}
	if !bytes.Equal(before, readUpdateFile(t, opts.Root, "baseline.json")) {
		t.Fatal("dry run changed baseline")
	}
	for _, path := range []string{"data", ".diffleaf-prepare.lock"} {
		if _, err := os.Lstat(filepath.Join(opts.Root, path)); !os.IsNotExist(err) {
			t.Fatalf("dry run created %s", path)
		}
	}
}

func TestPrepareInitialAndBaselineOnlyCompatibility(t *testing.T) {
	opts, after, _ := updateFixture(t)
	if err := os.Remove(filepath.Join(opts.Root, "baseline.json")); err != nil {
		t.Fatal(err)
	}
	opts.Before, opts.Outputs = "", ""
	paths, err := PrepareUpdate(opts)
	if err != nil || !reflect.DeepEqual(paths, []string{"baseline.json"}) {
		t.Fatalf("initial: %v %v", paths, err)
	}
	if !bytes.Equal(readUpdateFile(t, opts.Root, "baseline.json"), encoded(after)) {
		t.Fatal("wrong initial baseline")
	}
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("initial preparation overwrote an existing baseline")
	}
}

func TestPrepareNoChangesDoesNotRewriteFiles(t *testing.T) {
	opts, _, beforeRoot := updateFixture(t)
	opts.Candidate = beforeRoot
	writeUpdateFixture(t, opts.Root, "data/catalog.json", []byte("manual bytes\n"))
	before := readUpdateFile(t, opts.Root, "baseline.json")
	paths, err := PrepareUpdate(opts)
	if err != nil || len(paths) != 0 {
		t.Fatalf("no change: %v %v", paths, err)
	}
	if !bytes.Equal(before, readUpdateFile(t, opts.Root, "baseline.json")) || string(readUpdateFile(t, opts.Root, "data/catalog.json")) != "manual bytes\n" {
		t.Fatal("unchanged data rewrote targets")
	}
}

func TestPrepareFailsClosed(t *testing.T) {
	for _, mode := range []string{"invalid", "rules", "tampered", "drift", "missing-baseline"} {
		t.Run(mode, func(t *testing.T) {
			opts, _, _ := updateFixture(t)
			spec := testSpec()
			switch mode {
			case "invalid":
				_, root, err := captured(t, spec, `[]`)
				if err == nil {
					t.Fatal("invalid fixture accepted")
				}
				opts.Candidate = root
			case "rules":
				spec.Sources[0].MinRecords = 2
				_, root, err := captured(t, spec, `[{"id":"a","value":2},{"id":"new","value":4}]`)
				if err != nil {
					t.Fatal(err)
				}
				opts.Candidate = root
			case "tampered":
				writeUpdateFixture(t, opts.Candidate, "raw/public.bin", []byte("changed"))
			case "drift":
				writeUpdateFixture(t, opts.Root, "baseline.json", []byte("unaccepted edits"))
			case "missing-baseline":
				if err := os.Remove(filepath.Join(opts.Root, "baseline.json")); err != nil {
					t.Fatal(err)
				}
			}
			baseline, _ := os.ReadFile(filepath.Join(opts.Root, "baseline.json"))
			writeUpdateFixture(t, opts.Root, "data/catalog.json", []byte("keep\n"))
			if _, err := PrepareUpdate(opts); err == nil {
				t.Fatal("unsafe candidate prepared")
			}
			current, _ := os.ReadFile(filepath.Join(opts.Root, "baseline.json"))
			if !bytes.Equal(current, baseline) || string(readUpdateFile(t, opts.Root, "data/catalog.json")) != "keep\n" {
				t.Fatal("failed preparation changed a target")
			}
		})
	}
}

func TestPrepareInvalidConfigPreflightsAllTargets(t *testing.T) {
	cases := map[string]string{
		"version":            `{"version":2,"outputs":[]}`,
		"empty":              `{"version":1,"outputs":[]}`,
		"unknown config":     `{"version":1,"outputs":[],"script":"bad"}`,
		"unknown source":     `{"path":"two.json","source":"unknown","format":"json","fields":[{"name":"id","field":"id"}]}`,
		"missing field":      `{"path":"two.json","source":"public","format":"json","fields":[{"name":"id","field":"missing"}]}`,
		"duplicate name":     `{"path":"two.json","source":"public","format":"json","fields":[{"name":"id","field":"id"},{"name":"id","field":"value"}]}`,
		"format":             `{"path":"two.json","source":"public","format":"xml","fields":[{"name":"id","field":"id"}]}`,
		"duplicate path":     `{"path":"first.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}`,
		"case collision":     `{"path":"FIRST.JSON","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}`,
		"baseline collision": `{"path":"baseline.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}`,
		"config collision":   `{"path":"outputs.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}`,
		"ancestor collision": `{"path":"first.json/two.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]}`,
	}
	for name, second := range cases {
		t.Run(name, func(t *testing.T) {
			opts, _, _ := updateFixture(t)
			baseline := readUpdateFile(t, opts.Root, "baseline.json")
			writeUpdateFixture(t, opts.Root, "first.json", []byte("keep\n"))
			config := second
			if !strings.Contains(second, `"outputs"`) {
				config = `{"version":1,"outputs":[{"path":"first.json","source":"public","format":"json","fields":[{"name":"id","field":"id"}]},` + second + `]}`
			}
			writeUpdateFixture(t, opts.Root, "outputs.json", []byte(config))
			if _, err := PrepareUpdate(opts); err == nil {
				t.Fatal("invalid config accepted")
			}
			if string(readUpdateFile(t, opts.Root, "first.json")) != "keep\n" || !bytes.Equal(baseline, readUpdateFile(t, opts.Root, "baseline.json")) {
				t.Fatal("preflight failure partially replaced targets")
			}
		})
	}
}

func TestPrepareRejectsUnsafePathsAndProtectedInputs(t *testing.T) {
	for _, path := range []string{"../outside.json", "/absolute.json", "C:/absolute.json", `data\out.json`, "a//b.json", ".git/config.json", "CON.json", "-option.json", "x*.json", "x\ny.json", "data/../out.json", "trailing./out.json"} {
		t.Run(path, func(t *testing.T) {
			opts, _, _ := updateFixture(t)
			config := OutputConfig{Version: 1, Outputs: []ManagedOutput{{Path: path, Source: "public", Format: "json", Fields: []OutputField{{Name: "id", Field: "id"}}}}}
			writeUpdateFixture(t, opts.Root, "outputs.json", encoded(config))
			if _, err := PrepareUpdate(opts); err == nil {
				t.Fatal("unsafe target accepted")
			}
		})
	}
	opts, _, _ := updateFixture(t)
	opts.Protected = []string{"data"}
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("protected path accepted")
	}
	opts.Protected = nil
	if err := os.CopyFS(filepath.Join(opts.Root, "candidate"), os.DirFS(opts.Candidate)); err != nil {
		t.Fatal(err)
	}
	opts.Candidate = filepath.Join(opts.Root, "candidate")
	config := OutputConfig{Version: 1, Outputs: []ManagedOutput{{Path: "candidate/snapshot.json", Source: "public", Format: "json", Fields: []OutputField{{Name: "id", Field: "id"}}}}}
	writeUpdateFixture(t, opts.Root, "outputs.json", encoded(config))
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("candidate member overwrite accepted")
	}
}

func TestPrepareRejectsNonRegularTargetsAndSymlinkParents(t *testing.T) {
	opts, _, _ := updateFixture(t)
	if err := os.MkdirAll(filepath.Join(opts.Root, "data/catalog.json"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("directory target accepted")
	}
	opts, _, _ = updateFixture(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(opts.Root, "data")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("symlink parent accepted")
	}
	children, _ := os.ReadDir(outside)
	if len(children) != 0 {
		t.Fatal("preparation wrote through a symlink")
	}
}

func TestProjectManagedScalarsAndJSONStructures(t *testing.T) {
	snapshot := Snapshot{Sources: []SourceResult{{ID: "public"}}, Records: []Record{
		{SourceID: "public", Key: "b", Values: map[string]any{"id": "comma, quote\" and\nnewline", "bool": true, "number": json.Number("1.50"), "null": nil, "object": map[string]any{"x": "雪"}}},
		{SourceID: "public", Key: "a", Values: map[string]any{"id": "first", "bool": false, "number": json.Number("2"), "null": nil, "object": []any{"ok"}}},
	}}
	output := ManagedOutput{Source: "public", Format: "csv", Fields: []OutputField{{Name: "id", Field: "id"}, {Name: "enabled", Field: "bool"}, {Name: "amount", Field: "number"}}}
	raw, err := projectOutput(snapshot, output)
	if err != nil || string(raw) != "id,enabled,amount\nfirst,false,2\n\"comma, quote\"\" and\nnewline\",true,1.50\n" {
		t.Fatalf("CSV: %q %v", raw, err)
	}
	for _, field := range []string{"null", "object"} {
		output.Fields = []OutputField{{Name: "value", Field: field}}
		if _, err := projectOutput(snapshot, output); err == nil {
			t.Fatalf("CSV silently encoded %s", field)
		}
	}
	output.Format = "json"
	output.Fields = []OutputField{{Name: "none", Field: "null"}, {Name: "payload", Field: "object"}}
	raw, err = projectOutput(snapshot, output)
	var decoded []map[string]any
	if err != nil || json.Unmarshal(raw, &decoded) != nil || len(decoded) != 2 || decoded[0]["none"] != nil || !bytes.Contains(raw, []byte("雪")) {
		t.Fatalf("JSON structures: %s %v", raw, err)
	}
	output.Source = "missing"
	if _, err := projectOutput(snapshot, output); err == nil {
		t.Fatal("unknown source projected")
	}
}

func TestBoundedProjectionRejectsOversize(t *testing.T) {
	var buffer boundedProjection
	if _, err := buffer.Write(make([]byte, maxFileBytes)); err != nil {
		t.Fatal(err)
	}
	if _, err := buffer.WriteString("x"); err == nil {
		t.Fatal("WriteString bypassed limit")
	}
}

func TestPrepareWorkspaceLockLeavesTargetsUnchanged(t *testing.T) {
	opts, _, _ := updateFixture(t)
	before := readUpdateFile(t, opts.Root, "baseline.json")
	writeUpdateFixture(t, opts.Root, ".diffleaf-prepare.lock", []byte("other invocation"))
	if _, err := PrepareUpdate(opts); err == nil {
		t.Fatal("concurrent workspace update accepted")
	}
	if !bytes.Equal(before, readUpdateFile(t, opts.Root, "baseline.json")) {
		t.Fatal("locked preparation changed baseline")
	}
	if _, err := os.Stat(filepath.Join(opts.Root, "data")); !os.IsNotExist(err) {
		t.Fatal("locked preparation wrote outputs")
	}
}

func TestReplaceUpdatesRollsBackOnLaterRenameFailure(t *testing.T) {
	for _, existed := range []bool{true, false} {
		t.Run(map[bool]string{true: "replace", false: "create"}[existed], func(t *testing.T) {
			root := t.TempDir()
			if existed {
				writeUpdateFixture(t, root, "first.json", []byte("original\n"))
			}
			// Simulate an obstruction appearing after preflight. The first
			// replacement succeeds and the later rename must force rollback.
			if err := os.Mkdir(filepath.Join(root, "obstructed.json"), 0755); err != nil {
				t.Fatal(err)
			}
			workspace, err := os.OpenRoot(root)
			if err != nil {
				t.Fatal(err)
			}
			defer workspace.Close()
			files := []updateFile{
				{rel: "first.json", path: filepath.Join(root, "first.json"), data: []byte("new\n"), old: []byte("original\n"), mode: 0644, existed: existed},
				{rel: "obstructed.json", path: filepath.Join(root, "obstructed.json"), data: []byte("new\n"), mode: 0644},
			}
			if err := replaceUpdates(root, workspace, files); err == nil {
				t.Fatal("obstructed rename unexpectedly succeeded")
			}
			if existed {
				if string(readUpdateFile(t, root, "first.json")) != "original\n" {
					t.Fatal("rollback failed to restore original bytes")
				}
			} else if _, err := os.Stat(filepath.Join(root, "first.json")); !os.IsNotExist(err) {
				t.Fatal("rollback failed to remove newly created target")
			}
		})
	}
}
