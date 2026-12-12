# First developer trial / 首次开发者试用

After [installation](install.md), run these examples from the extracted Diffleaf v0.1.0-alpha.1 folder or a source checkout containing a built CLI. Both examples use synthetic fixtures. You can inspect source excerpts, try [managed updates](managed-updates.md) and see how bad input affects an existing catalog without a network connection.

在解压后的根目录或已构建 CLI 的源码根目录执行。前两个示例的数据均为合成材料，不需要联网。请为每次试用选择新的输出路径。文中标明退出码为 1 的命令用于演示阻断，请逐条执行。

The commands below work from the bundle root in PowerShell and POSIX shells. PowerShell resolves `./diffleaf` to `diffleaf.exe`; you may write `./diffleaf.exe` explicitly on Windows. No PATH installation is needed.

```sh
./diffleaf --version
```

## 1. Model catalog: review an update / 模型目录更新

```sh
./diffleaf dataset capture --spec examples/datasets/models/offline.json --out models-before
./diffleaf dataset capture --spec examples/datasets/models/updated.json --out models-after
./diffleaf dataset diff --out models-diff.json models-before models-after
./diffleaf dataset report --out models-report.html models-diff.json
./diffleaf dataset verify models-after
```

Expected: two records in each package; **three record changes**. `atlas` changes context from 32000 to 64000 and tools from false to true; `nova` is added; `retired` becomes a removal proposal. The report distinguishes each old and new source location. Locate `/models/atlas/limit/context` in `models-before/raw/catalog.bin` and `models-after/raw/catalog.bin` to check the original values yourself. `$key` identifies object-map keys, so source order does not establish identity.

预期是 3 条记录发生变化。打开 `models-report.html`，直接查看变化旁的前后原文片段、字节位置和 JSON Pointer；需要完整输入时再查看两份 `raw/catalog.bin`。`removal_proposed` 必须由人审阅，比较本身不会替你删除已接受数据。

Prepare an ordinary JSON catalog in a **new**, isolated working directory:

```sh
mkdir models-worktree
./diffleaf dataset prepare-update --root models-worktree --candidate models-before --initial --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
./diffleaf dataset prepare-update --root models-worktree --candidate models-after --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json --dry-run
```

Open `models-worktree/catalog/models.json`: after dry-run it still contains `atlas` with `context_window: 32000` and `retired`. The output mapping renames `context` to `context_window` and `tools` to `tool_call`. Now explicitly prepare the update:

```sh
./diffleaf dataset prepare-update --root models-worktree --candidate models-after --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

Expected: a plain JSON **array**, without evidence wrapper columns, containing `atlas` (`context_window: 64000`, `tool_call: true`) and `nova`; `retired` is absent from this candidate working tree. This replaces the whole declared file and does not preserve extra handwritten fields. Nothing is committed or merged. In a repository, review removals and the generated file before accepting its PR.

这里输出的是普通 JSON 数组，字段可以显式重命名；`--dry-run` 前后目录内容不变。只有最后一条显式准备命令替换受管文件和本地基线，不会自动提交 Git 或改变已接受的默认分支。人工字段应放在其他文件，不要声明为整文件受管。

Now try an empty upstream result. The following two commands intentionally exit **1**:

```sh
./diffleaf dataset capture --spec examples/datasets/models/empty.json --out models-empty
./diffleaf dataset diff --out models-blocked.json models-before models-empty
```

Then these succeed:

```sh
./diffleaf dataset verify models-empty
./diffleaf dataset report --out models-blocked.html models-blocked.json
```

Try preparing the invalid candidate; this intentionally exits **1**:

```sh
./diffleaf dataset prepare-update --root models-worktree --candidate models-empty --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

Expected: `verify` reports `quality_valid: false`; the blocked report has **zero changes**, rather than proposing deletion of the whole catalog. `models-before` remains unchanged. If embedding this in a script with `set -e`, explicitly handle these expected nonzero commands; never suppress errors in a real update pipeline.

The invalid preparation also leaves `models-worktree/catalog/models.json` and its baseline unchanged: `atlas` remains at 64000 and `nova` remains present. Invalid evidence being intact never permits a catalog write.

## 2. Transit stops: CSV conversion and duplicate protection / 公交 CSV

```sh
./diffleaf dataset capture --spec examples/datasets/transit/spec.json --out transit-before
./diffleaf dataset capture --spec examples/datasets/transit/updated.json --out transit-after
./diffleaf dataset diff --out transit-diff.json transit-before transit-after
./diffleaf dataset report --out transit-report.html transit-diff.json
./diffleaf dataset verify transit-after
```

Expected: **2 → 3 records**, with **two record changes**: `S02.accessible` changes from false to true and `S03` is added. The report includes the original CSV header and logical row next to each changed value. In `transit-after/raw/city.bin`, this is logical row 3, column `accessible`; header is row 1. The source contains text, and the spec explicitly converts `accessible` to boolean. The report records that conversion.

Prepare ordinary CSV columns using the bundled output mapping:

```sh
mkdir transit-worktree
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-before --initial --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-after --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json --dry-run
```

After dry-run, `transit-worktree/catalog/stops.csv` still has two data rows and `S02.accessible` remains `false`. Then prepare the update:

```sh
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-after --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
```

Expected: header `stop_id,name,accessible`, three data rows, `S02.accessible` now `true`, and `S03` present. This is an ordinary CSV file: values are not JSON-encoded cells and there are no evidence wrapper columns. CSV outputs accept non-null scalar fields; use JSON for null, arrays or objects. The entire selected CSV is managed.

The invalid fixture repeats primary key `S01`. Capture and diff intentionally exit **1**; verify and report then succeed with invalid quality and a blocked update:

```sh
./diffleaf dataset capture --spec examples/datasets/transit/invalid.json --out transit-invalid
./diffleaf dataset diff --out transit-blocked.json transit-before transit-invalid
./diffleaf dataset verify transit-invalid
./diffleaf dataset report --out transit-blocked.html transit-blocked.json
```

Preparing that invalid candidate also intentionally exits **1**:

```sh
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-invalid --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
```

预期重复主键阻断整个来源，而不是悄悄选择其中一行。两份有效配置只改变本地输入文件名，因此正常更新不会被标成提取规则变化。

`transit-worktree/catalog/stops.csv` and its baseline remain unchanged after the rejected preparation.

## Compact summaries and historical context / 摘要与历史原文

```sh
./diffleaf dataset report --format markdown --summary --out models-summary.md models-diff.json
```

This Go-generated preview is limited to 48 KiB before the Action adds an artifact link. Shortened values and omitted changes are labeled; complete original contexts remain in the full HTML/Markdown reports and evidence artifact. If the before input is only a Git `snapshot.json`, the report explicitly marks historical source context unavailable. It never fetches or invents missing old bytes. Reports can include neighboring, unmapped source fields; inspect what you share.

## Optional: Models.dev live input / 可选的真实来源

The [live specification](../examples/datasets/models/spec.json) reads the Anthropic model map from [Models.dev](https://models.dev/api.json); the upstream project is [anomalyco/models.dev](https://github.com/anomalyco/models.dev). It is separate from the synthetic catalog above. Do not compare their baselines: their source identities and rules differ.

```sh
./diffleaf dataset capture --spec examples/datasets/models/spec.json --out models-live-1
./diffleaf dataset verify models-live-1
./diffleaf dataset diff --initial --out models-live-diff.json models-live-1
./diffleaf dataset report --out models-live.html models-live-diff.json
```

To preview the first catalog in a separate worktree, use [live-outputs.json](../examples/datasets/models/live-outputs.json). Its source ID `models-dev` matches the live spec. The offline source `catalog` has a different mapping.

```sh
mkdir models-live-worktree
./diffleaf dataset prepare-update --root models-live-worktree --candidate models-live-1 --initial --baseline baseline.json --outputs ../examples/datasets/models/live-outputs.json --dry-run
```

The preview lists the target baseline and catalog paths without writing them. Inspect `models-live.html` before removing `--dry-run`.

实时配置和合成示例的来源标识不同。请在独立目录中使用 `live-outputs.json` 预检，并逐条审阅结果。后续更新应对比人工接受的基线。

There is no fixed expected live record count. Review upstream licensing before redistributing real responses. This CLI does not certify model claims or prices. DNS, timeouts, upstream drift or unavailable service may block capture; do not bypass private-network checks to complete a demo. Later capture into `models-live-2` and compare it with the **accepted** first package after manual review. A source that did not change should produce zero record changes.

## Try your own complete collection / 接入自己的数据

Copy one example directory to a new directory. Replace its local file with a complete JSON/CSV collection, choose stable key fields, edit the JSON Schema and set a realistic positive `min_records`. Local input paths are resolved relative to the spec file. Run capture → verify → diff → report; inspect at least one changed field in the original bytes before manually accepting a candidate. Do not use changing row numbers as primary keys.

This alpha supports explicit public HTTPS or local files. Dynamic pages, PDF extraction, authentication and pagination remain upstream tasks. A well-formed silently shortened response may pass if it still exceeds `min_records`: inspect removals. GitHub PR mode is experimental and awaits hosted acceptance. Start with local review.

复制配置后更换数据、主键、Schema 和最小记录数。不要直接复制一个不符合自己数据规模的阈值。配置变化会显式阻断自动更新；先人工审核新的规则和快照，再建立新基线。完整证据包应保存在你自己的位置，采集不会自动推进基线；只有显式 `prepare-update` 会准备本地受管文件。

## Send useful feedback / 自愿反馈

Share observations in a [GitHub issue](https://github.com/sadbody123/diffleaf/issues). This is optional. The CLI sends no telemetry. Do not attach private source data, credentials, tokens or raw personal records.

```text
Version and source commit (`diffleaf --version`):
OS / architecture:
Offline models: passed / failed; command and error:
Offline transit: passed / failed; command and error:
Time to first report / time to inspect a field:
Own collection format, approximate rows and prior update script:
Managed JSON/CSV output / dry-run / invalid preparation: passed or failed:
What was easier? What did your existing script do better?
Any invalid update missed or valid update incorrectly blocked?
Would you independently use it for the next update? Why / why not?
Minimal synthetic reproduction, if there is a bug:
```
