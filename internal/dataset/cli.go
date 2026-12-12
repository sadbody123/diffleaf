package dataset

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const Help = `Diffleaf — review external data updates

  diffleaf dataset demo [--out directory]
  diffleaf dataset capture --spec spec.json --out new-package
  diffleaf dataset verify package
  diffleaf dataset diff [--out diff.json] [--format json|markdown|html] before after
  diffleaf dataset diff --initial [--out diff.json] after
  diffleaf dataset report [--format html|markdown] [--out report.html] diff.json
  diffleaf dataset prepare-update --candidate package --before baseline.json --baseline data/baseline.json [--outputs outputs.json] [--dry-run]

Flags precede positional arguments. A package directory includes full evidence;
a baseline snapshot.json file includes metadata only. Invalid captures and
blocked diffs exit nonzero after writing their diagnostic output. No command
updates a baseline except explicit prepare-update, which prepares reviewed files
in a local working tree. It never commits or merges. See docs/datasets.md.
`

func Run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(stdout, Help)
		return err
	}
	flags := flag.NewFlagSet("dataset "+args[0], flag.ContinueOnError)
	flags.SetOutput(stdout)
	switch args[0] {
	case "capture":
		spec := flags.String("spec", "", "source specification")
		out := flags.String("out", "", "new package directory")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if *spec == "" || *out == "" || flags.NArg() != 0 {
			return errors.New("capture requires --spec and --out")
		}
		s, err := Capture(ctx, *spec, *out)
		if s.Version != 0 {
			if _, writeErr := stdout.Write(encoded(map[string]any{"dataset": s.Dataset, "valid": s.Quality.Valid, "records": len(s.Records), "package": *out})); writeErr != nil {
				return writeErr
			}
		}
		return err
	case "verify":
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("verify requires one full package directory")
		}
		s, err := Verify(flags.Arg(0))
		if err != nil {
			return err
		}
		_, err = stdout.Write(encoded(map[string]any{"integrity": "verified", "dataset": s.Dataset, "quality_valid": s.Quality.Valid, "records": len(s.Records)}))
		return err
	case "diff":
		out := flags.String("out", "", "diff output file")
		format := flags.String("format", "json", "json, markdown or html")
		initial := flags.Bool("initial", false, "propose an initial baseline")
		check := flags.Bool("check", false, "fail on any semantic change")
		githubOutput := flags.String("github-output", "", "append changed/blocked fields to this GitHub output file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		want := 2
		if *initial {
			want = 1
		}
		if flags.NArg() != want {
			return errors.New("diff requires before and after (or --initial after)")
		}
		after, afterFull, err := ReadSnapshot(flags.Arg(want - 1))
		if err != nil {
			return err
		}
		var before Snapshot
		beforeFull := true
		if *initial {
			before = Snapshot{Version: Version, Dataset: after.Dataset, Parser: after.Parser, RulesHash: after.RulesHash, Quality: Quality{Valid: true, Complete: true}, Records: []Record{}}
		} else {
			before, beforeFull, err = ReadSnapshot(flags.Arg(0))
			if err != nil {
				return err
			}
		}
		d, err := Compare(before, after)
		if err != nil {
			return err
		}
		if !beforeFull || !afterFull {
			d.Reasons = append(d.Reasons, "A Git baseline supplies metadata only; its source bytes were not replayed. Retain full packages to inspect historical evidence.")
		}
		beforeRoot, afterRoot := "", ""
		if !*initial && beforeFull {
			beforeRoot = flags.Arg(0)
		}
		if afterFull {
			afterRoot = flags.Arg(want - 1)
		}
		if err := AttachSourceContexts(&d, before, beforeRoot, after, afterRoot); err != nil {
			return err
		}
		var raw []byte
		if *format == "json" {
			raw = encoded(d)
		} else {
			raw, err = Report(d, *format)
			if err != nil {
				return err
			}
		}
		if err := writeOutput(*out, raw, stdout); err != nil {
			return err
		}
		if *githubOutput != "" {
			f, err := os.OpenFile(*githubOutput, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(f, "changed=%t\nblocked=%t\n", len(d.Changes) > 0, d.Blocked)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		}
		if d.Blocked {
			return errors.New("update blocked; review diff diagnostics")
		}
		if *check && len(d.Changes) > 0 {
			return errors.New("data changes detected")
		}
		return nil
	case "report":
		out := flags.String("out", "", "report output file")
		format := flags.String("format", "html", "html or markdown")
		summary := flags.Bool("summary", false, "bounded Markdown summary for PR bodies; full contexts remain in the report")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 1 {
			return errors.New("report requires a diff.json file")
		}
		raw, err := readBounded(flags.Arg(0), maxFileBytes)
		if err != nil {
			return err
		}
		var d Diff
		if err := decode(raw, &d); err != nil {
			return err
		}
		if d.Version != Version {
			return errors.New("unsupported diff version")
		}
		if *summary {
			if *format != "markdown" {
				return errors.New("--summary requires --format markdown")
			}
			raw, err = ReportSummary(d)
		} else {
			raw, err = Report(d, *format)
		}
		if err != nil {
			return err
		}
		return writeOutput(*out, raw, stdout)
	case "prepare-update":
		candidate := flags.String("candidate", "", "verified complete candidate package")
		before := flags.String("before", "", "accepted snapshot or full package; required unless --initial")
		initial := flags.Bool("initial", false, "prepare the first baseline only when absent")
		baseline := flags.String("baseline", "", "managed repository-relative baseline JSON path")
		outputs := flags.String("outputs", "", "optional explicit JSON/CSV output configuration")
		sourceSpec := flags.String("spec", "", "protect this root-relative source specification and its local inputs")
		root := flags.String("root", ".", "working tree root")
		dryRun := flags.Bool("dry-run", false, "validate and list proposed paths without writing")
		githubOutput := flags.String("github-output", "", "append managed paths to GitHub output")
		var protected pathFlags
		flags.Var(&protected, "protect", "additional file or directory that must not be replaced (repeatable)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *candidate == "" || *baseline == "" || (*initial == (*before != "")) {
			return errors.New("prepare-update requires --candidate, --baseline and either --before or --initial")
		}
		if *sourceSpec != "" {
			specPath := *sourceSpec
			if !filepath.IsAbs(specPath) {
				specPath = filepath.Join(*root, specPath)
			}
			specPath, err := filepath.Abs(specPath)
			if err != nil {
				return err
			}
			spec, err := ReadSpec(specPath)
			if err != nil {
				return err
			}
			protected = append(protected, specPath)
			for _, source := range spec.Sources {
				if source.File != "" {
					input := source.File
					if !filepath.IsAbs(input) {
						input = filepath.Join(filepath.Dir(specPath), input)
					}
					protected = append(protected, input)
				}
			}
		}
		// Open the runner output before preparing files so a permission error
		// cannot leave a successful-looking update without its path allowlist.
		var githubFile *os.File
		if *githubOutput != "" {
			outputPath, err := filepath.Abs(*githubOutput)
			if err != nil {
				return err
			}
			protected = append(protected, outputPath)
			// Preflight before creating the runner metadata file: a mistyped
			// --github-output must not create an empty managed baseline/target.
			_, err = PrepareUpdate(PrepareOptions{Root: *root, Candidate: *candidate, Before: *before, Baseline: *baseline, Outputs: *outputs, DryRun: true, Protected: protected})
			if err != nil {
				return err
			}
			githubFile, err = os.OpenFile(outputPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			defer githubFile.Close()
		}
		paths, err := PrepareUpdate(PrepareOptions{Root: *root, Candidate: *candidate, Before: *before, Baseline: *baseline, Outputs: *outputs, DryRun: *dryRun, Protected: protected})
		if err != nil {
			return err
		}
		if githubFile != nil {
			if _, err := fmt.Fprintf(githubFile, "paths<<DIFFLEAF_MANAGED_PATHS\n%s\nDIFFLEAF_MANAGED_PATHS\n", strings.Join(paths, "\n")); err != nil {
				return err
			}
			if err := githubFile.Close(); err != nil {
				return err
			}
		}
		_, err = stdout.Write(encoded(map[string]any{"paths": paths, "changed": len(paths) > 0, "dry_run": *dryRun}))
		return err
	case "demo":
		out := flags.String("out", "diffleaf-demo", "new demo directory")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("unexpected demo arguments")
		}
		if err := Demo(ctx, *out); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "Demo complete. Open %s\nThe empty-source example is blocked; no baseline was changed.\n", filepath.Join(*out, "report.html"))
		return err
	default:
		return fmt.Errorf("unknown dataset command %q", args[0])
	}
}

type pathFlags []string

func (p *pathFlags) String() string { return strings.Join(*p, ", ") }
func (p *pathFlags) Set(value string) error {
	if value == "" || len(*p) >= 32 {
		return errors.New("protect requires a nonempty path (at most 32)")
	}
	*p = append(*p, value)
	return nil
}

func writeOutput(path string, raw []byte, stdout io.Writer) error {
	if path == "" || path == "-" {
		_, err := stdout.Write(raw)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	// Outputs are immutable too: a typo must not overwrite a baseline or source.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
