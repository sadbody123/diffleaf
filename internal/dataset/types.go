// Package dataset implements portable, reviewable public-data snapshots.
// It has no database, browser, credential-store or document-worker dependency.
package dataset

import "encoding/json"

const Version = 1
const ParserVersion = "dataset-v1.0.0"
const maxFileBytes = 32 << 20
const maxPackageBytes = 256 << 20

type Spec struct {
	Version    int             `json:"version"`
	Name       string          `json:"name"`
	Sources    []Source        `json:"sources"`
	PrimaryKey []string        `json:"primary_key"`
	Schema     json.RawMessage `json:"schema"`
	Budget     Budget          `json:"budget"`
}

type Source struct {
	ID     string `json:"id"`
	URL    string `json:"url,omitempty"`
	File   string `json:"file,omitempty"`
	Format string `json:"format"`
	// Records is a JSON Pointer to an array/object; Each adds explicit map/array
	// iteration levels (for example, provider -> models -> model).
	Records    string            `json:"records,omitempty"`
	Each       []string          `json:"each,omitempty"`
	Fields     map[string]string `json:"fields,omitempty"`
	Types      map[string]string `json:"types,omitempty"`
	MinRecords int               `json:"min_records"`
	License    string            `json:"license,omitempty"`
}

type Budget struct {
	MaxBytes       int64 `json:"max_bytes"`
	MaxRecords     int   `json:"max_records"`
	MaxRequests    int   `json:"max_requests"`
	TimeoutSeconds int   `json:"timeout_seconds"`
}

type Location struct {
	SourceID   string `json:"source_id"`
	Pointer    string `json:"pointer,omitempty"`
	Row        int    `json:"row,omitempty"`
	Column     string `json:"column,omitempty"`
	Conversion string `json:"conversion,omitempty"`
}

type Record struct {
	Key      string              `json:"key"`
	SourceID string              `json:"source_id"`
	Values   map[string]any      `json:"values"`
	Evidence map[string]Location `json:"evidence"`
}

type SourceResult struct {
	ID      string `json:"id"`
	URL     string `json:"url,omitempty"`
	Kind    string `json:"kind"`
	SHA256  string `json:"sha256,omitempty"`
	Path    string `json:"path,omitempty"`
	Bytes   int    `json:"bytes"`
	Records int    `json:"records"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

type Quality struct {
	Valid    bool     `json:"valid"`
	Complete bool     `json:"complete"`
	Errors   []string `json:"errors"`
}

type Snapshot struct {
	Version    int            `json:"version"`
	Dataset    string         `json:"dataset"`
	Parser     string         `json:"parser"`
	CapturedAt string         `json:"captured_at"`
	SpecHash   string         `json:"spec_hash"`
	RulesHash  string         `json:"rules_hash"`
	DataHash   string         `json:"data_hash"`
	Sources    []SourceResult `json:"sources"`
	Records    []Record       `json:"records"`
	Quality    Quality        `json:"quality"`
}

type Manifest struct {
	Version int               `json:"version"`
	Files   map[string]string `json:"files"`
}

type FieldChange struct {
	Field          string         `json:"field"`
	Before         any            `json:"before"`
	After          any            `json:"after"`
	BeforePresent  bool           `json:"before_present"`
	AfterPresent   bool           `json:"after_present"`
	BeforeEvidence *Location      `json:"before_evidence,omitempty"`
	AfterEvidence  *Location      `json:"after_evidence,omitempty"`
	BeforeContext  *SourceContext `json:"before_context,omitempty"`
	AfterContext   *SourceContext `json:"after_context,omitempty"`
}

// SourceContext contains a bounded excerpt of the saved input, not a
// re-serialization of a normalized value. Byte offsets are zero-based and the
// end is exclusive. Contexts are a review aid; the full package supports replay.
type SourceContext struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	Format    string `json:"format,omitempty"`
	Path      string `json:"path,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	StartByte int    `json:"start_byte,omitempty"`
	EndByte   int    `json:"end_byte,omitempty"`
	Excerpt   string `json:"excerpt,omitempty"`
	Header    string `json:"header,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

type Change struct {
	Kind     string        `json:"kind"`
	SourceID string        `json:"source_id"`
	Key      string        `json:"key"`
	Fields   []FieldChange `json:"fields"`
}

type Diff struct {
	Version       int            `json:"version"`
	Dataset       string         `json:"dataset"`
	BeforeHash    string         `json:"before_hash"`
	AfterHash     string         `json:"after_hash"`
	BeforeTime    string         `json:"before_time"`
	AfterTime     string         `json:"after_time"`
	BeforeSources []SourceResult `json:"before_sources"`
	AfterSources  []SourceResult `json:"after_sources"`
	RulesChanged  bool           `json:"rules_changed"`
	ParserChanged bool           `json:"parser_changed"`
	SourceChanged bool           `json:"source_changed"`
	Blocked       bool           `json:"blocked"`
	Reasons       []string       `json:"reasons"`
	Changes       []Change       `json:"changes"`
}
