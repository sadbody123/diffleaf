package dataset

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxContextExcerpt = 2048
const maxContextHeader = 512
const maxDiffContextBytes = 512 << 10

type sourceSpan struct{ start, end, keyStart, keyEnd int }
type contextSource struct {
	result SourceResult
	format string
	raw    []byte
	spans  map[string]sourceSpan
	header []byte
}
type contextPackage struct {
	sources map[string]*contextSource
	full    bool
}

// AttachSourceContexts embeds original input excerpts in a comparison so a
// later report needs neither filesystem access nor a live upstream. A metadata
// baseline (empty root or a snapshot file) cannot supply historical source bytes.
// Full packages and their identities are checked again before excerpts are read.
func AttachSourceContexts(d *Diff, before Snapshot, beforeRoot string, after Snapshot, afterRoot string) error {
	if d == nil || d.Dataset != before.Dataset || d.Dataset != after.Dataset || d.BeforeHash != before.DataHash || d.AfterHash != after.DataHash {
		return errors.New("context snapshot identity does not match comparison")
	}
	expected, err := Compare(before, after)
	if err != nil {
		return err
	}
	if d.Version != Version || d.Blocked != expected.Blocked || d.RulesChanged != expected.RulesChanged || d.ParserChanged != expected.ParserChanged || d.SourceChanged != expected.SourceChanged || d.BeforeTime != expected.BeforeTime || d.AfterTime != expected.AfterTime {
		return errors.New("context comparison state does not match supplied snapshots")
	}
	// Do not attach plausible input excerpts to fabricated values or locations.
	for i := range d.Changes {
		for j := range d.Changes[i].Fields {
			d.Changes[i].Fields[j].BeforeContext = nil
			d.Changes[i].Fields[j].AfterContext = nil
		}
	}
	if valueHash(d.Changes) != valueHash(expected.Changes) || valueHash(d.BeforeSources) != valueHash(before.Sources) || valueHash(d.AfterSources) != valueHash(after.Sources) {
		return errors.New("context values or source locations do not match comparison")
	}
	left, err := openContextPackage(before, beforeRoot, d.Changes, true)
	if err != nil {
		return fmt.Errorf("before context: %w", err)
	}
	right, err := openContextPackage(after, afterRoot, d.Changes, false)
	if err != nil {
		return fmt.Errorf("after context: %w", err)
	}
	remaining := maxDiffContextBytes
	for i := range d.Changes {
		for j := range d.Changes[i].Fields {
			field := &d.Changes[i].Fields[j]
			field.BeforeContext, err = left.context(field.BeforePresent, field.BeforeEvidence, &remaining)
			if err != nil {
				return err
			}
			field.AfterContext, err = right.context(field.AfterPresent, field.AfterEvidence, &remaining)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func openContextPackage(snapshot Snapshot, root string, changes []Change, before bool) (contextPackage, error) {
	p := contextPackage{sources: map[string]*contextSource{}}
	if root == "" {
		return p, nil
	}
	info, err := os.Stat(root)
	if err != nil {
		return p, err
	}
	if !info.IsDir() {
		return p, nil
	}
	verified, err := Verify(root)
	if err != nil {
		return p, err
	}
	if valueHash(verified) != valueHash(snapshot) {
		return p, errors.New("source package does not match supplied snapshot")
	}
	p.full = true
	var spec Spec
	rawSpec, err := readMember(root, "spec.json")
	if err != nil {
		return p, err
	}
	if err := decode(rawSpec, &spec); err != nil {
		return p, err
	}
	spec, err = normalizeSpec(spec)
	if err != nil || valueHash(spec) != snapshot.SpecHash {
		return p, errors.New("source specification changed while preparing contexts")
	}
	formats := map[string]string{}
	for _, source := range spec.Sources {
		formats[source.ID] = source.Format
	}
	wanted := map[string]map[string]bool{}
	for _, change := range changes {
		for _, field := range change.Fields {
			loc := field.AfterEvidence
			present := field.AfterPresent
			if before {
				loc, present = field.BeforeEvidence, field.BeforePresent
			}
			if !present || loc == nil {
				continue
			}
			if wanted[loc.SourceID] == nil {
				wanted[loc.SourceID] = map[string]bool{}
			}
			wanted[loc.SourceID][contextSpanKey(*loc)] = true
		}
	}
	for _, result := range snapshot.Sources {
		if len(wanted[result.ID]) == 0 {
			continue
		}
		body, err := readMember(root, result.Path)
		if err != nil {
			return p, err
		}
		if len(body) != result.Bytes || digest(body) != result.SHA256 {
			return p, errors.New("source bytes changed while preparing contexts")
		}
		source := &contextSource{result: result, raw: body, format: formats[result.ID], spans: map[string]sourceSpan{}}
		switch source.format {
		case "json":
			if err := indexJSONSpans(body, 0, "", wanted[result.ID], source.spans); err != nil {
				return p, err
			}
		case "jsonl":
			offset, row := 0, 1
			for offset < len(body) {
				end := bytes.IndexByte(body[offset:], '\n')
				if end < 0 {
					end = len(body)
				} else {
					end += offset
				}
				line := bytes.TrimSuffix(body[offset:end], []byte{'\r'})
				prefix := strconv.Itoa(row) + ":"
				lineWanted := map[string]bool{}
				for key := range wanted[result.ID] {
					if strings.HasPrefix(key, prefix) {
						lineWanted[strings.TrimPrefix(key, prefix)] = true
					}
				}
				if len(lineWanted) > 0 {
					spans := map[string]sourceSpan{}
					if err := indexJSONSpans(line, offset, "", lineWanted, spans); err != nil {
						return p, err
					}
					for key, span := range spans {
						source.spans[prefix+key] = span
					}
				}
				offset, row = end+1, row+1
			}
		case "csv":
			r := csv.NewReader(bytes.NewReader(body))
			if _, err := r.Read(); err != nil {
				return p, err
			}
			start := int(r.InputOffset())
			source.header = body[:start]
			for row := 2; ; row++ {
				if _, err := r.Read(); err == io.EOF {
					break
				} else if err != nil {
					return p, err
				}
				end := int(r.InputOffset())
				key := strconv.Itoa(row) + ":"
				if wanted[result.ID][key] {
					source.spans[key] = sourceSpan{start: start, end: end}
				}
				start = end
			}
		default:
			return p, errors.New("unsupported source context format")
		}
		p.sources[result.ID] = source
	}
	return p, nil
}

func contextSpanKey(loc Location) string {
	if loc.Row > 0 {
		return strconv.Itoa(loc.Row) + ":" + loc.Pointer
	}
	return loc.Pointer
}

// indexJSONSpans walks one token stream and records only requested pointers.
// Decoder offsets preserve exact token bytes without copying a large nested
// value at every depth. UseNumber keeps the input's original numeric range.
func indexJSONSpans(raw []byte, base int, path string, wanted map[string]bool, spans map[string]sourceSpan) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	startToken := func() int {
		start := int(d.InputOffset())
		for start < len(raw) && strings.ContainsRune(" \r\n\t,:", rune(raw[start])) {
			start++
		}
		return start
	}
	var visit func(string, int) error
	visit = func(pointer string, depth int) error {
		if depth > 128 {
			return errors.New("context JSON nesting exceeds supported limit")
		}
		start := startToken()
		token, err := d.Token()
		if err != nil {
			return err
		}
		if delim, container := token.(json.Delim); container {
			for index := 0; d.More(); index++ {
				child := pointer + "/" + strconv.Itoa(index)
				keyStart, keyEnd := 0, 0
				if delim == '{' {
					keyStart = startToken()
					key, err := d.Token()
					if err != nil {
						return err
					}
					name, ok := key.(string)
					if !ok {
						return errors.New("invalid context JSON object key")
					}
					keyEnd = int(d.InputOffset())
					child = pointer + "/" + escapePointer(name)
				}
				if err := visit(child, depth+1); err != nil {
					return err
				}
				if span, ok := spans[child]; ok && delim == '{' {
					span.keyStart, span.keyEnd = base+keyStart, base+keyEnd
					spans[child] = span
				}
			}
			if _, err := d.Token(); err != nil {
				return err
			}
		}
		if wanted[pointer] {
			spans[pointer] = sourceSpan{start: base + start, end: base + int(d.InputOffset())}
		}
		return nil
	}
	return visit(path, 0)
}
func (p contextPackage) context(present bool, loc *Location, remaining *int) (*SourceContext, error) {
	if !present {
		return &SourceContext{Status: "not_present", Reason: "Field is absent on this side."}, nil
	}
	if loc == nil {
		return &SourceContext{Status: "unavailable", Reason: "No source location was recorded."}, nil
	}
	if !p.full {
		return &SourceContext{Status: "unavailable", Reason: "Historical source bytes are unavailable from a metadata-only baseline."}, nil
	}
	source := p.sources[loc.SourceID]
	if source == nil {
		return nil, errors.New("context source missing from verified package")
	}
	span, ok := source.spans[contextSpanKey(*loc)]
	if !ok {
		return nil, errors.New("context field location not found in saved source")
	}
	if loc.Conversion == "object_key" {
		if span.keyEnd <= span.keyStart {
			return nil, errors.New("context object key location not found")
		}
		span.start, span.end = span.keyStart, span.keyEnd
	}
	if *remaining <= 0 {
		return &SourceContext{Status: "unavailable", Reason: "Diff source-context byte budget exhausted; inspect the full package."}, nil
	}
	start, end := span.start, span.end
	if source.format != "csv" {
		start = max(0, start-80)
		end = min(len(source.raw), end+80)
	}
	if source.format == "jsonl" {
		// Keep context on the located physical JSONL line. Nearby records may
		// contain the same field/value and must not masquerade as this row.
		start = max(start, bytes.LastIndexByte(source.raw[:span.start], '\n')+1)
		if lineEnd := bytes.IndexByte(source.raw[span.end:], '\n'); lineEnd >= 0 {
			end = min(end, span.end+lineEnd)
		}
	}
	limit := min(maxContextExcerpt, *remaining)
	end = min(end, start+limit)
	for start < end && !utf8.RuneStart(source.raw[start]) {
		start++
	}
	for end > start && end < len(source.raw) && !utf8.RuneStart(source.raw[end]) {
		end--
	}
	if end == start {
		*remaining = 0
		return &SourceContext{Status: "unavailable", Reason: "Diff source-context byte budget cannot fit another UTF-8 excerpt; inspect the full package."}, nil
	}
	ctx := &SourceContext{Status: "available", Format: source.format, Path: source.result.Path, SHA256: source.result.SHA256, StartByte: start, EndByte: end, Excerpt: string(source.raw[start:end]), Truncated: start > span.start || end < span.end}
	*remaining -= end - start
	if len(source.header) > 0 {
		headerEnd := min(len(source.header), min(maxContextHeader, *remaining))
		for headerEnd > 0 && headerEnd < len(source.header) && !utf8.RuneStart(source.header[headerEnd]) {
			headerEnd--
		}
		ctx.Header = string(source.header[:headerEnd])
		ctx.Truncated = ctx.Truncated || headerEnd < len(source.header)
		*remaining -= headerEnd
	}
	return ctx, nil
}
