# Dataset CLI / 数据更新审查

Diffleaf turns an explicitly selected JSON/CSV collection into a candidate update with checks and field locations. It does not discover sources, authenticate, scrape dynamic pages, or decide which competing source is true.

Diffleaf 把明确选择的 JSON/CSV 集合转为带质量检查和字段定位的候选更新。不自动发现来源、不处理登录、不抓取动态网页，也不裁决多个来源谁更可信。

## Build and commands / 构建与命令

Build Diffleaf with Go 1.26 using `go build -o diffleaf ./cmd/diffleaf`. On Windows, use `-o diffleaf.exe`. The [release ZIP](install.md) runs without a Go toolchain.

从源码构建只需要 Go 1.26。下载已编译版本后，无需安装 Go，解压即可运行。

| Command | Result / 行为 |
| --- | --- |
| `diffleaf dataset demo --out demo` | Offline synthetic normal and failed update; 离线合成案例 |
| `diffleaf dataset capture --spec spec.json --out candidate` | New immutable package, including diagnostics when acquisition fails |
| `diffleaf dataset diff --out diff.json before after` | Compare full package directories or Git `snapshot.json` metadata |
| `diffleaf dataset diff --initial --out diff.json candidate` | Propose the first baseline |
| `diffleaf dataset diff --check before after` | Also exit nonzero on any data change, for CI assertions |
| `diffleaf dataset verify candidate` | Offline integrity and extraction replay |
| `diffleaf dataset report --out report.html diff.json` | Escaped static HTML, no scripts or external requests |
| `diffleaf dataset report --format markdown diff.json` | Markdown on stdout; `--out` saves a new file |
| `diffleaf dataset prepare-update --candidate candidate --before datasets/baseline.json --baseline datasets/baseline.json --outputs outputs.json --dry-run` | Validate and preview explicitly managed JSON/CSV files; omit `--dry-run` to prepare the working tree |

Flags must precede positional arguments. Success exits 0, errors or blocked updates exit 1. A blocked diff is still written for review. `verify` distinguishes integrity from quality: an intact diagnostic package exits 0 with `quality_valid: false`. It does not approve that data. Invalid specifications can fail before a package exists. Exceeding the package output limit also fails without publishing a package.

参数放在位置参数之前。无效采集与被阻断的比较返回非零退出码；诊断包本身完整时，`verify` 可以成功，但其 `quality_valid` 仍为 `false`。采集命令从不推进基线，包、diff 和报告必须使用新路径；只有显式 `prepare-update` 可替换声明的工作树文件。See [managed updates](managed-updates.md).

## Minimal spec / 最小配置

```json
{
  "version": 1,
  "name": "public-catalog",
  "sources": [{
    "id": "catalog",
    "file": "input.json",
    "format": "json",
    "records": "/items",
    "fields": {"id": "/slug", "capacity": "/limits/capacity"},
    "min_records": 1
  }],
  "primary_key": ["id"],
  "schema": {
    "$schema": "https://json-schema.org/draft/2020-12/schema",
    "type": "object",
    "required": ["id", "capacity"],
    "additionalProperties": false,
    "properties": {
      "id": {"type": "string", "minLength": 1},
      "capacity": {"type": "integer", "minimum": 0}
    }
  },
  "budget": {"max_bytes": 8388608, "max_records": 10000, "max_requests": 3, "timeout_seconds": 30}
}
```

`file` is resolved relative to the spec, or may be an explicit absolute path. Substitute `url` for `file` to fetch public HTTPS; exactly one is required. Local imports are trusted files selected by the operator, not sandboxed third-party code. Imported evidence stops at the input file. It cannot establish a location in an original webpage that was never supplied.

本地路径相对配置文件解析，也接受明确的绝对路径。公开 HTTPS 使用 `url` 替换 `file`。导入已有采集器输出时，溯源边界是该文件，不会伪造原网页的字段位置。

Selection and mapping:

- `format`: UTF-8 `json`, `csv`, or `jsonl` (one JSON object per nonempty line). CSV locations count logical records, with header row 1; JSONL locations count physical lines.
- `records`: RFC 6901 JSON Pointer to an array or object map; empty means the root collection. Escape `/` as `~1` and `~` as `~0`. Arrays/maps enumerate one record per child.
- `each`: up to four further collection pointers, relative to each selected child, for nested catalogs. See the extraction tests. Use a narrow source scope to avoid huge packages.
- `fields`: output field → relative JSON Pointer; CSV uses exact header names. `$key` selects the current JSON object-map key. Omit mappings to include every record field. With mappings, ignored upstream fields are deliberately outside the output schema.
- `types`: optional explicit `string`, `number`, `integer`, `boolean` conversions by output field. CSV starts as strings; integers must parse as signed 64-bit decimal integers, booleans as `true`/`false`. Conversion is saved in the evidence. There is no implicit schema-driven coercion.
- `primary_key`: 1–16 scalar fields. Keys are unique **within a source**. Null/empty/missing keys and duplicates fail the whole source. Separate source IDs are not merged.
- `schema`: standard JSON Schema, Draft 2020-12 by default. Local `$defs`/`$ref` work; external/network/file references are disabled. `format` follows the validator's annotation default, not a universal date/URL validation promise.
- `min_records`: positive lower bound (default 1). Empty collections are blocked. To intentionally retire a whole dataset, use a separately reviewed repository change.
- `license`: optional descriptive source-license note, not a claim of official ownership or an automated legal decision.

首版使用标准 JSON Schema，不新增自定义规则语言。JSON Pointer、CSV 行列或 JSONL 行号随字段保存；显式类型转换也会记录。映射没有选择的上游字段不参与校验。字符串/布尔值/数字主键在来源内部唯一，不跨来源合并。

Bounds: 1–16 sources; defaults above are **per source**, including redirect/retry requests. Hard limits are 32 MiB input per source, 100,000 records per source, 10 requests, 120 seconds, 256 explicit mappings, 128 JSON nesting levels; each output member must fit 32 MiB and the package members together 256 MiB. Inputs use UTF-8 JSON without duplicate object keys. CSV column counts and headers must be consistent. Numeric JSON spellings are preserved; use string IDs for stable identity across producers with different numeric formatting.

## Network and completeness / 网络与完整性

HTTPS only; no credentials, cookies or authorization headers. Userinfo and common credential-bearing query names are rejected. Do not place secrets in source URLs: URLs are saved in packages and reports. Private/reserved IPs and DNS rebinding are blocked by the shared safe transport; environment proxies are not used. Redirects stay on the configured exact host and path. HTTP 429/5xx retries consume the request budget and total deadline. Other unsuccessful statuses, partial responses, any `Link` pagination header, oversized bodies and broken reads fail closed.

来源范围由用户配置，工具不会把它自动标为“官方来源”。首版不跟随分页；带分页提示或部分响应必须先由外部采集器整理为完整文件。预算按来源执行，总资源仍有包大小上限。

`complete: true` means every configured source was acquired and parsed within these checks. It cannot detect a well-formed but silently shortened upstream response. Set a realistic minimum, inspect all `removal_proposed` records, and keep the baseline tied to a reviewed commit. This is a bounded quality gate, not a proof of exhaustive source coverage.

`complete` 只表示配置中的来源均通过已实现检查，不能证明上游静默返回的部分集合就是全量。设置合理最小记录数，并人工审阅删除建议。

## Packages and baselines / 文件包与基线

```text
candidate/
  manifest.json    SHA-256 inventory
  spec.json        normalized configuration
  snapshot.json    records, field locations, source/rule/parser hashes, time
  quality.json     complete/valid flags and errors
  records.jsonl    normalized records with keys and evidence
  records.csv      source/key columns and JSON-encoded value cells
  raw/<id>.bin     original bytes acquired successfully
```

`verify` checks member paths, symlinks, byte hashes, metadata, source identities, then re-extracts source bytes using the saved rules and compares every field location and CSV/JSONL projection. Diagnostic failures are preserved as failures. Unknown parser versions fail verification rather than being silently reinterpreted. Retain the matching CLI version for old packages.

CSV values are JSON-encoded cells to preserve types; this is a review export rather than a drop-in copy of the original CSV. SHA-256 establishes internal consistency, not the truth of the source, a signature, or a third-party timestamp. Someone who replaces all data, rules and hashes consistently can create a different valid package.

Git stores `snapshot.json` as the accepted baseline. It contains values and locations but not source bytes: comparisons state that historical evidence was not replayed. Save full packages elsewhere if you need durable historical verification. The Action keeps artifacts for 30 days, subject to repository policy; expiration does not remove the Git baseline.

包校验重放保存的原文并核对字段定位，不仅比较哈希。Git 中只保存轻量 `snapshot.json`；历史原文需要另行保留完整包。哈希与本机时间不提供真实性或第三方时间认证。

`diff` distinguishes source-byte changes from field changes. Reordering records may change source hashes and locations without changing data. Extraction rules/schema/source identity or parser changes are flagged and block the automatic PR path, even if the underlying source is unchanged. Local input filename and request budget changes do not count as extraction-rule changes. A deliberate rule/parser migration requires separate human review of a newly verified snapshot before accepting it as the new baseline.

Snapshot creation uses an exclusive output lock and same-parent staging/rename. An existing package is never replaced; interrupted staging is not a published snapshot. A process killed without cleanup may leave `<out>.lock`; inspect it before manually removing it. Repeat captures can differ in timestamp but produce the same semantic data hash. Only explicit `prepare-update` prepares a baseline in the local working tree; no command commits or merges it.

When `diff` receives full packages, it embeds bounded original-source excerpts for changed fields. Reports show the original JSON token, CSV logical row/header or JSONL line along with its location and conversion. The excerpt is escaped and may be truncated; retain the full evidence packages for complete inspection. A metadata-only baseline has no historical source bytes: its before-context is explicitly unavailable. Reports of older diffs also disclose unavailable context. Generating a report never fetches source URLs or reads paths from an untrusted diff.

完整包比较生成的报告可直接查看前后原文片段。片段有字节上限，截断会标明；JSON 是保存的原始字节，CSV/JSONL 显示对应原文行。仅有 Git 元数据的历史基线不会伪造旧原文，报告显示不可用。字段转换仍以保存的规则和定位为依据，原文片段本身不证明事实真实。

## GitHub Action / 工作流集成

Start with [the read-only workflow](../examples/datasets/update-workflow.yml). Copy both `examples/datasets/models/spec.json` and `examples/datasets/models/live-outputs.json` into the same locations in the consumer repository. The composite Action uses Bash and Git on Linux and builds Diffleaf from the selected revision. These runner tools are not requirements for a downloaded CLI. It fetches the default branch and reads the accepted baseline from that commit, never from a previous artifact or an open PR. Network/authentication failures fetching that branch stop the job.

To enable PRs, pin a reviewed Action commit, set `create-pull-request: 'true'`, grant `contents: write` and `pull-requests: write`, and allow Actions to create PRs in repository settings. Checkout the current default branch. Set `output-config` to [declare ordinary JSON/CSV data files](managed-updates.md); otherwise only the baseline is updated. Go validates and prepares the explicit changed-path allowlist. Branch names are stable per baseline. Use workflow concurrency per dataset as in the example. The Action does not merge, push raw source files, or execute uploaded source code. Run write-enabled jobs only on trusted schedules/manual events, never on untrusted PR code.

Action 默认只输出报告和 artifact。写入模式要求显式开启、工作流权限和默认分支检出；每个基线使用稳定更新分支，默认不自动合并。抓取或比较失败时不会创建新更新。之前的待审阅 PR 可能仍存在；失败运行不会撤销它，合并前必须检查最新运行。

The initial run proposes every row as added. No-change runs do not open new PRs. A blocked/failed run leaves earlier pending PRs untouched; inspect the latest run before merging. Full context reports stay in the artifact; PR bodies and job summaries use `report --format markdown --summary`, a Go-generated preview bounded to 48 KiB before the artifact link. Omitted fields and shortened values are labeled. Full reports remain subject to input/output resource limits. Hosted PR creation and repeated updates are experimental and still need end-to-end verification.

Outputs include `changed`, `blocked`, runner-local `package-path` / `diff-path`, `artifact-url`, `updated-paths` and `pull-request-number` / `pull-request-operation`. `changed` is false if capture, comparison, reporting, managed-output preparation, artifact upload or an opted-in PR update fails; `blocked` is true and the Action fails. PR mode rejects unrelated staged work and paths Git cannot add (including ignored new outputs). Diagnostic files may still exist. Each invocation uses a separate artifact name, including repeated calls for the same baseline within one job, while keeping the same PR branch.

报告、artifact 或 PR 步骤失败时，Action 返回失败，输出 `blocked=true`、`changed=false`。同一任务重复调用会生成独立的 artifact，并使用稳定的 PR 分支。合并前请检查最新一次运行的结果与 PR 中实际执行的检查。

托管 PR 的创建与重复更新仍待端到端验收。先在独立仓库运行只读示例，确认采集范围与输出符合预期，再锁定已审阅的 Action 提交并开启写权限。

## Architecture / 架构

`spec → bounded input → schema + key checks → immutable package → offline replay → diff → static review → optional PR`

`internal/dataset` implements the pipeline in Go. `internal/acquisition` validates addresses before dialing public HTTPS sources. The CLI uses a JSON Schema validator and writes ordinary files. It requires no database service.
