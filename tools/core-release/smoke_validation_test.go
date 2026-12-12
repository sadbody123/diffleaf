package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSmokeCatalogRejectsIncorrectProjection(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "catalog"), 0700); err != nil {
		t.Fatal(err)
	}
	jsonCatalog := `[{"id":"atlas","name":"Atlas (synthetic)","context_window":64000,"tool_call":true},{"id":"nova","name":"Nova (synthetic)","context_window":128000,"tool_call":true}]`
	csvCatalog := "stop_id,name,accessible\nS01,Central Station,true\nS02,River Park,true\nS03,University,true\n"
	for name, body := range map[string]string{"models.json": jsonCatalog, "stops.csv": csvCatalog} {
		if err := os.WriteFile(filepath.Join(root, "catalog", name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"models", "transit"} {
		if err := checkSmokeCatalog(root, name); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{
		strings.Replace(jsonCatalog, `"context_window":64000`, `"context":64000`, 1),
		strings.Replace(jsonCatalog, `"tool_call":true`, `"tool_call":null`, 1),
		strings.Replace(jsonCatalog, `"id":"nova"`, `"id":"retired"`, 1),
		`[]`,
	} {
		if err := os.WriteFile(filepath.Join(root, "catalog", "models.json"), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkSmokeCatalog(root, "models"); err == nil {
			t.Fatal("incorrect model values/field names passed package acceptance")
		}
	}
	for _, bad := range []string{strings.Replace(csvCatalog, "River Park,true", "River Park,false", 1), csvCatalog + "S04,Extra,true\n", "source_id,record_key\ncity,S01\n"} {
		if err := os.WriteFile(filepath.Join(root, "catalog", "stops.csv"), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkSmokeCatalog(root, "transit"); err == nil {
			t.Fatal("incorrect CSV projection passed package acceptance")
		}
	}
}

func TestSmokeContextsRejectFabricatedAndMissingEvidence(t *testing.T) {
	root := t.TempDir()
	body := []byte(`[{"id":"a","value":1}]`)
	for _, side := range []string{"before", "after"} {
		if err := os.MkdirAll(filepath.Join(root, side, "raw"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, side, "raw", "public.bin"), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	valid := smokeContext{Status: "available", Path: "raw/public.bin", SHA256: fmt.Sprintf("%x", sha256.Sum256(body)), EndByte: len(body), Excerpt: string(body)}
	diff := smokeDiff{}
	diff.Changes = append(diff.Changes, struct {
		Fields []smokeField `json:"fields"`
	}{Fields: []smokeField{{BeforePresent: true, AfterPresent: true, BeforeContext: &valid, AfterContext: &valid}}})
	if err := checkSmokeContexts(root, "before", "after", diff, false); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []smokeContext{
		{Status: "available", Path: "../outside", Excerpt: "invalid"},
		{Status: "unavailable"},
		{Status: "available", Path: valid.Path, SHA256: valid.SHA256, EndByte: len(body), Excerpt: "re-serialized replacement"},
		{Status: "available", Path: valid.Path, SHA256: valid.SHA256},
	} {
		diff.Changes[0].Fields[0].BeforeContext = &bad
		if err := checkSmokeContexts(root, "before", "after", diff, false); err == nil {
			t.Fatal("fabricated or unavailable complete-package context passed acceptance")
		}
	}
	diff.Changes[0].Fields[0].BeforeContext = &valid
	if err := checkSmokeContexts(root, "before", "after", diff, true); err == nil {
		t.Fatal("metadata baseline invented original bytes")
	}
	diff.Changes[0].Fields[0].BeforeContext = &smokeContext{Status: "unavailable"}
	if err := checkSmokeContexts(root, "before", "after", diff, true); err != nil {
		t.Fatal(err)
	}
}

func TestBundleLinksPreserveOfflineAndPinSourceOnlyTargets(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir("docs", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("docs", "acceptance.md"), []byte("source-only ledger"), 0600); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"docs/release.md": []byte("[install](install.md#verify) [ledger](acceptance.md#local) [external](https://example.invalid/a)"),
		"docs/install.md": []byte("installation"),
	}
	if err := pinUnbundledDocumentation(files, "exact-source"); err != nil {
		t.Fatal(err)
	}
	got := string(files["docs/release.md"])
	if !strings.Contains(got, "](install.md#verify)") || !strings.Contains(got, "](https://github.com/sadbody123/diffleaf/blob/exact-source/docs/acceptance.md#local)") || !strings.Contains(got, "](https://example.invalid/a)") {
		t.Fatal(got)
	}
	for _, bad := range []string{"missing.md", "../../outside.md", "/absolute.md"} {
		if err := pinUnbundledDocumentation(map[string][]byte{"docs/release.md": []byte("[bad](" + bad + ")")}, "exact-source"); err == nil {
			t.Fatalf("invalid bundled link %q was accepted", bad)
		}
	}
}
