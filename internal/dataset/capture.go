package dataset

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/sadbody123/diffleaf/internal/acquisition"
)

type fetcher struct{ transport http.RoundTripper }

func (f fetcher) fetch(ctx context.Context, src Source, budget Budget) ([]byte, error) {
	origin, err := publicURL(src.URL)
	if err != nil {
		return nil, err
	}
	transport := f.transport
	if transport == nil {
		t := acquisition.PublicTransport()
		defer t.CloseIdleConnections()
		transport = t
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(budget.TimeoutSeconds)*time.Second)
	defer cancel()
	current := origin
	for attempt := 0; attempt < budget.MaxRequests; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current.String(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Diffleaf-Dataset/1 (+https://github.com/sadbody123/diffleaf)")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			resp.Body.Close()
			next, err := current.Parse(resp.Header.Get("Location"))
			if err != nil {
				return nil, err
			}
			if _, err := publicURL(next.String()); err != nil {
				return nil, err
			}
			if next.Host != origin.Host || next.Path != origin.Path {
				return nil, errors.New("redirect outside configured host/path")
			}
			current = next
			continue
		}
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			resp.Body.Close()
			if attempt+1 >= budget.MaxRequests {
				return nil, fmt.Errorf("HTTP %d: request budget exhausted", resp.StatusCode)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %d: complete 200 response required", resp.StatusCode)
		}
		if resp.Header.Get("Content-Range") != "" || resp.Header.Get("Link") != "" {
			resp.Body.Close()
			return nil, errors.New("pagination/partial response is unsupported; import a complete file")
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, budget.MaxBytes+1))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if int64(len(raw)) > budget.MaxBytes {
			return nil, errors.New("response exceeded byte budget")
		}
		return raw, nil
	}
	return nil, errors.New("request budget exhausted")
}

// Capture writes a new package, including diagnostics on a failed acquisition.
// It never modifies a baseline or an existing output directory.
func Capture(ctx context.Context, specPath, out string) (Snapshot, error) {
	spec, err := ReadSpec(specPath)
	if err != nil {
		return Snapshot{}, err
	}
	return capture(ctx, spec, filepath.Dir(specPath), out, fetcher{})
}

func capture(ctx context.Context, spec Spec, baseDir, out string, f fetcher) (Snapshot, error) {
	var err error
	spec, err = normalizeSpec(spec)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Version: Version, Dataset: spec.Name, Parser: ParserVersion, CapturedAt: time.Now().UTC().Format(time.RFC3339Nano), SpecHash: valueHash(spec), RulesHash: rulesHash(spec), Sources: []SourceResult{}, Records: []Record{}, Quality: Quality{Valid: true, Complete: true, Errors: []string{}}}
	files := map[string][]byte{"spec.json": encoded(spec)}
	total := 0
	for _, src := range spec.Sources {
		result := SourceResult{ID: src.ID, URL: src.URL, Kind: "local_import", Status: "valid"}
		var raw []byte
		if src.URL != "" {
			result.Kind = "https"
			raw, err = f.fetch(ctx, src, spec.Budget)
		} else {
			path := src.File
			if !filepath.IsAbs(path) {
				path = filepath.Join(baseDir, path)
			}
			raw, err = readBounded(path, spec.Budget.MaxBytes)
		}
		if err == nil {
			total += len(raw)
			if total > maxPackageBytes {
				err = errors.New("package input budget exceeded")
			} else {
				result.SHA256, result.Bytes = digest(raw), len(raw)
				result.Path = "raw/" + src.ID + ".bin"
				files[result.Path] = raw
				var records []Record
				records, err = extract(src, raw, spec)
				if err == nil {
					result.Records = len(records)
					snapshot.Records = append(snapshot.Records, records...)
				}
			}
		}
		if err != nil {
			result.Status, result.Error = "invalid", err.Error()
			snapshot.Quality.Valid, snapshot.Quality.Complete = false, false
			snapshot.Quality.Errors = append(snapshot.Quality.Errors, src.ID+": "+err.Error())
		}
		snapshot.Sources = append(snapshot.Sources, result)
	}
	snapshot.DataHash = dataHash(snapshot.Records)
	files["snapshot.json"], files["quality.json"] = encoded(snapshot), encoded(snapshot.Quality)
	files["records.jsonl"] = recordsJSONL(snapshot.Records)
	files["records.csv"], err = recordsCSV(snapshot.Records)
	if err != nil {
		return snapshot, err
	}
	if err := writePackage(out, files); err != nil {
		return snapshot, err
	}
	if !snapshot.Quality.Valid {
		return snapshot, errors.New("capture blocked; inspect quality.json; baseline is unchanged")
	}
	return snapshot, nil
}
