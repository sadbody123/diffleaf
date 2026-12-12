package dataset

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type node struct {
	value     any
	pointer   string
	key       string
	row       int
	objectKey bool
}

func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}
func pointer(root any, path string) (any, bool, error) {
	if path == "" {
		return root, true, nil
	}
	if !strings.HasPrefix(path, "/") {
		return nil, false, fmt.Errorf("invalid JSON Pointer %q", path)
	}
	current := root
	for _, part := range strings.Split(path[1:], "/") {
		for i := 0; i < len(part); i++ {
			if part[i] == '~' {
				if i+1 >= len(part) || (part[i+1] != '0' && part[i+1] != '1') {
					return nil, false, errors.New("invalid JSON Pointer escape")
				}
				i++
			}
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		switch v := current.(type) {
		case map[string]any:
			var ok bool
			current, ok = v[part]
			if !ok {
				return nil, false, nil
			}
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) || strconv.Itoa(i) != part {
				return nil, false, nil
			}
			current = v[i]
		default:
			return nil, false, nil
		}
	}
	return current, true, nil
}

func children(n node, limit int) ([]node, error) {
	out := []node{}
	switch v := n.value.(type) {
	case []any:
		if len(v) > limit {
			return nil, errors.New("record budget exceeded")
		}
		for i, item := range v {
			key := strconv.Itoa(i)
			out = append(out, node{value: item, pointer: n.pointer + "/" + key, key: key})
		}
	case map[string]any:
		if len(v) > limit {
			return nil, errors.New("record budget exceeded")
		}
		for _, key := range sortedKeys(v) {
			out = append(out, node{value: v[key], pointer: n.pointer + "/" + escapePointer(key), key: key, objectKey: true})
		}
	default:
		return nil, errors.New("record selection must be an array or object")
	}
	return out, nil
}

func sourceNodes(src Source, raw []byte, limit int) ([]node, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("input must be UTF-8")
	}
	switch src.Format {
	case "json":
		var root any
		if err := decodeLimited(raw, &root, 128); err != nil {
			return nil, err
		}
		selected, ok, err := pointer(root, src.Records)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("records pointer not found")
		}
		nodes, err := children(node{value: selected, pointer: src.Records}, limit)
		if err != nil {
			return nil, err
		}
		for _, path := range src.Each {
			next := []node{}
			for _, parent := range nodes {
				value, ok, err := pointer(parent.value, path)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, fmt.Errorf("each pointer not found at %s%s", parent.pointer, path)
				}
				items, err := children(node{value: value, pointer: parent.pointer + path}, limit-len(next))
				if err != nil {
					return nil, err
				}
				next = append(next, items...)
			}
			nodes = next
		}
		return nodes, nil
	case "jsonl":
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		scanner.Buffer(make([]byte, 4096), maxFileBytes)
		nodes := []node{}
		line := 0
		for scanner.Scan() {
			line++
			if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
				continue
			}
			var value any
			if err := decodeLimited(scanner.Bytes(), &value, 128); err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			nodes = append(nodes, node{value: value, row: line})
			if len(nodes) > limit {
				return nil, errors.New("record budget exceeded")
			}
		}
		return nodes, scanner.Err()
	case "csv":
		r := csv.NewReader(bytes.NewReader(raw))
		header, err := r.Read()
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, h := range header {
			if h == "" || seen[h] {
				return nil, errors.New("CSV headers must be non-empty and unique")
			}
			seen[h] = true
		}
		nodes := []node{}
		row := 1
		for {
			values, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			row++
			value := map[string]any{}
			for i, h := range header {
				value[h] = values[i]
			}
			nodes = append(nodes, node{value: value, row: row})
			if len(nodes) > limit {
				return nil, errors.New("record budget exceeded")
			}
		}
		return nodes, nil
	}
	return nil, errors.New("unsupported format")
}

func extract(src Source, raw []byte, spec Spec) ([]Record, error) {
	nodes, err := sourceNodes(src, raw, spec.Budget.MaxRecords)
	if err != nil {
		return nil, err
	}
	if len(nodes) < src.MinRecords {
		return nil, fmt.Errorf("received %d records; require at least %d (empty results are not deletions)", len(nodes), src.MinRecords)
	}
	schema, err := compileSchema(spec.Schema)
	if err != nil {
		return nil, err
	}
	result := []Record{}
	keys := map[string]bool{}
	for _, n := range nodes {
		obj, ok := n.value.(map[string]any)
		if !ok {
			return nil, errors.New("each record must be an object")
		}
		fields := src.Fields
		if len(fields) == 0 {
			fields = map[string]string{}
			for name := range obj {
				if src.Format == "csv" {
					fields[name] = name
				} else {
					fields[name] = "/" + escapePointer(name)
				}
			}
		}
		record := Record{SourceID: src.ID, Values: map[string]any{}, Evidence: map[string]Location{}}
		for _, field := range sortedKeys(fields) {
			path := fields[field]
			loc := Location{SourceID: src.ID, Row: n.row}
			var value any
			var present bool
			if src.Format == "csv" {
				value, present = obj[path]
				loc.Column = path
			} else if path == "$key" && src.Format == "json" {
				if !n.objectKey {
					return nil, errors.New("$key requires an object map; array indexes are not stable identities")
				}
				value, present = n.key, true
				loc.Pointer = n.pointer
				loc.Conversion = "object_key"
			} else {
				value, present, err = pointer(n.value, path)
				if err != nil {
					return nil, err
				}
				loc.Pointer = n.pointer + path
			}
			if !present {
				continue
			}
			if kind, ok := src.Types[field]; ok {
				if loc.Conversion != "" {
					return nil, errors.New("$key does not support type conversion")
				}
				value, err = convert(value, kind)
				if err != nil {
					return nil, fmt.Errorf("field %s: %w", field, err)
				}
				loc.Conversion = kind
			}
			record.Values[field], record.Evidence[field] = value, loc
		}
		if err := schema.Validate(record.Values); err != nil {
			return nil, fmt.Errorf("record %s row %d: %w", n.pointer, n.row, err)
		}
		parts := []any{}
		for _, field := range spec.PrimaryKey {
			value, ok := record.Values[field]
			if !ok || value == nil || value == "" {
				return nil, fmt.Errorf("missing primary key %s", field)
			}
			switch value.(type) {
			case string, json.Number, bool:
			default:
				return nil, errors.New("primary keys must be scalar")
			}
			parts = append(parts, value)
		}
		key, err := json.Marshal(parts)
		if err != nil {
			return nil, err
		}
		record.Key = string(key)
		if keys[record.Key] {
			return nil, fmt.Errorf("duplicate primary key %s", record.Key)
		}
		keys[record.Key] = true
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result, nil
}

func convert(value any, kind string) (any, error) {
	if kind == "string" {
		if s, ok := value.(string); ok {
			return s, nil
		}
		switch value.(type) {
		case json.Number, bool:
			return fmt.Sprint(value), nil
		}
		return nil, errors.New("cannot convert non-scalar to string")
	}
	if kind == "boolean" {
		if b, ok := value.(bool); ok {
			return b, nil
		}
		if s, ok := value.(string); ok && (s == "true" || s == "false") {
			return s == "true", nil
		}
		return nil, errors.New("expected true or false")
	}
	var decoded any
	if err := decode([]byte(fmt.Sprint(value)), &decoded); err != nil {
		return nil, errors.New("invalid numeric value")
	}
	n, ok := decoded.(json.Number)
	if !ok {
		return nil, errors.New("invalid numeric value")
	}
	if kind == "integer" {
		if _, err := n.Int64(); err != nil {
			return nil, errors.New("expected an integer within int64")
		}
	}
	return n, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
