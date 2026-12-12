package dataset

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testSpec() Spec {
	return Spec{Version: 1, Name: "test", PrimaryKey: []string{"id"}, Schema: json.RawMessage(`{"type":"object","required":["id","value"],"additionalProperties":false,"properties":{"id":{"type":"string","minLength":1},"value":{"type":"integer","minimum":0}}}`), Sources: []Source{{ID: "public", File: "input.json", Format: "json"}}}
}

func captured(t *testing.T, spec Spec, body string) (Snapshot, string, error) {
	t.Helper()
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, spec.Sources[0].File), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(base, "package")
	s, err := capture(context.Background(), spec, base, out, fetcher{})
	return s, out, err
}

func TestCaptureReplayDiffAndOrder(t *testing.T) {
	spec := testSpec()
	a, aroot, err := captured(t, spec, `[{"id":"a","value":1},{"id":"b","value":2}]`)
	if err != nil {
		t.Fatal(err)
	}
	b, broot, err := captured(t, spec, `[{"id":"c","value":3},{"id":"a","value":4}]`)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{aroot, broot} {
		if _, err := Verify(root); err != nil {
			t.Fatal(err)
		}
	}
	d, err := Compare(a, b)
	if err != nil || d.Blocked || len(d.Changes) != 3 {
		t.Fatalf("diff: %+v %v", d, err)
	}
	if d.Changes[0].Fields[0].BeforeEvidence.Pointer != "/0/value" || d.Changes[0].Fields[0].AfterEvidence.Pointer != "/1/value" {
		t.Fatalf("incorrect locators: %+v", d.Changes[0])
	}
	if d.Changes[1].Kind != "removal_proposed" {
		t.Fatal("removal was not a proposal")
	}
	reordered, _, err := captured(t, spec, `[{"id":"b","value":2},{"value":1,"id":"a"}]`)
	if err != nil {
		t.Fatal(err)
	}
	d, _ = Compare(a, reordered)
	if len(d.Changes) != 0 || a.DataHash != reordered.DataHash || !d.SourceChanged {
		t.Fatalf("order caused semantic diff: %+v", d)
	}
}

func TestInvalidInputsNeverProposeDeletion(t *testing.T) {
	before, _, err := captured(t, testSpec(), `[{"id":"a","value":1}]`)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"empty": "[]", "truncated": `[{"id":"a"`, "duplicate": `[{"id":"a","value":1},{"id":"a","value":2}]`,
		"missing": `[{"id":"a"}]`, "scalar type": `[{"id":"a","value":"1"}]`, "range": `[{"id":"a","value":-1}]`, "extra": `[{"id":"a","value":1,"new":true}]`, "trailing": `[] []`,
		"duplicate member": `[{"id":"a","value":1,"value":2}]`,
	} {
		t.Run(name, func(t *testing.T) {
			after, root, err := captured(t, testSpec(), body)
			if err == nil || after.Quality.Valid {
				t.Fatal("invalid capture accepted")
			}
			if _, err := Verify(root); err != nil {
				t.Fatalf("diagnostic package invalid: %v", err)
			}
			d, err := Compare(before, after)
			if err != nil || !d.Blocked || len(d.Changes) != 0 {
				t.Fatalf("unsafe diff: %+v %v", d, err)
			}
		})
	}
}

func TestOversizedPackageDoesNotPublish(t *testing.T) {
	root := filepath.Join(t.TempDir(), "package")
	if err := writePackage(root, map[string][]byte{"snapshot.json": make([]byte, maxFileBytes+1)}); err == nil {
		t.Fatal("oversized package published")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("failed write left output directory")
	}
}

func TestPortableSourceNamesAndStableMapKeys(t *testing.T) {
	for _, id := range []string{"PUBLIC", "CON", "nul.data", "LPT1"} {
		s := testSpec()
		s.Sources = append(s.Sources, Source{ID: id, File: "other.json", Format: "json"})
		if _, err := normalizeSpec(s); err == nil {
			t.Fatalf("nonportable source accepted: %s", id)
		}
	}
	s := testSpec()
	s.Sources[0].Fields = map[string]string{"id": "$key", "value": "/value"}
	if _, _, err := captured(t, s, `[{"value":1}]`); err == nil {
		t.Fatal("array index used as stable key")
	}
}

func TestCSVAndJSONLProvenance(t *testing.T) {
	spec := testSpec()
	spec.Sources[0].Format = "csv"
	spec.Sources[0].Types = map[string]string{"value": "integer"}
	s, root, err := captured(t, spec, "id,value\r\na,42\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(root); err != nil {
		t.Fatal(err)
	}
	loc := s.Records[0].Evidence["value"]
	if loc.Row != 2 || loc.Column != "value" || loc.Conversion != "integer" {
		t.Fatalf("bad CSV locator: %+v", loc)
	}
	for _, bad := range []string{"id,id\na,b\n", "id,value\na,4,5\n", "id,value\na,4.2\n"} {
		if _, _, err := captured(t, spec, bad); err == nil {
			t.Fatal("invalid CSV accepted")
		}
	}
	spec = testSpec()
	spec.Sources[0].Format = "jsonl"
	s, root, err = captured(t, spec, "\n{\"id\":\"a\",\"value\":1}\n\n{\"id\":\"b\",\"value\":2}\n")
	if err != nil {
		t.Fatal(err)
	}
	if s.Records[1].Evidence["value"].Row != 4 {
		t.Fatal("JSONL line missing")
	}
	if _, err := Verify(root); err != nil {
		t.Fatal(err)
	}
}

func TestNestedMapSelectionAndEscapedPointers(t *testing.T) {
	spec := testSpec()
	spec.Sources[0].Records = "/catalog"
	spec.Sources[0].Each = []string{"/models"}
	spec.Sources[0].Fields = map[string]string{"id": "$key", "value": "/limits/a~1b~0c"}
	s, root, err := captured(t, spec, `{"catalog":{"provider":{"models":{"model/a":{"limits":{"a/b~c":42}}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if s.Records[0].Evidence["value"].Pointer != "/catalog/provider/models/model~1a/limits/a~1b~0c" {
		t.Fatal("bad pointer")
	}
	if _, err := Verify(root); err != nil {
		t.Fatal(err)
	}
}

func rewriteMember(t *testing.T, root, name string, value any) {
	t.Helper()
	raw := encoded(value)
	if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	b, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := decode(b, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Files[name] = digest(raw)
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), encoded(manifest), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestVerificationRejectsFabricatedEvidenceEvenWithUpdatedHashes(t *testing.T) {
	for _, kind := range []string{"value", "pointer", "quality", "count", "csv", "path", "missing", "hash"} {
		t.Run(kind, func(t *testing.T) {
			s, root, err := captured(t, testSpec(), `[{"id":"a","value":1}]`)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "value":
				s.Records[0].Values["value"] = json.Number("99")
				s.DataHash = dataHash(s.Records)
				rewriteMember(t, root, "snapshot.json", s)
			case "pointer":
				loc := s.Records[0].Evidence["value"]
				loc.Pointer = "/0/id"
				s.Records[0].Evidence["value"] = loc
				rewriteMember(t, root, "snapshot.json", s)
			case "quality":
				s.Quality.Valid = false
				rewriteMember(t, root, "snapshot.json", s)
			case "count":
				s.Sources[0].Records = 900
				rewriteMember(t, root, "snapshot.json", s)
			case "csv":
				rewriteMember(t, root, "records.csv", "forged")
			case "path":
				s.Sources[0].Path = "../outside"
				rewriteMember(t, root, "snapshot.json", s)
			case "missing":
				if err := os.Remove(filepath.Join(root, "raw", "public.bin")); err != nil {
					t.Fatal(err)
				}
			case "hash":
				if err := os.WriteFile(filepath.Join(root, "raw", "public.bin"), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Verify(root); err == nil {
				t.Fatal("tampering accepted")
			}
		})
	}
}

func TestExternalSchemasAndUnsafeURLsRejected(t *testing.T) {
	for _, ref := range []string{"https://example.com/schema", "file:///etc/passwd"} {
		s := testSpec()
		s.Schema = json.RawMessage(fmt.Sprintf(`{"$ref":%q}`, ref))
		if _, err := normalizeSpec(s); err == nil {
			t.Fatal("external schema allowed")
		}
	}
	for _, url := range []string{"http://example.com", "https://user:pass@example.com", "https://example.com?token=secret", "https://example.com#fragment"} {
		s := testSpec()
		s.Sources[0].File = ""
		s.Sources[0].URL = url
		if _, err := normalizeSpec(s); err == nil {
			t.Fatal("unsafe URL allowed")
		}
	}
	// This uses the real production transport, so loopback is rejected before
	// connection. No test bypass is exposed through the public CLI.
	s, _ := normalizeSpec(testSpec())
	s.Sources[0].URL = "https://127.0.0.1/data"
	s.Sources[0].File = ""
	if _, err := (fetcher{}).fetch(context.Background(), s.Sources[0], s.Budget); err == nil {
		t.Fatal("private destination allowed")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestNetworkBudgetsRedirectsAndPartialFailures(t *testing.T) {
	spec, _ := normalizeSpec(testSpec())
	spec.Sources[0].File = ""
	spec.Sources[0].URL = "https://public.example/data"
	spec.Budget.MaxRequests = 2
	for _, kind := range []string{"rate", "redirect", "partial", "bytes", "timeout", "link", "read failure"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			budget := spec.Budget
			budget.MaxBytes = 16
			f := fetcher{transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				switch kind {
				case "rate":
					return response(429, "slow"), nil
				case "redirect":
					v := response(302, "")
					v.Header.Set("Location", "https://127.0.0.1/private")
					return v, nil
				case "partial":
					return response(206, "[]"), nil
				case "link":
					v := response(200, "[]")
					v.Header.Set("Link", `<https://public.example/data?page=2>; rel="next"`)
					return v, nil
				case "read failure":
					v := response(200, "")
					v.Body = io.NopCloser(brokenReader{})
					return v, nil
				case "bytes":
					return response(200, strings.Repeat("x", 17)), nil
				case "timeout":
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return nil, nil
			})}
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			if _, err := f.fetch(ctx, spec.Sources[0], budget); err == nil {
				t.Fatal("bad response accepted")
			}
			if calls > 2 {
				t.Fatal("request budget exceeded")
			}
		})
	}
	calls := 0
	recovering := fetcher{transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return response(429, "retry"), nil
		}
		return response(200, `[{"id":"a","value":1}]`), nil
	})}
	if _, err := recovering.fetch(context.Background(), spec.Sources[0], spec.Budget); err != nil || calls != 2 {
		t.Fatalf("bounded retry did not recover: %v, calls=%d", err, calls)
	}
	spec.Sources = append(spec.Sources, Source{ID: "second", URL: "https://other.example/data", Format: "json", MinRecords: 1})
	f := fetcher{transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "other.example" {
			return response(403, "denied"), nil
		}
		return response(200, `[{"id":"a","value":1}]`), nil
	})}
	s, err := capture(context.Background(), spec, t.TempDir(), filepath.Join(t.TempDir(), "package"), f)
	if err == nil || s.Quality.Complete || len(s.Records) != 1 {
		t.Fatalf("partial capture: %+v %v", s, err)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestConcurrentCaptureDoesNotReplaceOutput(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "input.json"), []byte(`[{"id":"a","value":1}]`), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(base, "package")
	var successes atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := capture(context.Background(), testSpec(), base, out, fetcher{}); err == nil {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("successful writers: %d", successes.Load())
	}
	if _, err := Verify(out); err != nil {
		t.Fatal(err)
	}
}

func TestRulesChangesAndReportEscaping(t *testing.T) {
	a, _, err := captured(t, testSpec(), `[{"id":"a","value":1}]`)
	if err != nil {
		t.Fatal(err)
	}
	b := a
	b.RulesHash = "changed"
	d, _ := Compare(a, b)
	if !d.Blocked || !d.RulesChanged || d.SourceChanged {
		t.Fatal("rule change misclassified")
	}
	b = a
	b.Parser = "next"
	d, _ = Compare(a, b)
	if !d.ParserChanged || !d.Blocked {
		t.Fatal("parser change misclassified")
	}
	d.Changes = []Change{{Kind: "added", Key: `<script>alert(1)</script>`, Fields: []FieldChange{{Field: "[link](javascript:bad)", After: `<img src=x onerror=alert(1)>`, AfterPresent: true}}}}
	for _, format := range []string{"html", "markdown"} {
		raw, err := Report(d, format)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("<script>")) || bytes.Contains(raw, []byte("<img src=")) {
			t.Fatal("report injection")
		}
		if !bytes.Contains(raw, []byte("&lt;img")) && !bytes.Contains(raw, []byte(`\u003cimg`)) {
			t.Fatal("escaped field value missing from report")
		}
	}
}

func TestCLIDemoBaselineAndImmutability(t *testing.T) {
	base := t.TempDir()
	out := filepath.Join(base, "demo")
	var stdout bytes.Buffer
	if err := Run(context.Background(), []string{"demo", "--out", out}, &stdout); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), []string{"demo", "--out", out}, &stdout); err == nil {
		t.Fatal("demo overwrote existing output")
	}
	diffPath := filepath.Join(base, "diff.json")
	if err := Run(context.Background(), []string{"diff", "--out", diffPath, filepath.Join(out, "before", "snapshot.json"), filepath.Join(out, "after")}, &stdout); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(diffPath)
	if !bytes.Contains(raw, []byte("metadata only")) {
		t.Fatal("baseline evidence limitation omitted")
	}
	if err := Run(context.Background(), []string{"report", "--out", filepath.Join(base, "report.html"), diffPath}, &stdout); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), []string{"diff", filepath.Join(out, "before"), filepath.Join(out, "failed")}, &stdout); err == nil {
		t.Fatal("blocked diff exited successfully")
	}
}
