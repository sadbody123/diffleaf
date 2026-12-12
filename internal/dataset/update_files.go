package dataset

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type updateFile struct {
	rel     string
	path    string
	data    []byte
	old     []byte
	mode    os.FileMode
	existed bool
	stage   string
	backup  string
}

var managedPath = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

func absoluteInput(root, path string) (string, error) {
	if path == "" {
		return "", errors.New("input path must not be empty")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// A protected output may not exist yet. Resolve the deepest existing
	// ancestor just as we resolve the workspace root (e.g. macOS /var and
	// Windows 8.3 paths), then restore the missing suffix before comparing.
	for current := abs; ; current = filepath.Dir(current) {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			suffix, err := filepath.Rel(current, abs)
			if err != nil {
				return "", err
			}
			return filepath.Join(resolved, suffix), nil
		}
		if !errors.Is(err, os.ErrNotExist) || current == filepath.Dir(current) {
			return "", err
		}
		// A dangling link is an existing entry with an unknown destination.
		if _, statErr := os.Lstat(current); !errors.Is(statErr, os.ErrNotExist) {
			return "", err
		}
	}
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func rejectProtected(target string, protected []string) error {
	for _, path := range protected {
		paths := []string{path}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			paths = append(paths, resolved)
		}
		for _, path := range paths {
			if samePath(target, path) || strings.HasPrefix(strings.ToLower(target), strings.ToLower(filepath.Clean(path))+string(filepath.Separator)) {
				return fmt.Errorf("managed target overlaps protected input: %s", target)
			}
		}
	}
	return nil
}

func managedTarget(root, rel, ext string) (string, error) {
	if !managedPath.MatchString(rel) || filepath.IsAbs(rel) || filepath.ToSlash(filepath.Clean(rel)) != rel || !strings.HasSuffix(strings.ToLower(rel), ext) {
		return "", errors.New("use a portable repository-relative path with the matching extension")
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, "-") || strings.EqualFold(part, ".git") || reservedFilename.MatchString(part) || strings.HasSuffix(part, ".") {
			return "", errors.New("unsafe managed path component")
		}
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := targetParents(root, path); err != nil {
		return "", err
	}
	return path, nil
}

func plainDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("workspace and existing parent directories must not be links")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if !samePath(path, resolved) {
		return errors.New("directory resolves through a link or junction")
	}
	return nil
}

func targetParents(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return errors.New("managed path escapes workspace")
	}
	if err := plainDirectory(root); err != nil {
		return err
	}
	current := root
	parts := strings.Split(filepath.Dir(rel), string(filepath.Separator))
	for _, part := range parts {
		if part == "." {
			continue
		}
		current = filepath.Join(current, part)
		if _, err := os.Lstat(current); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		if err := plainDirectory(current); err != nil {
			return err
		}
	}
	return nil
}

func inspectUpdates(root string, files []updateFile) error {
	workspace, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer workspace.Close()
	total := 0
	for i := range files {
		file := &files[i]
		if err := targetParents(root, file.path); err != nil {
			return err
		}
		rel, err := filepath.Rel(root, file.path)
		if err != nil {
			return err
		}
		info, err := workspace.Lstat(rel)
		if errors.Is(err, os.ErrNotExist) {
			file.mode = 0644
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("managed target must be a regular file: %s", file.path)
		}
		file.existed = true
		file.mode = info.Mode().Perm()
		file.old, err = readRootBounded(workspace, rel)
		if err != nil {
			return err
		}
		total += len(file.old)
		if total > maxPackageBytes {
			return errors.New("existing managed files exceed total byte limit")
		}
	}
	return nil
}

func readRootBounded(root *os.Root, path string) ([]byte, error) {
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("managed target must be a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if len(raw) > maxFileBytes {
		return nil, errors.New("managed target exceeds file byte limit")
	}
	return raw, err
}

func checkAcceptedBaseline(file updateFile, accepted []byte, initial bool) error {
	if initial {
		if file.existed {
			return errors.New("initial preparation requires an absent baseline")
		}
	} else if !file.existed || !bytes.Equal(file.old, accepted) {
		return errors.New("working-tree baseline differs from accepted baseline; refusing to overwrite it")
	}
	return nil
}

func stageUpdate(workspace *os.Root, parent string, data []byte, mode os.FileMode) (string, error) {
	path := filepath.Join(parent, ".diffleaf-update-"+rand.Text())
	file, err := workspace.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err = file.Write(data); err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		workspace.Remove(path)
		return "", err
	}
	return path, nil
}

func replaceUpdates(root string, workspace *os.Root, files []updateFile) (resultErr error) {
	defer func() {
		for _, file := range files {
			if file.stage != "" {
				workspace.Remove(file.stage)
			}
			if file.backup != "" {
				workspace.Remove(file.backup)
			}
		}
	}()
	for i := range files {
		file := &files[i]
		if err := targetParents(root, file.path); err != nil {
			return err
		}
		parent := filepath.Dir(filepath.FromSlash(file.rel))
		if err := workspace.MkdirAll(parent, 0755); err != nil {
			return err
		}
		if err := targetParents(root, file.path); err != nil {
			return err
		}
		var err error
		file.stage, err = stageUpdate(workspace, parent, file.data, file.mode)
		if err != nil {
			return err
		}
		if file.existed {
			file.backup, err = stageUpdate(workspace, parent, file.old, file.mode)
			if err != nil {
				return err
			}
		}
	}
	for i, file := range files {
		err := targetParents(root, file.path)
		if err == nil {
			err = workspace.Rename(file.stage, filepath.FromSlash(file.rel))
		}
		if err == nil {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			prior := files[j]
			if prior.existed {
				if restoreErr := workspace.Rename(prior.backup, filepath.FromSlash(prior.rel)); restoreErr != nil {
					// Keep recovery bytes if the filesystem also rejects rollback.
					files[j].backup = ""
					err = errors.Join(err, fmt.Errorf("rollback failed; original retained at %s: %w", filepath.Join(root, prior.backup), restoreErr))
				}
			} else {
				err = errors.Join(err, workspace.Remove(filepath.FromSlash(prior.rel)))
			}
		}
		return fmt.Errorf("managed update failed (rollback attempted): %w", err)
	}
	return nil
}
