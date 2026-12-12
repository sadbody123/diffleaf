package dataset

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PrepareOptions explicitly opts a working tree into replacing complete,
// managed files. It never changes a branch, creates a commit or merges a PR.
type PrepareOptions struct {
	Root      string
	Candidate string
	Before    string
	Baseline  string
	Outputs   string
	Protected []string
	DryRun    bool
}

// PrepareUpdate rechecks the accepted baseline and complete candidate before
// rendering any target. All validation precedes writes; a failed write rolls
// back previously replaced files, and the baseline is replaced last.
func PrepareUpdate(opts PrepareOptions) ([]string, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return nil, errors.New("workspace root must be an existing directory, not a link")
	}
	// macOS /tmp and /var are system aliases. Resolve trusted ancestors once;
	// newly traversed target parents must still be plain directories below it.
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if err := plainDirectory(root); err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	if opts.Candidate == "" || opts.Baseline == "" {
		return nil, errors.New("prepare requires candidate and baseline")
	}
	baselinePath, err := managedTarget(root, opts.Baseline, ".json")
	if err != nil {
		return nil, fmt.Errorf("baseline: %w", err)
	}
	candidatePath, err := filepath.Abs(opts.Candidate)
	if err != nil {
		return nil, err
	}
	candidatePath, err = filepath.EvalSymlinks(candidatePath)
	if err != nil {
		return nil, err
	}
	after, err := Verify(candidatePath)
	if err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}
	if !after.Quality.Valid || !after.Quality.Complete {
		return nil, errors.New("invalid/incomplete candidate cannot update managed files")
	}
	baselineRaw, err := readMember(candidatePath, "snapshot.json")
	if err != nil {
		return nil, err
	}
	// A concurrent modification between replay and this read cannot become an
	// accepted baseline merely because it is a different, valid JSON document.
	var serialized Snapshot
	if err := decode(baselineRaw, &serialized); err != nil || valueHash(serialized) != valueHash(after) {
		return nil, errors.New("candidate changed during preparation")
	}
	protected := []string{candidatePath}
	var before Snapshot
	var acceptedRaw []byte
	if opts.Before == "" {
		before = Snapshot{Version: Version, Dataset: after.Dataset, Parser: after.Parser, RulesHash: after.RulesHash, Quality: Quality{Valid: true, Complete: true}, Records: []Record{}}
	} else {
		beforePath, err := filepath.Abs(opts.Before)
		if err != nil {
			return nil, err
		}
		beforePath, err = filepath.EvalSymlinks(beforePath)
		if err != nil {
			return nil, err
		}
		var full bool
		before, full, err = ReadSnapshot(beforePath)
		if err != nil {
			return nil, fmt.Errorf("accepted baseline: %w", err)
		}
		if full {
			protected = append(protected, beforePath)
			beforePath = filepath.Join(beforePath, "snapshot.json")
		}
		acceptedRaw, err = readBounded(beforePath, maxFileBytes)
		if err != nil {
			return nil, err
		}
		var accepted Snapshot
		if err := decode(acceptedRaw, &accepted); err != nil || valueHash(accepted) != valueHash(before) {
			return nil, errors.New("accepted baseline changed during preparation")
		}
		// Baseline itself is an intentional replacement; protect its source only
		// when that source is not the working-tree baseline.
		if !samePath(beforePath, baselinePath) {
			protected = append(protected, beforePath)
		}
	}
	comparison, err := Compare(before, after)
	if err != nil {
		return nil, err
	}
	if comparison.Blocked {
		return nil, errors.New("comparison blocked; managed files and baseline were not updated")
	}
	for _, path := range opts.Protected {
		abs, err := absoluteInput(root, path)
		if err != nil {
			return nil, err
		}
		protected = append(protected, abs)
	}
	var config OutputConfig
	if opts.Outputs != "" {
		configPath, err := absoluteInput(root, opts.Outputs)
		if err != nil {
			return nil, err
		}
		raw, err := readBounded(configPath, 1<<20)
		if err != nil {
			return nil, fmt.Errorf("outputs config: %w", err)
		}
		if err := decode(raw, &config); err != nil {
			return nil, fmt.Errorf("outputs config: %w", err)
		}
		if config.Version != Version || len(config.Outputs) == 0 || len(config.Outputs) > 16 {
			return nil, errors.New("outputs config requires version 1 and 1..16 outputs")
		}
		protected = append(protected, configPath)
	}
	if err := rejectProtected(baselinePath, protected); err != nil {
		return nil, err
	}
	files := make([]updateFile, 0, len(config.Outputs)+1)
	seen := map[string]bool{strings.ToLower(opts.Baseline): true}
	total := len(baselineRaw)
	for _, output := range config.Outputs {
		ext := "." + output.Format
		if output.Format != "json" && output.Format != "csv" {
			return nil, errors.New("managed output format must be json or csv")
		}
		path, err := managedTarget(root, output.Path, ext)
		if err != nil {
			return nil, fmt.Errorf("output %q: %w", output.Path, err)
		}
		if seen[strings.ToLower(output.Path)] {
			return nil, errors.New("managed output paths and baseline must be case-insensitively unique")
		}
		for path := range seen {
			candidate := strings.ToLower(output.Path)
			if strings.HasPrefix(path, candidate+"/") || strings.HasPrefix(candidate, path+"/") {
				return nil, errors.New("managed output paths cannot be parent directories of one another")
			}
		}
		seen[strings.ToLower(output.Path)] = true
		if err := rejectProtected(path, protected); err != nil {
			return nil, err
		}
		raw, err := projectOutput(after, output)
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", output.Path, err)
		}
		total += len(raw)
		if total > maxPackageBytes {
			return nil, errors.New("managed outputs exceed total byte limit")
		}
		files = append(files, updateFile{rel: output.Path, path: path, data: raw})
	}
	// The accepted baseline is the final replacement in the transaction.
	files = append(files, updateFile{rel: opts.Baseline, path: baselinePath, data: baselineRaw})
	if err := inspectUpdates(root, files); err != nil {
		return nil, err
	}
	if err := checkAcceptedBaseline(files[len(files)-1], acceptedRaw, opts.Before == ""); err != nil {
		return nil, err
	}
	if len(comparison.Changes) == 0 {
		return []string{}, nil
	}
	changed := make([]updateFile, 0, len(files))
	paths := []string{}
	for _, file := range files {
		if !file.existed || !bytes.Equal(file.old, file.data) {
			changed = append(changed, file)
			paths = append(paths, file.rel)
		}
	}
	if opts.DryRun {
		return paths, nil
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer workspace.Close()
	lock, err := workspace.OpenFile(".diffleaf-prepare.lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("workspace update locked: %w", err)
	}
	if err := lock.Close(); err != nil {
		workspace.Remove(".diffleaf-prepare.lock")
		return nil, err
	}
	defer workspace.Remove(".diffleaf-prepare.lock")
	// Recheck after acquiring the lock, including targets read before it.
	for _, file := range files {
		fresh := []updateFile{{path: file.path}}
		if err := inspectUpdates(root, fresh); err != nil {
			return nil, err
		}
		if fresh[0].existed != file.existed || !bytes.Equal(fresh[0].old, file.old) {
			return nil, fmt.Errorf("managed target changed during preparation: %s", file.rel)
		}
	}
	if err := replaceUpdates(root, workspace, changed); err != nil {
		return nil, err
	}
	return paths, nil
}
