package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStandaloneDemoNeedsNoLegacyState(t *testing.T) {
	root := t.TempDir()
	invalidHome := filepath.Join(root, "file")
	if err := os.WriteFile(invalidHome, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIFFLEAF_HOME", invalidHome)
	t.Setenv("DIFFLEAF_DATA_DIR", invalidHome)
	if err := run([]string{"dataset", "demo", "--out", filepath.Join(root, "demo")}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"dataset", "verify", filepath.Join(root, "demo", "after")}); err != nil {
		t.Fatal(err)
	}
}
