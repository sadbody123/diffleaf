// Produce exact license texts for modules linked by the standalone core and Go.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type module struct {
	Path, Version, Dir string
	Main               bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	goos := flag.String("goos", runtime.GOOS, "target OS whose linked modules are inspected")
	goarch := flag.String("goarch", runtime.GOARCH, "target architecture")
	flag.Parse()
	cmd := exec.Command("go", "list", "-deps", "-json", "./cmd/diffleaf")
	cmd.Env = append(os.Environ(), "GOOS="+*goos, "GOARCH="+*goarch, "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	modules := map[string]module{}
	for {
		var pkg struct{ Module *module }
		if err := d.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		if pkg.Module != nil && !pkg.Module.Main {
			modules[pkg.Module.Path] = *pkg.Module
		}
	}
	modules["Go"] = module{Path: "Go", Version: runtime.Version(), Dir: runtime.GOROOT()}
	keys := make([]string, 0, len(modules))
	for k := range modules {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var output bytes.Buffer
	output.WriteString("# Standalone core dependency license texts\n\n")
	for _, k := range keys {
		m := modules[k]
		entries, err := os.ReadDir(m.Dir)
		if err != nil {
			return err
		}
		found := false
		fmt.Fprintf(&output, "## %s %s\n\n", m.Path, m.Version)
		for _, entry := range entries {
			name := strings.ToUpper(entry.Name())
			if entry.IsDir() || !(strings.HasPrefix(name, "LICENSE") || strings.HasPrefix(name, "LICENCE") || strings.HasPrefix(name, "COPYING") || strings.HasPrefix(name, "NOTICE")) {
				continue
			}
			body, err := os.ReadFile(filepath.Join(m.Dir, entry.Name()))
			if err != nil {
				return err
			}
			fmt.Fprintf(&output, "### %s\n\n%s\n\n", entry.Name(), body)
			found = true
		}
		if !found {
			return fmt.Errorf("missing license text for %s; review before release", m.Path)
		}
	}
	_, err = os.Stdout.Write(output.Bytes())
	return err
}
