package main

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// These are the inline Markdown links used by the shipped guides. Angle-wrapped
// destinations are included so a future guide may link to a filename with spaces.
var inlineDocumentationLink = regexp.MustCompile(`\]\((<[^>]+>|[^)\s]+)\)`)

// Keep shipped guides usable offline without copying developer ledgers and
// workflow sources into platform ZIPs. Repository-only targets point to the
// exact matching source revision; a typo must fail packaging, not become a 404.
func pinUnbundledDocumentation(files map[string][]byte, commit string) error {
	for name, raw := range files {
		if !strings.HasSuffix(name, ".md") {
			continue
		}
		var linkErr error
		files[name] = inlineDocumentationLink.ReplaceAllFunc(raw, func(match []byte) []byte {
			if linkErr != nil {
				return match
			}
			target := strings.TrimSuffix(strings.TrimPrefix(string(match), "]("), ")")
			target = strings.TrimSuffix(strings.TrimPrefix(target, "<"), ">")
			u, err := url.Parse(target)
			if err != nil {
				linkErr = fmt.Errorf("invalid bundled Markdown link in %s: %w", name, err)
				return match
			}
			if u.IsAbs() || u.Host != "" || u.Path == "" {
				return match
			}
			targetPath := path.Clean(path.Join(path.Dir(name), u.Path))
			if path.IsAbs(u.Path) || targetPath == ".." || strings.HasPrefix(targetPath, "../") || strings.ContainsAny(targetPath, "\\:") {
				linkErr = fmt.Errorf("bundled Markdown link escapes the repository: %s in %s", target, name)
				return match
			}
			if _, shipped := files[targetPath]; shipped {
				return match
			}
			info, err := os.Stat(filepath.FromSlash(targetPath))
			if err != nil || !info.Mode().IsRegular() {
				linkErr = fmt.Errorf("bundled Markdown link has no repository file: %s in %s", target, name)
				return match
			}
			source := url.URL{Scheme: "https", Host: "github.com", Path: "/sadbody123/diffleaf/blob/" + commit + "/" + targetPath, RawQuery: u.RawQuery, Fragment: u.Fragment}
			return []byte("](" + source.String() + ")")
		})
		if linkErr != nil {
			return linkErr
		}
	}
	return nil
}
