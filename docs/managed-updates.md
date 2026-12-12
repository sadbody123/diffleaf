# Managed JSON/CSV updates / 受管数据文件更新

The Go core can prepare an accepted baseline and ordinary JSON/CSV files in a local working tree. It verifies the full candidate package and recomputes the comparison before writing. The Action calls this same implementation; there is no separate data converter in Bash, Python or Node.

Go 核心先验证完整候选包并重新比较，再准备轻量基线和普通 JSON/CSV 文件。Action 调用同一套实现。只有显式 `prepare-update` 会替换受管文件；capture、diff、report 和证据包仍保持不覆写语义。

Start with the [two offline examples](trial-guide.md) and try a dry run in a fresh directory.

## Declare fully managed files / 明确整文件受管

```json
{
  "version": 1,
  "outputs": [{
    "path": "catalog/models.json",
    "source": "catalog",
    "format": "json",
    "fields": [
      {"name": "id", "field": "id"},
      {"name": "context_window", "field": "context"},
      {"name": "tool_call", "field": "tools"}
    ]
  }]
}
```

`path` is relative to the working-tree root. `source` selects one source ID from the verified candidate. Each explicit field maps a normalized record field to an output name. Records are sorted by their stable key. JSON is an array of objects; CSV uses the configured field order as its header. These files omit the evidence package's `source_id`, `record_key` and JSON-encoded CSV wrapper columns.

For CSV use `"format": "csv"` and a `.csv` path. Strings are normal CSV strings, booleans are `true`/`false`, and numbers retain their representation. Quoting/newlines use the standard CSV writer. Null and nested values are rejected for CSV; use JSON when those distinctions matter. Unknown sources, missing fields, duplicate output names/paths or zero selected records fail preparation.

这是**整文件生成替换**，不是把少数字段合并进任意已有文档。可以接管用户现有的 JSON 数组或带表头 CSV；首次运行会按声明格式规范化整个文件。人工备注、额外字段、JSON 外层对象、注释或自定义排版不会保留。把人工维护内容放在其他文件；不要把它声明为受管输出。删除记录仍须在 PR 中人工审阅。

Use the [synthetic model mapping](../examples/datasets/models/outputs.json) for source `catalog`, the [Models.dev mapping](../examples/datasets/models/live-outputs.json) for source `models-dev`, or the [transit CSV mapping](../examples/datasets/transit/outputs.json) for source `city`. Each configuration's output paths belong to the consumer working tree, not to the config directory.

## Preview and prepare locally / 本地预检与准备

After the [two-example trial](trial-guide.md), these commands use the captured `models-before` and `models-after` packages. Run at the bundle/repository root and choose a **new** working directory:

```sh
mkdir trial-worktree
./diffleaf dataset prepare-update --root trial-worktree --candidate models-before --initial --baseline datasets/models-baseline.json --outputs ../examples/datasets/models/outputs.json --dry-run
./diffleaf dataset prepare-update --root trial-worktree --candidate models-before --initial --baseline datasets/models-baseline.json --outputs ../examples/datasets/models/outputs.json
./diffleaf dataset prepare-update --root trial-worktree --candidate models-after --before trial-worktree/datasets/models-baseline.json --baseline datasets/models-baseline.json --outputs ../examples/datasets/models/outputs.json --dry-run
./diffleaf dataset prepare-update --root trial-worktree --candidate models-after --before trial-worktree/datasets/models-baseline.json --baseline datasets/models-baseline.json --outputs ../examples/datasets/models/outputs.json
```

Inspect `trial-worktree/catalog/models.json`: `atlas` has a `context_window` of 64000, `nova` is added and `retired` is absent in this **candidate working tree**. Nothing was committed or merged. In a real repository the accepted default branch changes only after its PR is reviewed and merged. Keep a copy of the original baseline when comparing a before/after report.

`--dry-run` performs validation and returns paths without changing files or creating output directories. `--initial` requires an absent baseline; otherwise `--before` is mandatory. The current baseline must match the accepted snapshot bytes, protecting against drift. Invalid captures, changed rules/parser and changed baselines fail before preparation. A no-change dataset does not refresh timestamps or repair unrelated output drift; output-contract changes require an explicit separately reviewed regeneration.

When adopting outputs for an existing baseline with unchanged data, initialize a new baseline path with `--initial`, review the generated catalog and the baseline migration together, then update the workflow to that path. Keep the previous baseline until the migration is accepted. The same deliberate procedure applies to an output-contract-only change; it is not treated as an upstream data update.

Paths: `--root`, `--candidate` and `--before` resolve from the invocation directory. The managed `--baseline` is root-relative; `--outputs` and repeatable `--protect` are root-relative unless absolute. `--protect` prevents a selected input/configuration from being overwritten; `--spec` protects a selected source spec and its local input files, and is supplied by the Action. Use one dataset workflow concurrency group and isolated checkouts.

All files are validated and generated before replacement. Only explicit JSON/CSV paths are allowed; parent traversal, Git metadata, symlinks and nonregular output files are rejected. Writes use staged files, baseline last, with rollback on ordinary commit errors. This is not a filesystem-wide atomic transaction or protection against process/power loss: inspect the working tree after interruption and use Git to discard an uncommitted candidate before retrying. No default-branch push or automatic merge occurs.

## Action integration / 工作流

```yaml
- uses: sadbody123/diffleaf@v0.1.0-alpha.1
  with:
    spec: examples/datasets/models/spec.json
    baseline: datasets/models-baseline.json
    output-config: examples/datasets/models/live-outputs.json
    create-pull-request: 'false'
```

Copy the [live spec](../examples/datasets/models/spec.json) and [live output mapping](../examples/datasets/models/live-outputs.json) into the same paths in your repository. Pin the Action to a reviewed commit SHA before granting write access. Read-only mode validates/previews the managed files for a changed candidate without writing them. Set `create-pull-request: 'true'` with the documented permissions to prepare files and propose a PR. With `output-config` omitted, baseline-only behavior remains compatible. The PR allowlist comes from Go and contains only changed managed data paths and the baseline; the spec is protected. Raw captures remain in the artifact.

The Action still reads accepted state from the default branch and refuses PR mode on a different checkout or with pre-staged changes. The index is checked again immediately before the PR step; the Action does not reset another user's staged work. Capture, comparison, report, output preparation, upload or PR failures block success; the PR step requires successful preparation and artifact upload. `updated-paths` exposes the prepared/previewed path list. Keep the [workflow concurrency example](../examples/datasets/update-workflow.yml).

Full HTML/Markdown reports include bounded original-source excerpts, which can contain unmapped neighboring JSON fields or a complete CSV row. Review what the source contains before sharing reports. The PR body and job summary use a compact Go-generated summary (at most 48 KiB before the artifact link), with explicit omissions/value previews; complete contexts remain in the report artifact. The full raw evidence package is not committed to Git.

Hosted creation and updating of data PRs still need end-to-end verification. Start in read-only mode and check the reports before enabling writes.

本地示例使用 `outputs.json`，而 Models.dev 实时采集使用 `live-outputs.json`。两份配置所选的来源不同，不可混用。GitHub Action 实际创建和更新 PR 仍待验收，请先以只读模式检查结果。
