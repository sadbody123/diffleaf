package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type smokeContext struct {
	Status    string `json:"status"`
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	StartByte int    `json:"start_byte"`
	EndByte   int    `json:"end_byte"`
	Excerpt   string `json:"excerpt"`
	Header    string `json:"header"`
}

type smokeField struct {
	BeforePresent bool          `json:"before_present"`
	AfterPresent  bool          `json:"after_present"`
	BeforeContext *smokeContext `json:"before_context"`
	AfterContext  *smokeContext `json:"after_context"`
}

type smokeDiff struct {
	Blocked bool `json:"blocked"`
	Changes []struct {
		Fields []smokeField `json:"fields"`
	} `json:"changes"`
}

func checkSmokeContexts(root, before, after string, diff smokeDiff, metadataBefore bool) error {
	total, available := 0, 0
	for _, change := range diff.Changes {
		for _, field := range change.Fields {
			for _, side := range []struct {
				path     string
				present  bool
				metadata bool
				context  *smokeContext
			}{{before, field.BeforePresent, metadataBefore, field.BeforeContext}, {after, field.AfterPresent, false, field.AfterContext}} {
				ctx := side.context
				if ctx == nil {
					return errors.New("source context missing from comparison")
				}
				if !side.present {
					if ctx.Status != "not_present" || ctx.Excerpt != "" {
						return errors.New("absent field has fabricated source context")
					}
					continue
				}
				if side.metadata {
					if ctx.Status != "unavailable" || ctx.Excerpt != "" {
						return errors.New("metadata-only baseline invented historical context")
					}
					continue
				}
				if ctx.Status != "available" || !fs.ValidPath(ctx.Path) || !strings.HasPrefix(ctx.Path, "raw/") || strings.ContainsAny(ctx.Path, "\\:") {
					return errors.New("complete source has missing or unsafe context")
				}
				raw, err := os.ReadFile(filepath.Join(root, side.path, filepath.FromSlash(ctx.Path)))
				if err != nil {
					return err
				}
				if ctx.StartByte < 0 || ctx.EndByte <= ctx.StartByte || ctx.EndByte > len(raw) || ctx.Excerpt != string(raw[ctx.StartByte:ctx.EndByte]) || ctx.SHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
					return errors.New("source context does not preserve its identified original bytes")
				}
				if len(ctx.Excerpt) > 2048 || len(ctx.Header) > 512 || (ctx.Header != "" && !bytes.HasPrefix(raw, []byte(ctx.Header))) {
					return errors.New("source context exceeds limits or has a fabricated CSV header")
				}
				total += len(ctx.Excerpt) + len(ctx.Header)
				available++
			}
		}
	}
	if available == 0 || total > 512<<10 {
		return errors.New("normal comparison has no source excerpts or exceeds its context budget")
	}
	return nil
}

func checkSmokeContextHTML(report []byte, diff smokeDiff) error {
	for _, change := range diff.Changes {
		for _, field := range change.Fields {
			for _, ctx := range []*smokeContext{field.BeforeContext, field.AfterContext} {
				if ctx != nil && ctx.Status == "available" && !bytes.Contains(report, []byte(html.EscapeString(ctx.Excerpt))) {
					return errors.New("HTML report omitted its saved original-source excerpt")
				}
			}
		}
	}
	return nil
}

type smokeFileState struct {
	SHA256  string
	ModTime int64
	Mode    fs.FileMode
}

func smokeWorkingTree(root string) (map[string]smokeFileState, error) {
	files := map[string]smokeFileState{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("unexpected nonregular managed smoke file")
		}
		asset, err := describeAsset(path, "", "")
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = smokeFileState{asset.SHA256, info.ModTime().UnixNano(), info.Mode()}
		return nil
	})
	return files, err
}

func checkSmokeWorkingTree(root string, expected map[string]smokeFileState) error {
	actual, err := smokeWorkingTree(root)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		return errors.New("managed file bytes, timestamps, permissions or inventory changed")
	}
	return nil
}

func checkSmokeCatalog(root, name string) error {
	if name == "models" {
		raw, err := os.ReadFile(filepath.Join(root, "catalog", "models.json"))
		if err != nil {
			return err
		}
		var rows []map[string]any
		if err := json.Unmarshal(raw, &rows); err != nil {
			return err
		}
		for i, expected := range []struct {
			id, name string
			context  float64
		}{{"atlas", "Atlas (synthetic)", 64000}, {"nova", "Nova (synthetic)", 128000}} {
			if len(rows) != 2 || len(rows[i]) != 4 || rows[i]["id"] != expected.id || rows[i]["name"] != expected.name || rows[i]["context_window"] != expected.context || rows[i]["tool_call"] != true {
				return errors.New("managed model JSON has incorrect values, fields or stable order")
			}
		}
		return nil
	}
	if name != "transit" {
		return errors.New("unknown catalog smoke fixture")
	}
	raw, err := os.ReadFile(filepath.Join(root, "catalog", "stops.csv"))
	if err != nil {
		return err
	}
	rows, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		return err
	}
	expected := [][]string{{"stop_id", "name", "accessible"}, {"S01", "Central Station", "true"}, {"S02", "River Park", "true"}, {"S03", "University", "true"}}
	if !reflect.DeepEqual(rows, expected) {
		return errors.New("managed transit CSV has incorrect values, headers or stable order")
	}
	return nil
}
