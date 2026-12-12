# Transit stop changes / 公交站点变化

[outputs.json](outputs.json) maps this candidate to ordinary `catalog/stops.csv` columns. Follow [managed updates](../../../docs/managed-updates.md) to preview or prepare it alongside a baseline; the entire selected output file is managed.

These CSV fixtures are synthetic. The stable key is `stop_id`; `accessible` is explicitly converted from CSV text to boolean. CSV locations count logical records, with the header as row 1.

From the extracted archive/repository root:

```sh
./diffleaf dataset capture --spec examples/datasets/transit/spec.json --out transit-before
./diffleaf dataset capture --spec examples/datasets/transit/updated.json --out transit-after
./diffleaf dataset diff --out transit-diff.json transit-before transit-after
./diffleaf dataset report --out transit-report.html transit-diff.json
./diffleaf dataset verify transit-after
```

Expect 2 → 3 records and two changes: S02 accessibility false → true, S03 added. The report shows the saved CSV header and logical row beside each change. Inspect row 3 / column `accessible` in `transit-after/raw/city.bin` for full bytes. No stop name changes in this fixture.

Prepare ordinary CSV columns in a fresh candidate working tree:

```sh
mkdir transit-worktree
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-before --initial --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-after --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json --dry-run
```

Dry-run leaves `transit-worktree/catalog/stops.csv` at two data rows with S02 accessible false. Then explicitly prepare:

```sh
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-after --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
```

Expect the ordinary header `stop_id,name,accessible`, three rows and S02 accessible true, without evidence wrapper columns or JSON-encoded string cells. The whole CSV is managed; extra handwritten columns are not retained. CSV projection rejects null/arrays/objects—choose JSON for those values. No commit or merge occurs.

```sh
# Capture and diff intentionally exit 1 because S01 is duplicated.
./diffleaf dataset capture --spec examples/datasets/transit/invalid.json --out transit-invalid
./diffleaf dataset diff --out transit-blocked.json transit-before transit-invalid
# Verification/reporting exit 0; quality stays false and the diff stays blocked.
./diffleaf dataset verify transit-invalid
./diffleaf dataset report --out transit-blocked.html transit-blocked.json
# This also intentionally exits 1; neither managed file nor baseline changes.
./diffleaf dataset prepare-update --root transit-worktree --candidate transit-invalid --before transit-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/transit/outputs.json
```

预期重复主键阻断整个候选来源，0 条更新建议，已有基线与普通 CSV 不变。包、diff 和报告使用全新输出路径；受管工作树只在显式准备成功时更新。只改变本地文件名不算提取规则变化；更改 Schema 或字段映射则需要独立审阅。下一步见[试用指南](../../../docs/trial-guide.md)。
