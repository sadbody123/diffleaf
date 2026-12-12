package dataset

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
)

type OutputConfig struct {
	Version int             `json:"version"`
	Outputs []ManagedOutput `json:"outputs"`
}

type ManagedOutput struct {
	Path   string        `json:"path"`
	Source string        `json:"source"`
	Format string        `json:"format"`
	Fields []OutputField `json:"fields"`
}

type OutputField struct {
	Name  string `json:"name"`
	Field string `json:"field"`
}

type boundedProjection struct{ bytes.Buffer }

func (b *boundedProjection) Write(raw []byte) (int, error) {
	if len(raw) > maxFileBytes-b.Len() {
		return 0, errors.New("managed output exceeds file byte limit")
	}
	return b.Buffer.Write(raw)
}

func (b *boundedProjection) WriteString(raw string) (int, error) { return b.Write([]byte(raw)) }

func projectOutput(snapshot Snapshot, output ManagedOutput) ([]byte, error) {
	known := false
	for _, source := range snapshot.Sources {
		known = known || source.ID == output.Source
	}
	if !known || len(output.Fields) == 0 || len(output.Fields) > 256 {
		return nil, errors.New("output requires a known source and 1..256 explicit fields")
	}
	names := map[string]bool{}
	for _, field := range output.Fields {
		if field.Name == "" || field.Field == "" || len(field.Name) > 256 || names[field.Name] {
			return nil, errors.New("output names must be non-empty and unique, with non-empty field selectors")
		}
		names[field.Name] = true
	}
	rows := []Record{}
	for _, record := range snapshot.Records {
		if record.SourceID == output.Source {
			rows = append(rows, record)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("refusing to project an empty source")
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Key < rows[j].Key })
	var buffer boundedProjection
	if output.Format == "csv" {
		writer := csv.NewWriter(&buffer)
		header := []string{}
		for _, field := range output.Fields {
			header = append(header, field.Name)
		}
		if err := writer.Write(header); err != nil {
			return nil, err
		}
		for _, record := range rows {
			row := []string{}
			for _, field := range output.Fields {
				value, present := record.Values[field.Field]
				if !present {
					return nil, fmt.Errorf("missing field %s in record %s", field.Field, record.Key)
				}
				text, err := csvScalar(value)
				if err != nil {
					return nil, fmt.Errorf("field %s: %w", field.Field, err)
				}
				row = append(row, text)
			}
			if err := writer.Write(row); err != nil {
				return nil, err
			}
		}
		writer.Flush()
		return buffer.Bytes(), writer.Error()
	}
	if output.Format != "json" {
		return nil, errors.New("unsupported managed output format")
	}
	if _, err := io.WriteString(&buffer, "[\n"); err != nil {
		return nil, err
	}
	for i, record := range rows {
		var row bytes.Buffer
		row.WriteString("  {")
		for j, field := range output.Fields {
			value, present := record.Values[field.Field]
			if !present {
				return nil, fmt.Errorf("missing field %s in record %s", field.Field, record.Key)
			}
			name, _ := json.Marshal(field.Name)
			raw, err := json.Marshal(value)
			if err != nil {
				return nil, err
			}
			if j > 0 {
				row.WriteString(", ")
			}
			if row.Len()+len(name)+len(raw)+4 > maxFileBytes {
				return nil, errors.New("managed output exceeds file byte limit")
			}
			row.Write(name)
			row.WriteString(": ")
			row.Write(raw)
		}
		row.WriteByte('}')
		if i < len(rows)-1 {
			row.WriteByte(',')
		}
		row.WriteByte('\n')
		if _, err := buffer.Write(row.Bytes()); err != nil {
			return nil, err
		}
	}
	if _, err := io.WriteString(&buffer, "]\n"); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func csvScalar(value any) (string, error) {
	switch value := value.(type) {
	case string:
		return value, nil
	case bool:
		return strconv.FormatBool(value), nil
	case json.Number:
		return value.String(), nil
	default:
		return "", errors.New("CSV outputs require non-null scalar fields; use JSON for null or structured values")
	}
}
