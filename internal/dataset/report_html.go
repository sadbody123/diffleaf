package dataset

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"time"
)

//go:embed report.html
var reportHTML string

type review struct {
	Diff
	Demo                    string
	Added, Changed, Removed int
}

func keyLabel(key string) string {
	// Unwrap a simple string ID for navigation. The record includes its exact
	// key so composite keys and different JSON scalar types remain distinct.
	var parts []json.RawMessage
	var label string
	if json.Unmarshal([]byte(key), &parts) == nil && len(parts) == 1 &&
		json.Unmarshal(parts[0], &label) == nil && label != "" {
		return label
	}
	return key
}

func captureTime(value string) string {
	if value == "" {
		return "No prior capture"
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return value
	}
	return t.UTC().Format("02 Jan 2006 · 15:04:05 UTC")
}

func kindLabel(kind string) string {
	switch kind {
	case "added":
		return "Added"
	case "changed":
		return "Modified"
	case "removal_proposed":
		return "Proposed removal"
	}
	return kind
}

var reviewTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"value": display, "location": location, "key": keyLabel, "kind": kindLabel,
	"stamp": captureTime, "number": func(i int) string { return fmt.Sprintf("%02d", i+1) },
}).Parse(reportHTML))

func renderHTML(d Diff, demo string) ([]byte, error) {
	view := review{Diff: d, Demo: demo}
	for _, change := range d.Changes {
		switch change.Kind {
		case "changed":
			view.Changed++
		case "added":
			view.Added++
		case "removal_proposed":
			view.Removed++
		}
	}
	var b bytes.Buffer
	err := reviewTemplate.Execute(&b, view)
	return b.Bytes(), err
}
