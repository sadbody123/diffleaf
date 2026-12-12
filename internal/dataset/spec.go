package dataset

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,79}$`)
var reservedFilename = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])(?:\.|$)`)

func decode(raw []byte, target any) error {
	return decodeLimited(raw, target, 256)
}

func decodeLimited(raw []byte, target any, maxDepth int) error {
	if !utf8.Valid(raw) {
		return errors.New("JSON must be UTF-8")
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if err := checkJSONValue(check, 0, maxDepth); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("expected exactly one JSON value")
	}
	return nil
}

// encoding/json accepts duplicate object keys by keeping the last value. That
// makes a source locator ambiguous, so reject duplicates before extraction.
func checkJSONValue(d *json.Decoder, depth, maxDepth int) error {
	if depth > maxDepth {
		return fmt.Errorf("JSON nesting exceeds %d levels", maxDepth)
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, container := token.(json.Delim)
	if !container {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return errors.New("JSON object keys must be unique")
			}
			seen[name] = true
		}
		if err := checkJSONValue(d, depth+1, maxDepth); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

func encoded(v any) []byte   { b, _ := json.MarshalIndent(v, "", "  "); return append(b, '\n') }
func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func valueHash(v any) string { return digest(encoded(v)) }

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("input must be a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("file exceeds byte budget")
	}
	return b, err
}

func ReadSpec(path string) (Spec, error) {
	var spec Spec
	raw, err := readBounded(path, 1<<20)
	if err != nil {
		return spec, err
	}
	if err = decode(raw, &spec); err != nil {
		return spec, err
	}
	return normalizeSpec(spec)
}

func normalizeSpec(s Spec) (Spec, error) {
	if s.Version != Version || !identifier.MatchString(s.Name) {
		return s, errors.New("spec requires version 1 and a simple dataset name")
	}
	if len(s.Sources) == 0 || len(s.Sources) > 16 || len(s.PrimaryKey) == 0 || len(s.PrimaryKey) > 16 {
		return s, errors.New("spec requires 1..16 sources and 1..16 primary_key fields")
	}
	if s.Budget.MaxBytes == 0 {
		s.Budget.MaxBytes = 8 << 20
	}
	if s.Budget.MaxRecords == 0 {
		s.Budget.MaxRecords = 10000
	}
	if s.Budget.MaxRequests == 0 {
		s.Budget.MaxRequests = 3
	}
	if s.Budget.TimeoutSeconds == 0 {
		s.Budget.TimeoutSeconds = 30
	}
	if s.Budget.MaxBytes < 1 || s.Budget.MaxBytes > maxFileBytes || s.Budget.MaxRecords < 1 || s.Budget.MaxRecords > 100000 || s.Budget.MaxRequests < 1 || s.Budget.MaxRequests > 10 || s.Budget.TimeoutSeconds < 1 || s.Budget.TimeoutSeconds > 120 {
		return s, errors.New("budget outside supported bounds")
	}
	seen := map[string]bool{}
	for i := range s.Sources {
		src := &s.Sources[i]
		if !identifier.MatchString(src.ID) || reservedFilename.MatchString(src.ID) || seen[strings.ToLower(src.ID)] {
			return s, errors.New("source IDs must be portable, case-insensitively unique identifiers")
		}
		seen[strings.ToLower(src.ID)] = true
		if (src.URL == "") == (src.File == "") {
			return s, errors.New("each source requires exactly one of url or file")
		}
		if src.URL != "" {
			if _, err := publicURL(src.URL); err != nil {
				return s, err
			}
		}
		if src.Format != "json" && src.Format != "csv" && src.Format != "jsonl" {
			return s, errors.New("format must be json, jsonl or csv")
		}
		if src.MinRecords == 0 {
			src.MinRecords = 1
		}
		if src.MinRecords < 1 || src.MinRecords > s.Budget.MaxRecords {
			return s, errors.New("min_records must be positive and within max_records")
		}
		if src.Format != "json" && (src.Records != "" || len(src.Each) != 0) {
			return s, errors.New("records/each selection is supported only for JSON")
		}
		if len(src.Each) > 4 {
			return s, errors.New("at most four each levels are supported")
		}
		if len(src.Fields) > 256 || len(src.Types) > 256 {
			return s, errors.New("at most 256 field mappings/conversions are supported")
		}
		for field, conversion := range src.Types {
			if field == "" || (conversion != "string" && conversion != "number" && conversion != "integer" && conversion != "boolean") {
				return s, errors.New("types supports string, number, integer and boolean")
			}
		}
		for field := range src.Fields {
			if field == "" {
				return s, errors.New("empty output field")
			}
		}
	}
	keys := map[string]bool{}
	for _, k := range s.PrimaryKey {
		if k == "" || keys[k] {
			return s, errors.New("primary_key fields must be non-empty and unique")
		}
		keys[k] = true
	}
	if _, err := compileSchema(s.Schema); err != nil {
		return s, err
	}
	return s, nil
}

type noExternalSchemas struct{}

func (noExternalSchemas) Load(u string) (any, error) {
	return nil, fmt.Errorf("external schema references are disabled: %s", u)
}
func compileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	var doc any
	if err := decode(raw, &doc); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.UseLoader(noExternalSchemas{})
	if err := c.AddResource("https://diffleaf.invalid/record.schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("https://diffleaf.invalid/record.schema.json")
}

func publicURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("source must be a credential-free HTTPS URL without a fragment")
	}
	for key := range u.Query() {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "password") || strings.Contains(lower, "signature") || lower == "key" || lower == "api_key" || lower == "apikey" {
			return nil, errors.New("credential-bearing query parameters are not supported")
		}
	}
	return u, nil
}

// File names identify transport locations, not extraction rules. Changing the
// local file from old.json to new.json must not look like a parser change.
func rulesHash(s Spec) string {
	copySpec := s
	copySpec.Sources = append([]Source(nil), s.Sources...)
	for i := range copySpec.Sources {
		copySpec.Sources[i].File = ""
	}
	copySpec.Budget = Budget{}
	return valueHash(copySpec)
}
