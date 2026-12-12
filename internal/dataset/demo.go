package dataset

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Demo uses synthetic data, never fabricated live observations or model prices.
func Demo(ctx context.Context, out string) error {
	if err := os.Mkdir(out, 0755); err != nil {
		return err
	}
	spec := Spec{Version: Version, Name: "model-capabilities", PrimaryKey: []string{"id"}, Schema: json.RawMessage(`{"type":"object","required":["id","context","tools"],"additionalProperties":false,"properties":{"id":{"type":"string"},"context":{"type":"integer","minimum":1},"tools":{"type":"boolean"}}}`), Sources: []Source{{ID: "catalog", File: "input.json", Format: "json", MinRecords: 1}}}
	inputs := []struct{ name, body string }{
		{"before", `[{"id":"atlas","context":32000,"tools":false},{"id":"retired","context":8000,"tools":false}]`},
		{"after", `[{"id":"atlas","context":64000,"tools":true},{"id":"nova","context":128000,"tools":true}]`},
		{"failed", `[]`},
	}
	for _, in := range inputs {
		dir := filepath.Join(out, in.name+"-input")
		if err := os.Mkdir(dir, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "input.json"), []byte(in.body), 0600); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "spec.json"), encoded(spec), 0600); err != nil {
			return err
		}
		s, err := Capture(ctx, filepath.Join(dir, "spec.json"), filepath.Join(out, in.name))
		if in.name == "failed" {
			if err == nil || s.Quality.Valid {
				return errors.New("demo expected empty input to be blocked")
			}
		} else if err != nil {
			return err
		}
	}
	before, err := Verify(filepath.Join(out, "before"))
	if err != nil {
		return err
	}
	after, err := Verify(filepath.Join(out, "after"))
	if err != nil {
		return err
	}
	failed, err := Verify(filepath.Join(out, "failed"))
	if err != nil {
		return err
	}
	for _, item := range []struct {
		name     string
		snapshot Snapshot
	}{{"diff", after}, {"blocked", failed}} {
		d, err := Compare(before, item.snapshot)
		if err != nil {
			return err
		}
		afterRoot := filepath.Join(out, "after")
		if item.name == "blocked" {
			afterRoot = filepath.Join(out, "failed")
		}
		if err := AttachSourceContexts(&d, before, filepath.Join(out, "before"), item.snapshot, afterRoot); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, item.name+".json"), encoded(d), 0600); err != nil {
			return err
		}
		html, err := renderHTML(d, item.name)
		if err != nil {
			return err
		}
		name := "report.html"
		if item.name == "blocked" {
			name = "blocked.html"
		}
		if err := os.WriteFile(filepath.Join(out, name), html, 0600); err != nil {
			return err
		}
	}
	return nil
}
