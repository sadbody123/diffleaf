# Model capability changes / 模型目录变化

[outputs.json](outputs.json) maps this candidate to an ordinary `catalog/models.json` array. Follow [managed updates](../../../docs/managed-updates.md) to preview or prepare it alongside a baseline; the entire selected output file is managed.

Synthetic fixtures imitate a nested JSON object map. They do not describe real models. `offline.json` reads `before.json`; `updated.json` reads `after.json`; `empty.json` reads an empty collection. The mapping uses stable object keys and records JSON Pointers to each value.

From the extracted archive/repository root:

```sh
./diffleaf dataset capture --spec examples/datasets/models/offline.json --out models-before
./diffleaf dataset capture --spec examples/datasets/models/updated.json --out models-after
./diffleaf dataset diff --out models-diff.json models-before models-after
./diffleaf dataset report --out models-report.html models-diff.json
./diffleaf dataset verify models-after
```

Expect three changes: `atlas` context 32000 → 64000 and tools false → true, `nova` added, `retired` proposed removed. Open the report to inspect the original before/after fragments beside `/models/atlas/limit/context`; full bytes remain in each package's `raw/catalog.bin`.

Prepare a normal JSON array in a fresh candidate working tree:

```sh
mkdir models-worktree
./diffleaf dataset prepare-update --root models-worktree --candidate models-before --initial --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
./diffleaf dataset prepare-update --root models-worktree --candidate models-after --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json --dry-run
```

Dry-run leaves `models-worktree/catalog/models.json` unchanged: atlas context remains 32000 and retired remains present. The mapping renames `context` to `context_window` and `tools` to `tool_call`. Then explicitly prepare:

```sh
./diffleaf dataset prepare-update --root models-worktree --candidate models-after --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

The output is a plain array with atlas (`context_window: 64000`, `tool_call: true`) and nova. It replaces the whole declared file, so extra handwritten fields are not retained. No commit or merge occurs; review removals before accepting a real repository update.

```sh
# These two commands intentionally exit 1.
./diffleaf dataset capture --spec examples/datasets/models/empty.json --out models-empty
./diffleaf dataset diff --out models-blocked.json models-before models-empty
# These exit 0, while exposing invalid quality / a blocked update.
./diffleaf dataset verify models-empty
./diffleaf dataset report --out models-blocked.html models-blocked.json
# This also intentionally exits 1; neither managed file nor baseline changes.
./diffleaf dataset prepare-update --root models-worktree --candidate models-empty --before models-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

空集合应生成无效诊断包；阻断报告为 0 个变化。`verify` 成功仅代表材料完整，不代表数据有效。已有 `models-before` 不被修改。详细说明与可选 Models.dev 实时步骤见[试用指南](../../../docs/trial-guide.md)。实时输入 [spec.json](spec.json) 必须配合 [live-outputs.json](live-outputs.json) 使用。

For optional live updates, use [spec.json](spec.json) with [live-outputs.json](live-outputs.json). Both select `models-dev`. Keep this live baseline separate from the synthetic `catalog` example.
