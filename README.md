# Diffleaf

**Review JSON and CSV updates before they land in Git.** Match records by key, compare each changed value with the original input, and stop an empty or invalid capture from turning into a deletion proposal.

[Open the sample report](https://sadbody123.github.io/diffleaf/) · [See a blocked update](https://sadbody123.github.io/diffleaf/blocked.html) · [Download the CLI](https://github.com/sadbody123/diffleaf/releases/tag/v0.1.0-alpha.1) · [简体中文](README.zh-CN.md)

[![Diffleaf's offline report shows atlas changing from 32000 to 64000 alongside the original JSON on each side.](docs/review.png)](https://sadbody123.github.io/diffleaf/)

## Try it offline

Extract the [release ZIP for your platform](docs/install.md). From that directory, run

```sh
./diffleaf dataset demo --out review-demo
./diffleaf dataset verify review-demo/after
```

Open `review-demo/report.html`. In this synthetic catalog, `atlas` gains a larger context window, `nova` appears and `retired` is missing. Select **Blocked example** to see why an empty collection produces zero proposed removals. Both pages work offline with no scripts, accounts or telemetry.

With Go 1.26 you can also run the demo directly from a clone using `go run ./cmd/diffleaf dataset demo --out review-demo`.

## Review a real update

Keep the last accepted package. Capture the next complete collection, compare it with that baseline and share the HTML report. This example uses two local transit files from the release ZIP or this repository.

```sh
./diffleaf dataset capture --spec examples/datasets/transit/spec.json --out stops-before
./diffleaf dataset capture --spec examples/datasets/transit/updated.json --out stops-after
./diffleaf dataset diff --format html --out stops.html stops-before stops-after
```

Open `stops.html` and inspect the source row for `S02`. The accessibility flag changed and a stop was added. The [walkthrough](docs/trial-guide.md) covers duplicate keys, type conversion, failed captures, a real Models.dev source and how to preview ordinary JSON or CSV files with `--dry-run`.

- **Bring an existing collector.** Use complete JSON, JSONL or CSV files, or an explicit public HTTPS endpoint. The [spec](docs/datasets.md) defines record selection, stable keys and JSON Schema.
- **Keep evidence.** Full packages contain the inputs, checksums and field locations. Git snapshot metadata alone cannot supply historical excerpts. Inspect reports before sharing because neighboring source fields may be visible.
- **Propose only the files you choose.** [Managed outputs](docs/managed-updates.md) replace an entire declared JSON array or CSV table. Keep handwritten fields separate. The optional [GitHub Action](examples/datasets/update-workflow.yml) defaults to read-only review.

## Fit and limits

Diffleaf fits small, complete catalogs maintained in Git. A simple key-based diff may suffice if you only need a change list. Use an upstream collector for pagination, authentication, dynamic pages or PDFs. Review removals manually because a well-formed partial response can still pass the minimum record count.

This is a public alpha. The Windows x64 archive has been tested locally. Linux x64 and Apple Silicon archives are experimental cross-builds. Treat Action-created PRs as experimental until the full hosted workflow is verified. See [release notes](docs/releases/v0.1.0-alpha.1.md) and [security guidance](SECURITY.md).

[Contribute a fixture or improvement](CONTRIBUTING.md) · [Report an issue](https://github.com/sadbody123/diffleaf/issues) · [AGPL-3.0-only](LICENSE)
