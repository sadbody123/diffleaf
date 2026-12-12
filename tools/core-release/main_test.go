package main

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTrialArchivePreservesBytesModeAndRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trial.zip")
	stamp := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	files := map[string][]byte{"diffleaf": []byte("executable fixture"), "examples/input.csv": []byte("id,name\na,example\n")}
	if err := writeZip(path, files, "diffleaf", stamp); err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range r.File {
		if entry.Name == "diffleaf" && entry.Mode().Perm() != 0755 {
			t.Fatal("Unix executable bit was lost")
		}
	}
	r.Close()
	dest := filepath.Join(dir, "extracted trial")
	if err := extractArchive(path, dest); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		actual, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(actual, want) {
			t.Fatalf("%s changed during packaging: %v", name, err)
		}
	}
	before, _ := describeAsset(path, "", "")
	if err := writeZip(path, map[string][]byte{"overwrite": nil}, "", stamp); err == nil {
		t.Fatal("archive was overwritten")
	}
	after, _ := describeAsset(path, "", "")
	if before.SHA256 != after.SHA256 {
		t.Fatal("failed overwrite changed archive")
	}
	if err := extractArchive(path, dest); err == nil {
		t.Fatal("existing destination was accepted")
	}
}

func TestArchiveRejectsTraversalAndSymlinks(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "C:/outside", `dir\outside`} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "malicious.zip")
			if err := writeZip(path, map[string][]byte{name: []byte("bad")}, "", time.Now()); err == nil {
				t.Fatal("unsafe archive creation accepted")
			}
			// Independently construct an invalid external ZIP to check extraction.
			f, err := os.Create(filepath.Join(dir, "external.zip"))
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			header := &zip.FileHeader{Name: name}
			header.SetMode(0644)
			entry, err := w.CreateHeader(header)
			if err != nil {
				t.Fatal(err)
			}
			entry.Write([]byte("bad"))
			w.Close()
			f.Close()
			if err := extractArchive(filepath.Join(dir, "external.zip"), filepath.Join(dir, "unpack")); err == nil {
				t.Fatal("unsafe archive extraction accepted")
			}
		})
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "symlink.zip")
	f, _ := os.Create(path)
	w := zip.NewWriter(f)
	header := &zip.FileHeader{Name: "link"}
	header.SetMode(os.ModeSymlink | 0777)
	entry, _ := w.CreateHeader(header)
	entry.Write([]byte("../outside"))
	w.Close()
	f.Close()
	if err := extractArchive(path, filepath.Join(dir, "unpack")); err == nil {
		t.Fatal("symlink archive extraction accepted")
	}
}

func TestReleaseInputs(t *testing.T) {
	for _, bad := range []string{"", "linux/amd64,linux/amd64", "linux/arm64", "../../x", "windows/amd64,"} {
		if _, err := parseTargets(bad); err == nil {
			t.Fatalf("invalid target %q accepted", bad)
		}
	}
	for _, bad := range []string{"v0.1.0", "v0.1.0-alpha.1 -X something", "../alpha.1"} {
		if versionPattern.MatchString(bad) {
			t.Fatalf("invalid prerelease %q accepted", bad)
		}
	}
}

func TestNativeTrialBundle(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	dir := t.TempDir()
	binary := "diffleaf"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	meta := release{Version: "v0.1.0-alpha.1", Commit: "test-source-identity", Go: runtime.Version()}
	if _, err := command([]string{"CGO_ENABLED=0", "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH}, "go", "build", "-ldflags", "-X main.version="+meta.Version+" -X main.commit="+meta.Commit, "-o", filepath.Join(dir, binary), "./cmd/diffleaf"); err != nil {
		t.Fatal(err)
	}
	files, err := bundleFiles(binary, filepath.Join(dir, binary), []byte("license collection tested separately"), meta, runtime.GOOS+"/"+runtime.GOARCH, "test fixture")
	if err != nil {
		t.Fatal(err)
	}
	if len(files["docs/datasets.md"]) == 0 || len(files["docs/managed-updates.md"]) == 0 || len(files["docs/releases/"+meta.Version+".md"]) == 0 {
		t.Fatal("the packaged CLI lacks its offline command or managed-update guides")
	}
	for name, body := range files {
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		for _, match := range inlineDocumentationLink.FindAllStringSubmatch(string(body), -1) {
			target := strings.TrimSuffix(strings.TrimPrefix(match[1], "<"), ">")
			u, err := url.Parse(target)
			if err != nil {
				t.Fatal(err)
			}
			if u.IsAbs() || u.Host != "" || u.Path == "" {
				continue
			}
			resolved := path.Clean(path.Join(path.Dir(name), u.Path))
			if _, exists := files[resolved]; !exists {
				t.Fatalf("bundled Markdown link is neither offline nor source-pinned: %s in %s", target, name)
			}
		}
	}
	archive := filepath.Join(dir, "trial.zip")
	if err := writeZip(archive, files, binary, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := smokeArchive(archive, filepath.Join(dir, "extracted trial"), binary, meta); err != nil {
		t.Fatal(err)
	}
}

func TestRequireSourceRejectsDifferentCleanHead(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	git := func(args ...string) string {
		t.Helper()
		args = append([]string{"-c", "user.name=Diffleaf release test", "-c", "user.email=release-test@example.invalid", "-c", "commit.gpgsign=false"}, args...)
		raw, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	git("init", "--quiet")
	file := filepath.Join(root, "tracked.txt")
	if err := os.WriteFile(file, []byte("first source"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "tracked.txt")
	git("commit", "--quiet", "-m", "first fixture revision")
	first := git("rev-parse", "HEAD")
	if err := requireSource(first); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("second source"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := requireSource(first); err == nil {
		t.Fatal("dirty source was accepted")
	}
	git("add", "tracked.txt")
	git("commit", "--quiet", "-m", "second fixture revision")
	if err := requireClean(); err != nil {
		t.Fatal(err)
	}
	if err := requireSource(first); err == nil {
		t.Fatal("a different clean HEAD was accepted as the captured source")
	}
	if err := requireSource(git("rev-parse", "HEAD")); err != nil {
		t.Fatal(err)
	}
}
