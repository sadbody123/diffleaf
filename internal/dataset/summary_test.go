package dataset

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReportSummaryNormalAndBlocked(t *testing.T) {
	d := Diff{Version: Version, Dataset: "models", SourceChanged: true, Changes: []Change{{Kind: "changed", SourceID: "catalog", Key: "atlas", Fields: []FieldChange{{Field: "context", BeforePresent: true, AfterPresent: true, Before: 32000, After: 64000, BeforeEvidence: &Location{SourceID: "catalog", Pointer: "/models/atlas/context"}, AfterEvidence: &Location{SourceID: "catalog", Pointer: "/models/atlas/context"}}}}}}
	raw, err := ReportSummary(d)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Data update: models", "Record changes: **1**", "32000 → 64000", "/models/atlas/context", compactSummaryNotice} {
		if !bytes.Contains(raw, []byte(text)) {
			t.Fatalf("summary missing %q: %s", text, raw)
		}
	}
	if bytes.Contains(raw, []byte("preview truncated")) || bytes.Contains(raw, []byte("Preview limit reached")) {
		t.Fatal("small summary marked as truncated")
	}
	d.Blocked, d.RulesChanged, d.ParserChanged = true, true, true
	d.Reasons, d.Changes = []string{"Extraction rules changed"}, nil
	raw, err = ReportSummary(d)
	if err != nil || !bytes.Contains(raw, []byte("Blocked: **true**")) || !bytes.Contains(raw, []byte("Rules changed: true")) || !bytes.Contains(raw, []byte("Parser changed: true")) || !bytes.Contains(raw, []byte("Extraction rules changed")) {
		t.Fatalf("blocked summary: %s %v", raw, err)
	}
}

func TestReportSummaryNeverEmbedsSourceContexts(t *testing.T) {
	d := Diff{Version: Version, Dataset: "test", Changes: []Change{{Kind: "added", Key: "key", Fields: []FieldChange{{Field: "value", AfterPresent: true, After: "ok", BeforeContext: &SourceContext{Excerpt: "DO NOT COPY BEFORE"}, AfterContext: &SourceContext{Excerpt: "DO NOT COPY AFTER"}}}}}}
	raw, err := ReportSummary(d)
	if err != nil || bytes.Contains(raw, []byte("DO NOT COPY")) || !bytes.Contains(raw, []byte("(absent)")) {
		t.Fatalf("source context leaked: %s %v", raw, err)
	}
}

func TestReportSummaryHardBudgetAndDeterminism(t *testing.T) {
	d := Diff{Version: Version, Dataset: strings.Repeat("雪<&", 20000), Reasons: make([]string, 100), Changes: make([]Change, 1000)}
	for i := range d.Reasons {
		d.Reasons[i] = strings.Repeat("<&_*`[!雪", 10000)
	}
	for i := range d.Changes {
		d.Changes[i] = Change{Kind: strings.Repeat("changed", 100), SourceID: strings.Repeat("<&雪", 1000), Key: strings.Repeat("a<&雪", 1000), Fields: make([]FieldChange, 10)}
		for j := range d.Changes[i].Fields {
			d.Changes[i].Fields[j] = FieldChange{Field: strings.Repeat("<&雪", 1000), BeforePresent: true, AfterPresent: true, Before: strings.Repeat("雪<&", 500), After: strings.Repeat("data", 500), BeforeEvidence: &Location{SourceID: strings.Repeat("source", 1000), Pointer: strings.Repeat("/雪", 1000)}}
		}
	}
	raw, err := ReportSummary(d)
	if err != nil || len(raw) > maxSummaryBytes || !utf8.Valid(raw) {
		t.Fatalf("invalid summary: len %d, utf8 %t, error %v", len(raw), utf8.Valid(raw), err)
	}
	for _, text := range []string{"preview truncated", "Preview limit reached", "field changes omitted", "additional reasons omitted", compactSummaryNotice} {
		if !bytes.Contains(raw, []byte(text)) {
			t.Fatalf("missing truncation notice %q", text)
		}
	}
	second, err := ReportSummary(d)
	if err != nil || !bytes.Equal(raw, second) {
		t.Fatal("summary is nondeterministic")
	}
}

func TestReportSummarySingleHugeValueAndUntrustedText(t *testing.T) {
	attack := "<script>alert(1)</script>\n![x](https://example.invalid)\r@everyone\x00"
	d := Diff{Version: Version, Dataset: attack, Reasons: []string{attack}, Changes: []Change{{Kind: attack, SourceID: attack, Key: attack, Fields: []FieldChange{{Field: attack, AfterPresent: true, After: strings.Repeat("雪", 1<<20) + attack, AfterEvidence: &Location{SourceID: attack, Pointer: attack}}}}}}
	raw, err := ReportSummary(d)
	if err != nil || len(raw) > maxSummaryBytes || !utf8.Valid(raw) {
		t.Fatalf("invalid huge summary: %d %v", len(raw), err)
	}
	for _, unsafe := range []string{"<script>", "![x]", "@everyone", "\x00"} {
		if bytes.Contains(raw, []byte(unsafe)) {
			t.Fatalf("unsafe text in summary: %q", unsafe)
		}
	}
	if !bytes.Contains(raw, []byte("preview truncated")) || !bytes.Contains(raw, []byte(compactSummaryNotice)) {
		t.Fatal("missing preview or artifact notice")
	}
}

func TestSummaryTextUnicodeAndInvalidUTF8(t *testing.T) {
	if got := summaryText("雪雨風", 2); got != "雪雨… &#91;preview truncated&#93;" {
		t.Fatalf("rune preview: %q", got)
	}
	if got := summaryText("雪雨", 2); got != "雪雨" {
		t.Fatalf("exact rune limit: %q", got)
	}
	if got := summaryText("bad\xff\x00value", 200); !utf8.ValidString(got) || strings.ContainsRune(got, 0) {
		t.Fatalf("invalid text retained: %q", got)
	}
	if _, err := ReportSummary(Diff{Version: Version + 1}); err == nil {
		t.Fatal("unsupported summary version accepted")
	}
}
