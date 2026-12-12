// Build trial archives locally or on native CI runners using only Go and Git.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

type asset struct {
	Name       string `json:"name"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	Target     string `json:"target,omitempty"`
	Validation string `json:"validation"`
}

type release struct {
	Version string  `json:"version"`
	Commit  string  `json:"source_commit"`
	Go      string  `json:"go_version"`
	Assets  []asset `json:"assets"`
}

var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+-(alpha|beta|rc)\.[0-9]+$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	version := flag.String("version", "", "prerelease version, e.g. v0.1.0-alpha.1")
	out := flag.String("out", "", "new output directory")
	targetsFlag := flag.String("targets", "windows/amd64,linux/amd64,darwin/arm64", "comma-separated supported targets")
	flag.Parse()
	if !versionPattern.MatchString(*version) || *out == "" || flag.NArg() != 0 {
		return errors.New("requires --version vX.Y.Z-alpha.N (or beta/rc) and --out new-directory")
	}
	targets, err := parseTargets(*targetsFlag)
	if err != nil {
		return err
	}
	status, err := command(nil, "git", "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(status)) != 0 {
		return errors.New("release builds require a clean committed checkout; use an ignored output directory")
	}
	rev, err := command(nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	date, err := command(nil, "git", "show", "-s", "--format=%cI", "HEAD")
	if err != nil {
		return err
	}
	stamp, err := time.Parse(time.RFC3339, strings.TrimSpace(string(date)))
	if err != nil {
		return err
	}
	destination, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("release output exists or cannot be inspected; choose a new directory")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return err
	}
	lock, err := os.OpenFile(destination+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	lock.Close()
	defer os.Remove(destination + ".lock")
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return errors.New("release output was created by another writer")
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".core-release-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := requireSource(strings.TrimSpace(string(rev))); err != nil {
		return err
	}
	meta := release{Version: *version, Commit: strings.TrimSpace(string(rev)), Go: runtime.Version(), Assets: []asset{}}
	for _, target := range targets {
		if err := requireSource(meta.Commit); err != nil {
			return err
		}
		parts := strings.Split(target, "/")
		name := "diffleaf-" + *version + "-" + strings.ReplaceAll(target, "/", "-") + ".zip"
		binary := "diffleaf"
		if parts[0] == "windows" {
			binary += ".exe"
		}
		buildDir, err := os.MkdirTemp(stage, "build-")
		if err != nil {
			return err
		}
		env := []string{"CGO_ENABLED=0", "GOOS=" + parts[0], "GOARCH=" + parts[1]}
		flags := "-s -w -X main.version=" + *version + " -X main.commit=" + meta.Commit
		if _, err := command(env, "go", "build", "-trimpath", "-ldflags", flags, "-o", filepath.Join(buildDir, binary), "./cmd/diffleaf"); err != nil {
			return err
		}
		// The license collector runs on the host; only its go-list query targets
		// the archive's platform. Running a foreign go-run binary would fail.
		licenses, err := command([]string{"CGO_ENABLED=0", "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}, "go", "run", "./tools/core-licenses", "--goos", parts[0], "--goarch", parts[1])
		if err != nil {
			return err
		}
		validation := "cross-compiled; native execution pending"
		if target == runtime.GOOS+"/"+runtime.GOARCH {
			validation = "native extracted archive smoke passed; clean OS/hosted acceptance pending"
		}
		files, err := bundleFiles(binary, filepath.Join(buildDir, binary), licenses, meta, target, validation)
		if err != nil {
			return err
		}
		if err := requireSource(meta.Commit); err != nil {
			return err
		}
		archive := filepath.Join(stage, name)
		if err := writeZip(archive, files, binary, stamp); err != nil {
			return err
		}
		if target == runtime.GOOS+"/"+runtime.GOARCH {
			if err := smokeArchive(archive, filepath.Join(buildDir, "extracted trial"), binary, meta); err != nil {
				return fmt.Errorf("%s smoke: %w", target, err)
			}
		}
		item, err := describeAsset(archive, target, validation)
		if err != nil {
			return err
		}
		meta.Assets = append(meta.Assets, item)
		if err := os.RemoveAll(buildDir); err != nil {
			return err
		}
		fmt.Printf("%s: %s\n", name, validation)
	}
	if err := requireSource(meta.Commit); err != nil {
		return err
	}
	sourceName := "diffleaf-" + *version + "-source.zip"
	if _, err := command(nil, "git", "archive", "--format=zip", "--output="+filepath.Join(stage, sourceName), meta.Commit); err != nil {
		return err
	}
	source, err := describeAsset(filepath.Join(stage, sourceName), "", "exact tracked source at source_commit")
	if err != nil {
		return err
	}
	meta.Assets = append(meta.Assets, source)
	notes, err := os.ReadFile("docs/releases/" + meta.Version + ".md")
	if err != nil {
		return err
	}
	// Release pages resolve relative Markdown links differently from source
	// documents. Pin the trial instructions to this exact source revision.
	notesText := strings.ReplaceAll(string(notes), "](../", "](https://github.com/sadbody123/diffleaf/blob/"+meta.Commit+"/docs/")
	notesText += "\nSource commit: `" + meta.Commit + "`. Download matching source and SHA256SUMS alongside the platform archive.\n"
	if err := os.WriteFile(filepath.Join(stage, "release-notes.md"), []byte(notesText), 0644); err != nil {
		return err
	}
	notesAsset, err := describeAsset(filepath.Join(stage, "release-notes.md"), "", "release notes with source-pinned links")
	if err != nil {
		return err
	}
	meta.Assets = append(meta.Assets, notesAsset)
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	manifestName := "release.json"
	if len(targets) == 1 {
		manifestName = "release-" + strings.ReplaceAll(targets[0], "/", "-") + ".json"
	}
	if err := os.WriteFile(filepath.Join(stage, manifestName), append(raw, '\n'), 0644); err != nil {
		return err
	}
	manifest, err := describeAsset(filepath.Join(stage, manifestName), "", "")
	if err != nil {
		return err
	}
	var sums strings.Builder
	for _, a := range append(meta.Assets, manifest) {
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.Name)
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	if err := requireSource(meta.Commit); err != nil {
		return err
	}
	return os.Rename(stage, destination)
}

func requireSource(expectedCommit string) error {
	if err := requireClean(); err != nil {
		return err
	}
	actual, err := command(nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(actual)) != expectedCommit {
		return errors.New("source commit changed during packaging; no release was published")
	}
	return nil
}

func requireClean() error {
	status, err := command(nil, "git", "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(status)) != 0 {
		return errors.New("checkout changed during packaging or output directory is not ignored; no release was published")
	}
	return nil
}

func parseTargets(value string) ([]string, error) {
	allowed := map[string]bool{"windows/amd64": true, "linux/amd64": true, "darwin/arm64": true}
	seen := map[string]bool{}
	targets := strings.Split(value, ",")
	for _, target := range targets {
		if !allowed[target] || seen[target] {
			return nil, fmt.Errorf("unsupported or duplicate target %q", target)
		}
		seen[target] = true
	}
	return targets, nil
}

func command(env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.Command(program, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", program, strings.Join(args, " "), err)
	}
	return raw, nil
}

func bundleFiles(binary, path string, licenses []byte, meta release, target, validation string) (map[string][]byte, error) {
	files := map[string][]byte{"DEPENDENCY-LICENSES.txt": licenses}
	var err error
	files[binary], err = os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md", "docs/install.md", "docs/datasets.md", "docs/trial-guide.md", "docs/demo-script.md", "docs/managed-updates.md", "docs/releases/" + meta.Version + ".md"} {
		files[name], err = os.ReadFile(name)
		if err != nil {
			return nil, err
		}
	}
	tracked, err := command(nil, "git", "ls-files", "-z", "--", "examples/datasets")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(strings.TrimSuffix(string(tracked), "\x00"), "\x00") {
		info, err := os.Lstat(filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("example is not a regular file: %s", name)
		}
		files[name], err = os.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
	}
	files["README.md"] = []byte(fmt.Sprintf("# Diffleaf %s\n\nReview external data updates before accepting them. / 审阅外部数据更新。\n\nTarget: `%s`\n\nValidation: **%s**\n\n1. Read [installation and checksums](docs/install.md).\n2. Run `./%s dataset demo --out review-demo` and open `review-demo/report.html` and `review-demo/blocked.html`.\n3. Follow the [two-example trial](docs/trial-guide.md) and [75-second demo](docs/demo-script.md).\n4. Preview ordinary JSON/CSV catalog files with [managed updates](docs/managed-updates.md).\n5. Read [alpha limitations](docs/releases/%s.md) before using your own data.\n\nNo API key or additional runtime is needed for the offline examples. Package, diff and report paths must be new. Explicit `prepare-update` can replace declared working-tree files; it never commits or merges.\n\nSource commit: `%s`. Matching source is provided as `diffleaf-%s-source.zip` alongside this archive. License: AGPL-3.0-only; see LICENSE and DEPENDENCY-LICENSES.txt.\n", meta.Version, target, validation, binary, meta.Version, meta.Commit, meta.Version))
	files["BUILD.json"], err = json.MarshalIndent(map[string]string{"version": meta.Version, "source_commit": meta.Commit, "go_version": meta.Go, "target": target, "validation": validation}, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := pinUnbundledDocumentation(files, meta.Commit); err != nil {
		return nil, err
	}
	return files, nil
}

func writeZip(path string, files map[string][]byte, executable string, stamp time.Time) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	w := zip.NewWriter(f)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			w.Close()
			f.Close()
			return fmt.Errorf("unsafe archive member %q", name)
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: stamp.UTC()}
		h.SetMode(0644)
		if name == executable {
			h.SetMode(0755)
		}
		entry, err := w.CreateHeader(h)
		if err == nil {
			_, err = entry.Write(files[name])
		}
		if err != nil {
			w.Close()
			f.Close()
			return err
		}
	}
	return errors.Join(w.Close(), f.Close())
}

func describeAsset(path, target, validation string) (asset, error) {
	f, err := os.Open(path)
	if err != nil {
		return asset{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return asset{Name: filepath.Base(path), SHA256: fmt.Sprintf("%x", h.Sum(nil)), Bytes: n, Target: target, Validation: validation}, err
}
