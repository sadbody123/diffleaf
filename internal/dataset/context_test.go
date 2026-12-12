package dataset

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func contextComparison(t *testing.T, spec Spec, oldBody, newBody string) (Diff, Snapshot, string, Snapshot, string) {
	t.Helper()
	before, oldRoot, err := captured(t, spec, oldBody)
	if err != nil {
		t.Fatal(err)
	}
	after, newRoot, err := captured(t, spec, newBody)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Compare(before, after)
	if err != nil {
		t.Fatal(err)
	}
	return d, before, oldRoot, after, newRoot
}

func assertContextBytes(t *testing.T, ctx *SourceContext, root string, expected string) {
	t.Helper()
	if ctx == nil || ctx.Status != "available" || !strings.Contains(ctx.Excerpt, expected) {
		t.Fatalf("original context missing %q: %+v", expected, ctx)
	}
	raw, err := readMember(root, ctx.Path)
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Excerpt != string(raw[ctx.StartByte:ctx.EndByte]) || ctx.SHA256 != digest(raw) || !utf8.ValidString(ctx.Excerpt) {
		t.Fatal("context is not the exact, correctly identified original UTF-8 slice")
	}
}

func TestSourceContextJSONOriginalTokensAndEscapedPointers(t *testing.T) {
	spec := testSpec()
	spec.Sources[0].Records = "/catalog"
	spec.Sources[0].Each = []string{"/models"}
	spec.Sources[0].Fields = map[string]string{"id": "$key", "value": "/limits/a~1b~0c"}
	old := "{\n  \"catalog\": {\"供应商\": {\"models\": {\"model/a\": {\"limits\": {\"a/b~c\": 42}}}}}\n}"
	newBody := strings.Replace(old, ": 42", ": 43", 1)
	d, before, oldRoot, after, newRoot := contextComparison(t, spec, old, newBody)
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	field := d.Changes[0].Fields[0]
	assertContextBytes(t, field.BeforeContext, oldRoot, `"a/b~c": 42`)
	assertContextBytes(t, field.AfterContext, newRoot, `"a/b~c": 43`)
	if field.AfterEvidence.Pointer != "/catalog/供应商/models/model~1a/limits/a~1b~0c" {
		t.Fatal("wrong nested field locator")
	}
	// A newly added map member also locates the original quoted object key.
	d, before, oldRoot, after, newRoot = contextComparison(t, spec, old, strings.Replace(old, "\"model/a\"", "\"model/b\"", 1))
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	for _, change := range d.Changes {
		for _, field := range change.Fields {
			if field.Field != "id" {
				continue
			}
			if field.AfterPresent {
				assertContextBytes(t, field.AfterContext, newRoot, `"model/b"`)
				if field.BeforeContext.Status != "not_present" {
					t.Fatal("absent field gained before evidence")
				}
			} else {
				assertContextBytes(t, field.BeforeContext, oldRoot, `"model/a"`)
				if field.AfterContext.Status != "not_present" {
					t.Fatal("removed field gained after evidence")
				}
			}
		}
	}
}

func TestSourceContextCSVPreservesQuotedMultilineRowAndHeader(t *testing.T) {
	spec := testSpec()
	spec.Sources[0].Format = "csv"
	spec.Sources[0].Fields = map[string]string{"id": "id", "value": "value"}
	spec.Sources[0].Types = map[string]string{"value": "integer"}
	old := "id,value,note\r\na,41,\"站点\r\n二楼\"\r\n"
	newBody := strings.Replace(old, ",41,", ",42,", 1)
	d, before, oldRoot, after, newRoot := contextComparison(t, spec, old, newBody)
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	f := d.Changes[0].Fields[0]
	assertContextBytes(t, f.BeforeContext, oldRoot, "a,41,\"站点\r\n二楼\"\r\n")
	assertContextBytes(t, f.AfterContext, newRoot, "a,42,\"站点\r\n二楼\"\r\n")
	if f.AfterContext.Header != "id,value,note\r\n" || f.AfterEvidence.Row != 2 || f.AfterEvidence.Column != "value" || f.AfterEvidence.Conversion != "integer" {
		t.Fatalf("CSV context lacks raw header/location/conversion: %+v", f)
	}
}

func TestSourceContextJSONLUsesPhysicalRows(t *testing.T) {
	spec := testSpec()
	spec.Sources[0].Format = "jsonl"
	old := "\n{\"id\":\"a\",\"value\":1}\r\n\n {\"id\":\"b\", \"value\":2}\n"
	d, before, oldRoot, after, newRoot := contextComparison(t, spec, old, strings.Replace(old, "\"value\":2", "\"value\":3", 1))
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	f := d.Changes[0].Fields[0]
	assertContextBytes(t, f.BeforeContext, oldRoot, `"value":2`)
	assertContextBytes(t, f.AfterContext, newRoot, `"value":3`)
	if f.AfterEvidence.Row != 4 || f.AfterContext.StartByte < strings.Index(old, ` {"id":"b"`) {
		t.Fatalf("JSONL context used record index instead of physical source row: %+v %+v", f.AfterEvidence, f.AfterContext)
	}
}

func TestSourceContextPreservesLargeAndPreciseNumberTokens(t *testing.T) {
	spec := testSpec()
	spec.Schema = json.RawMessage(`{"type":"object","required":["id","value"],"properties":{"id":{"type":"string"},"value":{"type":"number"}}}`)
	old := `[{"id":"a","value":1e400},{"id":"b","value":0.123456789012345678901234567890}]`
	newBody := `[{"id":"a","value":2e400},{"id":"b","value":0.123456789012345678901234567891}]`
	d, before, oldRoot, after, newRoot := contextComparison(t, spec, old, newBody)
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	for _, change := range d.Changes {
		f := change.Fields[0]
		assertContextBytes(t, f.AfterContext, newRoot, `"value":`)
		if change.Key == `["a"]` && !strings.Contains(f.AfterContext.Excerpt, "2e400") {
			t.Fatal("large exponent was converted or lost")
		}
		if change.Key == `["b"]` && !strings.Contains(f.AfterContext.Excerpt, "0.123456789012345678901234567891") {
			t.Fatal("precise number was rounded or lost")
		}
	}
}

func TestSourceContextMetadataAndOldDiffUnavailable(t *testing.T) {
	d, before, oldRoot, after, newRoot := contextComparison(t, testSpec(), `[{"id":"a","value":1}]`, `[{"id":"a","value":2}]`)
	if err := AttachSourceContexts(&d, before, filepath.Join(oldRoot, "snapshot.json"), after, newRoot); err != nil {
		t.Fatal(err)
	}
	f := d.Changes[0].Fields[0]
	if f.BeforeContext.Status != "unavailable" || f.BeforeContext.Excerpt != "" || !strings.Contains(f.BeforeContext.Reason, "metadata-only") {
		t.Fatal("metadata-only source invented original bytes")
	}
	assertContextBytes(t, f.AfterContext, newRoot, `"value":2`)
	oldDiff, _ := Compare(before, after)
	for _, format := range []string{"html", "markdown"} {
		raw, err := Report(oldDiff, format)
		if err != nil || !strings.Contains(string(raw), "this diff does not include saved source context") {
			t.Fatalf("old diff report compatibility: %s %v", format, err)
		}
	}
}

func TestSourceContextRejectsCorruptionOrFabricatedComparison(t *testing.T) {
	for _, mode := range []string{"raw", "snapshot", "field", "locator", "diff_hash", "wrong_package"} {
		t.Run(mode, func(t *testing.T) {
			d, before, oldRoot, after, newRoot := contextComparison(t, testSpec(), `[{"id":"a","value":1}]`, `[{"id":"a","value":2}]`)
			switch mode {
			case "raw":
				if err := os.WriteFile(filepath.Join(newRoot, "raw", "public.bin"), []byte(`[{"id":"a","value":9}]`), 0600); err != nil {
					t.Fatal(err)
				}
			case "snapshot":
				after.CapturedAt = "forged"
			case "field":
				d.Changes[0].Fields[0].After = json.Number("99")
			case "locator":
				d.Changes[0].Fields[0].AfterEvidence.Pointer = "/0/id"
			case "diff_hash":
				d.AfterHash = "unrelated"
			case "wrong_package":
				newRoot = oldRoot
			}
			if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err == nil {
				t.Fatal("untrusted input obtained a verified-looking context")
			}
		})
	}
}

func TestSourceContextLimitsAndReportEscaping(t *testing.T) {
	spec := testSpec()
	spec.Schema = json.RawMessage(`{"type":"object","required":["id","value"],"properties":{"id":{"type":"string"},"value":{"type":"string"}}}`)
	marker := "</pre><script>alert(1)</script>[link](javascript:x) @everyone `ticks` 中文"
	oldBody := `[{"id":"a","value":` + strconvJSON(marker+strings.Repeat("长", 3000)) + `}]`
	newBody := strings.Replace(oldBody, "alert(1)", "alert(2)", 1)
	d, before, oldRoot, after, newRoot := contextComparison(t, spec, oldBody, newBody)
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	ctx := d.Changes[0].Fields[0].AfterContext
	assertContextBytes(t, ctx, newRoot, "alert(2)")
	if !ctx.Truncated || len(ctx.Excerpt) > maxContextExcerpt {
		t.Fatal("large value was not bounded and marked truncated")
	}
	for _, format := range []string{"html", "markdown"} {
		raw, err := Report(d, format)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "<script>") || strings.Contains(string(raw), "</pre><script>") || !strings.Contains(string(raw), "&lt;script&gt;") {
			t.Fatalf("unescaped source content in %s", format)
		}
	}
	// The total cap is shared across both sides and all fields, not per source.
	rowsBefore, rowsAfter := []map[string]any{}, []map[string]any{}
	for i := 0; i < 200; i++ {
		rowsBefore = append(rowsBefore, map[string]any{"id": string(rune(0x1000 + i)), "value": strings.Repeat("甲", 1500)})
		rowsAfter = append(rowsAfter, map[string]any{"id": string(rune(0x1000 + i)), "value": strings.Repeat("乙", 1500)})
	}
	d, before, oldRoot, after, newRoot = contextComparison(t, spec, string(encoded(rowsBefore)), string(encoded(rowsAfter)))
	if err := AttachSourceContexts(&d, before, oldRoot, after, newRoot); err != nil {
		t.Fatal(err)
	}
	total, unavailable := 0, false
	for _, change := range d.Changes {
		for _, field := range change.Fields {
			for _, context := range []*SourceContext{field.BeforeContext, field.AfterContext} {
				total += len(context.Excerpt) + len(context.Header)
				unavailable = unavailable || context.Status == "unavailable"
			}
		}
	}
	if total > maxDiffContextBytes || !unavailable {
		t.Fatalf("diff context budget failed: total=%d unavailable=%v", total, unavailable)
	}
}

func strconvJSON(value string) string {
	raw, _ := json.Marshal(value)
	return strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(raw))
}
