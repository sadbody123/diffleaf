package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func extractArchive(archive, destination string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := os.Mkdir(destination, 0755); err != nil {
		return err
	}
	var total int64
	for _, entry := range r.File {
		if !fs.ValidPath(entry.Name) || strings.ContainsAny(entry.Name, "\\:") || !entry.Mode().IsRegular() || entry.UncompressedSize64 > 64<<20 {
			return fmt.Errorf("unsafe or oversized archive member %q", entry.Name)
		}
		target := filepath.Join(destination, filepath.FromSlash(entry.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		input, err := entry.Open()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, entry.Mode().Perm())
		if err != nil {
			input.Close()
			return err
		}
		n, copyErr := io.Copy(output, io.LimitReader(input, (64<<20)+1))
		err = errors.Join(copyErr, input.Close(), output.Close())
		total += n
		if err != nil {
			return err
		}
		if n > 64<<20 || total > 256<<20 {
			return errors.New("archive exceeds extraction budget")
		}
	}
	return nil
}

func smokeArchive(archive, destination, binary string, meta release) error {
	if err := extractArchive(archive, destination); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(destination, "no-legacy-state"), []byte("file, not directory"), 0600); err != nil {
		return err
	}
	run := func(fail bool, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(destination, binary), args...)
		cmd.Dir = destination
		// Exercise the extracted binary without any build/runtime tools on PATH.
		cmd.Env = append(os.Environ(), "PATH=", "DIFFLEAF_HOME="+filepath.Join(destination, "no-legacy-state"), "DIFFLEAF_DATA_DIR="+filepath.Join(destination, "no-legacy-state"))
		raw, err := cmd.CombinedOutput()
		if fail {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				return nil, fmt.Errorf("expected exit 1 for %v: %v %s", args, err, raw)
			}
		} else if err != nil {
			return nil, fmt.Errorf("%v: %w %s", args, err, raw)
		}
		return raw, nil
	}
	raw, err := run(false, "--version")
	if err != nil || !strings.Contains(string(raw), meta.Version) || !strings.Contains(string(raw), meta.Commit) {
		return fmt.Errorf("version/source identification mismatch: %s (%v)", raw, err)
	}
	for _, args := range [][]string{{"dataset", "demo", "--out", "review-demo"}, {"dataset", "verify", "review-demo/after"}, {"dataset", "verify", "review-demo/failed"}} {
		if _, err := run(false, args...); err != nil {
			return err
		}
	}
	for _, tc := range []struct {
		name, before, after, invalid string
		changes                      int
	}{
		{"models", "offline", "updated", "empty", 3},
		{"transit", "spec", "updated", "invalid", 2},
	} {
		base := "examples/datasets/" + tc.name + "/"
		for _, in := range []struct {
			name, spec string
			fail       bool
		}{{"before", tc.before, false}, {"after", tc.after, false}, {"invalid", tc.invalid, true}} {
			candidate := tc.name + "-" + in.name
			if _, err := run(in.fail, "dataset", "capture", "--spec", base+in.spec+".json", "--out", candidate); err != nil {
				return err
			}
			raw, err := run(false, "dataset", "verify", candidate)
			if err != nil {
				return err
			}
			var quality struct {
				Valid bool `json:"quality_valid"`
			}
			if err := json.Unmarshal(raw, &quality); err != nil || quality.Valid == in.fail {
				return fmt.Errorf("%s quality mismatch: %s", candidate, raw)
			}
		}
		baseline := filepath.Join(destination, tc.name+"-before", "snapshot.json")
		before, err := describeAsset(baseline, "", "")
		if err != nil {
			return err
		}
		for _, d := range []struct {
			name, after string
			fail        bool
			count       int
		}{{"diff", "after", false, tc.changes}, {"blocked", "invalid", true, 0}, {"same", "before", false, 0}} {
			out := tc.name + "-" + d.name + ".json"
			if _, err := run(d.fail, "dataset", "diff", "--out", out, tc.name+"-before", tc.name+"-"+d.after); err != nil {
				return err
			}
			raw, err := os.ReadFile(filepath.Join(destination, out))
			if err != nil {
				return err
			}
			var diff smokeDiff
			if err := json.Unmarshal(raw, &diff); err != nil || diff.Blocked != d.fail || len(diff.Changes) != d.count {
				return fmt.Errorf("%s has unexpected diff: %s", out, raw)
			}
			if _, err := run(false, "dataset", "report", "--out", tc.name+"-"+d.name+".html", out); err != nil {
				return err
			}
			if d.name == "diff" {
				if err := checkSmokeContexts(destination, tc.name+"-before", tc.name+"-after", diff, false); err != nil {
					return fmt.Errorf("%s source contexts: %w", tc.name, err)
				}
				html, err := os.ReadFile(filepath.Join(destination, tc.name+"-diff.html"))
				if err != nil || !bytes.Contains(html, []byte("Original source context")) {
					return fmt.Errorf("%s report did not render original context: %v", tc.name, err)
				}
				if err := checkSmokeContextHTML(html, diff); err != nil {
					return err
				}
				summaryPath := tc.name + "-summary.md"
				if _, err := run(false, "dataset", "report", "--format", "markdown", "--summary", "--out", summaryPath, out); err != nil {
					return err
				}
				summary, err := os.ReadFile(filepath.Join(destination, summaryPath))
				if err != nil || len(summary) > 48<<10 || !bytes.Contains(summary, []byte("Compact summary")) || bytes.Contains(summary, []byte("<pre>")) {
					return fmt.Errorf("%s compact summary is invalid: %v", tc.name, err)
				}
			}
		}
		metadataDiff := tc.name + "-metadata.json"
		if _, err := run(false, "dataset", "diff", "--out", metadataDiff, tc.name+"-before/snapshot.json", tc.name+"-after"); err != nil {
			return err
		}
		metadataRaw, err := os.ReadFile(filepath.Join(destination, metadataDiff))
		if err != nil {
			return err
		}
		var metadata smokeDiff
		if err := json.Unmarshal(metadataRaw, &metadata); err != nil || metadata.Blocked || len(metadata.Changes) != tc.changes {
			return fmt.Errorf("%s metadata comparison changed semantics: %s", tc.name, metadataRaw)
		}
		if err := checkSmokeContexts(destination, tc.name+"-before", tc.name+"-after", metadata, true); err != nil {
			return fmt.Errorf("%s metadata context disclosure: %w", tc.name, err)
		}
		after, err := describeAsset(baseline, "", "")
		if err != nil || before.SHA256 != after.SHA256 {
			return errors.New("accepted baseline changed during smoke test")
		}
		worktree := tc.name + "-worktree"
		if err := os.Mkdir(filepath.Join(destination, worktree), 0755); err != nil {
			return err
		}
		initial := []string{"dataset", "prepare-update", "--root", worktree, "--candidate", tc.name + "-before", "--initial", "--baseline", "baseline.json", "--outputs", "../" + base + "outputs.json"}
		if _, err := run(false, initial...); err != nil {
			return err
		}
		initialState, err := smokeWorkingTree(filepath.Join(destination, worktree))
		if err != nil {
			return err
		}
		args := []string{"dataset", "prepare-update", "--root", worktree, "--candidate", tc.name + "-after", "--before", worktree + "/baseline.json", "--baseline", "baseline.json", "--outputs", "../" + base + "outputs.json", "--spec", "../" + base + tc.after + ".json"}
		if _, err := run(false, append(append([]string{}, args...), "--dry-run")...); err != nil {
			return err
		}
		if err := checkSmokeWorkingTree(filepath.Join(destination, worktree), initialState); err != nil {
			return fmt.Errorf("%s dry-run wrote managed files: %w", tc.name, err)
		}
		if _, err := run(false, args...); err != nil {
			return err
		}
		prepared, err := os.ReadFile(filepath.Join(destination, worktree, "baseline.json"))
		if err != nil {
			return err
		}
		candidate, err := os.ReadFile(filepath.Join(destination, tc.name+"-after", "snapshot.json"))
		if err != nil || !bytes.Equal(prepared, candidate) {
			return errors.New("prepared baseline differs from verified candidate")
		}
		if err := checkSmokeCatalog(filepath.Join(destination, worktree), tc.name); err != nil {
			return err
		}
		acceptedState, err := smokeWorkingTree(filepath.Join(destination, worktree))
		if err != nil {
			return err
		}
		raw, err = run(false, args...)
		if err != nil {
			return err
		}
		var unchanged struct {
			Changed bool     `json:"changed"`
			Paths   []string `json:"paths"`
		}
		if err := json.Unmarshal(raw, &unchanged); err != nil || unchanged.Changed || len(unchanged.Paths) != 0 {
			return fmt.Errorf("%s no-change preparation is invalid: %s", tc.name, raw)
		}
		invalid := append([]string{}, args...)
		for i := range invalid {
			if invalid[i] == "--candidate" {
				invalid[i+1] = tc.name + "-invalid"
				break
			}
		}
		if _, err := run(true, invalid...); err != nil {
			return err
		}
		if _, err := run(true, initial...); err != nil {
			return err
		}
		if err := checkSmokeWorkingTree(filepath.Join(destination, worktree), acceptedState); err != nil {
			return fmt.Errorf("%s no-change/invalid preparation altered managed files: %w", tc.name, err)
		}
		for _, side := range []string{"before", "after"} {
			if _, err := run(false, "dataset", "verify", tc.name+"-"+side); err != nil {
				return err
			}
		}
	}
	return nil
}
