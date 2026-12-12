package dataset

import (
	"encoding/json"
	"fmt"
	"html"

	"strings"
)

func display(v any) string { raw, _ := json.Marshal(v); return string(raw) }
func location(loc *Location) string {
	if loc == nil {
		return "not located"
	}
	text := loc.SourceID + " " + loc.Pointer
	if loc.Row > 0 {
		text += fmt.Sprintf(" row %d", loc.Row)
	}
	if loc.Column != "" {
		text += " column " + loc.Column
	}
	if loc.Conversion != "" {
		text += " (" + loc.Conversion + ")"
	}
	return text
}

func Report(d Diff, format string) ([]byte, error) {
	if format == "markdown" {
		var b strings.Builder
		fmt.Fprintf(&b, "# Data update: %s\n\nBlocked: **%t** · Changes: **%d**\n\n", markdown(d.Dataset), d.Blocked, len(d.Changes))
		fmt.Fprintf(&b, "Source changed: %t · Rules changed: %t · Parser changed: %t\n\n", d.SourceChanged, d.RulesChanged, d.ParserChanged)
		for _, reason := range d.Reasons {
			fmt.Fprintf(&b, "- %s\n", markdown(reason))
		}
		for _, c := range d.Changes {
			fmt.Fprintf(&b, "\n## %s — %s / %s\n\n", markdown(c.Kind), markdown(c.SourceID), markdown(c.Key))
			for _, f := range c.Fields {
				before, after := "(absent)", "(absent)"
				if f.BeforePresent {
					before = display(f.Before)
				}
				if f.AfterPresent {
					after = display(f.After)
				}
				fmt.Fprintf(&b, "- **%s**: %s → %s\n  - Before: %s\n  - After: %s\n", markdown(f.Field), markdown(before), markdown(after), markdown(location(f.BeforeEvidence)), markdown(location(f.AfterEvidence)))
				writeMarkdownContext(&b, "Before", f.BeforeContext)
				writeMarkdownContext(&b, "After", f.AfterContext)
			}
		}
		b.WriteString("\nRemovals are proposals requiring review. Hashes establish integrity, not truth or an authenticated timestamp. Full source bytes live in the evidence packages.\n")
		return []byte(b.String()), nil
	}
	if format != "html" {
		return nil, fmt.Errorf("unsupported report format %q", format)
	}
	return renderHTML(d, "")
}

func writeMarkdownContext(b *strings.Builder, side string, ctx *SourceContext) {
	fmt.Fprintf(b, "\n**%s original source context**\n\n", side)
	if ctx == nil {
		b.WriteString("Unavailable: this diff does not include saved source context.\n")
		return
	}
	if ctx.Status != "available" {
		fmt.Fprintf(b, "%s: %s\n", markdown(ctx.Status), markdown(ctx.Reason))
		return
	}
	fmt.Fprintf(b, "%s · source bytes [%d, %d) · SHA-256 %s\n\n", markdown(ctx.Path), ctx.StartByte, ctx.EndByte, markdown(ctx.SHA256))
	if ctx.Header != "" {
		fmt.Fprintf(b, "CSV header (original bytes):\n<pre>%s</pre>\n\n", html.EscapeString(ctx.Header))
	}
	fmt.Fprintf(b, "<pre>%s</pre>\n\n", html.EscapeString(ctx.Excerpt))
	if ctx.Truncated {
		b.WriteString("Truncated excerpt; retain the full package to inspect all original bytes.\n")
	}
}

func markdown(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\n", " ", "\r", " ", "|", "&#124;", "`", "&#96;", "*", "&#42;", "_", "&#95;", "[", "&#91;", "]", "&#93;", "@", "&#64;", "!", "&#33;")
	return r.Replace(s)
}
