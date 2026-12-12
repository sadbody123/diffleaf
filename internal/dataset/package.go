package dataset

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func dataHash(records []Record) string {
	// Positions and collection time are evidence, not semantic data changes.
	rows := make([]map[string]any, 0, len(records))
	for _, r := range records {
		rows = append(rows, map[string]any{"source_id": r.SourceID, "key": r.Key, "values": r.Values})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		return a["source_id"].(string)+"\x00"+a["key"].(string) < b["source_id"].(string)+"\x00"+b["key"].(string)
	})
	return valueHash(rows)
}

func recordsJSONL(records []Record) []byte {
	var b bytes.Buffer
	for _, r := range records {
		raw, _ := json.Marshal(r)
		b.Write(raw)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func recordsCSV(records []Record) ([]byte, error) {
	fields := map[string]bool{}
	for _, r := range records {
		for f := range r.Values {
			fields[f] = true
		}
	}
	names := sortedKeys(fields)
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	header := []string{"source_id", "record_key"}
	for _, name := range names {
		header = append(header, "value:"+name)
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range records {
		row := []string{r.SourceID, r.Key}
		for _, name := range names {
			value, ok := r.Values[name]
			if !ok {
				row = append(row, "")
				continue
			}
			raw, _ := json.Marshal(value)
			row = append(row, string(raw))
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func writePackage(out string, files map[string][]byte) error {
	total := 0
	for name, raw := range files {
		total += len(raw)
		if len(raw) > maxFileBytes || total > maxPackageBytes {
			return fmt.Errorf("package exceeds supported file/total byte limit at %s; reduce the source scope", name)
		}
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0755); err != nil {
		return err
	}
	lock, err := os.OpenFile(abs+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("output locked: %w", err)
	}
	lock.Close()
	defer os.Remove(abs + ".lock")
	if _, err := os.Lstat(abs); !errors.Is(err, os.ErrNotExist) {
		return errors.New("output already exists or cannot be inspected; choose a new directory")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(abs), ".diffleaf-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	manifest := Manifest{Version: Version, Files: map[string]string{}}
	for _, name := range sortedKeys(files) {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			return errors.New("invalid package member")
		}
		path := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, files[name], 0600); err != nil {
			return err
		}
		manifest.Files[name] = digest(files[name])
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), encoded(manifest), 0600); err != nil {
		return err
	}
	return publishDirectory(tmp, abs)
}

func readMember(root, name string) ([]byte, error) {
	if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
		return nil, errors.New("unsafe package path")
	}
	current := root
	for _, part := range strings.Split(name, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("symlink package member")
		}
	}
	return readBounded(current, maxFileBytes)
}

// Verify verifies integrity AND re-extracts each valid source offline. Hashes
// alone would miss a fabricated field locator or inconsistent CSV projection.
func Verify(root string) (Snapshot, error) {
	var manifest Manifest
	var snapshot Snapshot
	var spec Spec
	raw, err := readMember(root, "manifest.json")
	if err != nil {
		return snapshot, err
	}
	if err := decode(raw, &manifest); err != nil {
		return snapshot, err
	}
	if manifest.Version != Version || len(manifest.Files) > 24 {
		return snapshot, errors.New("unsupported or oversized manifest")
	}
	files := map[string][]byte{}
	total := 0
	for _, name := range sortedKeys(manifest.Files) {
		b, err := readMember(root, name)
		if err != nil {
			return snapshot, err
		}
		total += len(b)
		if total > maxPackageBytes || digest(b) != manifest.Files[name] {
			return snapshot, fmt.Errorf("integrity check failed: %s", name)
		}
		files[name] = b
	}
	for _, name := range []string{"spec.json", "snapshot.json", "quality.json", "records.jsonl", "records.csv"} {
		if _, ok := files[name]; !ok {
			return snapshot, fmt.Errorf("missing required member %s", name)
		}
	}
	if err := decode(files["spec.json"], &spec); err != nil {
		return snapshot, err
	}
	spec, err = normalizeSpec(spec)
	if err != nil {
		return snapshot, err
	}
	if err := decode(files["snapshot.json"], &snapshot); err != nil {
		return snapshot, err
	}
	if snapshot.Version != Version || snapshot.Parser != ParserVersion || snapshot.Dataset != spec.Name || snapshot.SpecHash != valueHash(spec) || snapshot.RulesHash != rulesHash(spec) || len(snapshot.Sources) != len(spec.Sources) {
		return snapshot, errors.New("snapshot metadata does not match spec/parser")
	}
	known := map[string]bool{"spec.json": true, "snapshot.json": true, "quality.json": true, "records.jsonl": true, "records.csv": true}
	expected := []Record{}
	invalid := false
	for i, src := range spec.Sources {
		result := snapshot.Sources[i]
		kind := "local_import"
		if src.URL != "" {
			kind = "https"
		}
		if result.ID != src.ID || result.URL != src.URL || result.Kind != kind {
			return snapshot, errors.New("source identity mismatch")
		}
		if result.Path == "" {
			if result.Status != "invalid" || result.Error == "" || result.Records != 0 || result.Bytes != 0 || result.SHA256 != "" {
				return snapshot, errors.New("invalid missing-source state")
			}
			invalid = true
			continue
		}
		if result.Path != "raw/"+src.ID+".bin" {
			return snapshot, errors.New("invalid source path")
		}
		known[result.Path] = true
		body, ok := files[result.Path]
		if !ok || len(body) != result.Bytes || digest(body) != result.SHA256 {
			return snapshot, errors.New("source body missing or changed")
		}
		rows, extractErr := extract(src, body, spec)
		if extractErr != nil {
			if result.Status != "invalid" || result.Error == "" || result.Records != 0 {
				return snapshot, errors.New("invalid extraction incorrectly marked valid")
			}
			invalid = true
			continue
		}
		if result.Status != "valid" || result.Error != "" || result.Records != len(rows) {
			return snapshot, errors.New("source quality/count mismatch")
		}
		expected = append(expected, rows...)
	}
	if len(known) != len(files) {
		return snapshot, errors.New("unexpected package members")
	}
	if snapshot.Quality.Valid != !invalid || snapshot.Quality.Complete != !invalid || (len(snapshot.Quality.Errors) > 0) != invalid {
		return snapshot, errors.New("quality state mismatch")
	}
	if valueHash(expected) != valueHash(snapshot.Records) || dataHash(expected) != snapshot.DataHash {
		return snapshot, errors.New("records or field provenance do not match source replay")
	}
	csvData, err := recordsCSV(expected)
	if err != nil {
		return snapshot, err
	}
	if !bytes.Equal(files["records.csv"], csvData) || !bytes.Equal(files["records.jsonl"], recordsJSONL(expected)) || !bytes.Equal(files["quality.json"], encoded(snapshot.Quality)) {
		return snapshot, errors.New("export projection mismatch")
	}
	return snapshot, nil
}

// A baseline is deliberately a lightweight, reviewable Git artifact. It carries
// the original hashes and locators but cannot substitute for a full evidence
// package. Diff reports explicitly disclose this when a baseline file is used.
func ReadSnapshot(path string) (Snapshot, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Snapshot{}, false, err
	}
	if info.IsDir() {
		s, err := Verify(path)
		return s, true, err
	}
	var s Snapshot
	raw, err := readBounded(path, maxFileBytes)
	if err != nil {
		return s, false, err
	}
	if err := decode(raw, &s); err != nil {
		return s, false, err
	}
	if s.Version != Version || !identifier.MatchString(s.Dataset) || s.DataHash != dataHash(s.Records) || s.Parser == "" || s.RulesHash == "" || s.SpecHash == "" {
		return s, false, errors.New("invalid baseline snapshot")
	}
	seen := map[string]bool{}
	for _, r := range s.Records {
		key := r.SourceID + "\x00" + r.Key
		if seen[key] || r.Key == "" || !identifier.MatchString(r.SourceID) {
			return s, false, errors.New("invalid or duplicate baseline key")
		}
		seen[key] = true
	}
	return s, false, nil
}
