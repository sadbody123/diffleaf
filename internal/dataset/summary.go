package dataset

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const maxSummaryBytes = 48 << 10

const compactSummaryNotice = "Compact summary; original source contexts and complete changes are in the attached report artifact."

// ReportSummary produces a bounded Markdown preview for a PR body or job
// summary. Full source contexts belong in the report artifact, never here.
func ReportSummary(d Diff) ([]byte, error) {
	if d.Version != Version {
		return nil, errors.New("unsupported diff version")
	}
	footer := "\n" + compactSummaryNotice + "\n\nRemovals require review. Hashes establish integrity, not truth or an authenticated timestamp.\n"
	// Reserve room for the mandatory footer and omission counts. Every dynamic
	// block is escaped and appended in full; UTF-8 and Markdown are not sliced.
	limit := maxSummaryBytes - len(footer) - 512
	var b strings.Builder
	appendBlock := func(block string) bool {
		if len(block) > limit-b.Len() {
			return false
		}
		b.WriteString(block)
		return true
	}
	appendBlock(fmt.Sprintf("# Data update: %s\n\nBlocked: **%t** · Record changes: **%d**\n\nSource changed: %t · Rules changed: %t · Parser changed: %t\n\n", summaryText(d.Dataset, 160), d.Blocked, len(d.Changes), d.SourceChanged, d.RulesChanged, d.ParserChanged))
	appendBlock("Keys, values and locations are bounded previews; truncation is marked.\n")
	shownReasons := 0
	for i, reason := range d.Reasons {
		if i == 8 || !appendBlock("- "+summaryText(reason, 240)+"\n") {
			break
		}
		shownReasons++
	}
	if remaining := len(d.Reasons) - shownReasons; remaining > 0 {
		appendBlock(fmt.Sprintf("- %d additional reasons omitted; inspect the complete report artifact.\n", remaining))
	}
	totalFields := 0
	for _, change := range d.Changes {
		totalFields += len(change.Fields)
	}
	shownRecords, shownFields := 0, 0
	full := true
	for _, change := range d.Changes {
		header := fmt.Sprintf("\n## %s — %s / %s\n\n", summaryText(change.Kind, 40), summaryText(change.SourceID, 80), summaryText(change.Key, 120))
		if !appendBlock(header) {
			full = false
			break
		}
		shownRecords++
		for _, field := range change.Fields {
			before, after := "(absent)", "(absent)"
			if field.BeforePresent {
				before = summaryText(display(field.Before), 200)
			}
			if field.AfterPresent {
				after = summaryText(display(field.After), 200)
			}
			block := fmt.Sprintf("- **%s**: %s → %s\n  - Before: %s\n  - After: %s\n", summaryText(field.Field, 100), before, after, summaryText(location(field.BeforeEvidence), 160), summaryText(location(field.AfterEvidence), 160))
			if !appendBlock(block) {
				full = false
				break
			}
			shownFields++
		}
		if !full {
			break
		}
	}
	if !full {
		fmt.Fprintf(&b, "\nPreview limit reached: %d record changes and %d field changes omitted. Complete details are in the report artifact.\n", len(d.Changes)-shownRecords, totalFields-shownFields)
	}
	b.WriteString(footer)
	return []byte(b.String()), nil
}

func summaryText(raw string, runeLimit int) string {
	count, end := 0, len(raw)
	for index := range raw {
		if count == runeLimit {
			end = index
			break
		}
		count++
	}
	text := strings.ToValidUTF8(raw[:end], "�")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	if end < len(raw) {
		text += "… [preview truncated]"
	}
	return markdown(text)
}
