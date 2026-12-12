# Two offline examples / 两个离线示例

Both examples use synthetic data distributed with Diffleaf under AGPL-3.0-only. Run commands from the extracted archive or repository root.

每个试用包都包含这两个目录；从解压目录根目录执行即可。PowerShell 可用 `./diffleaf` 或 `./diffleaf.exe`，Linux/macOS 使用 `./diffleaf`。无需安装到 PATH。

| Example | Normal update | Failure case |
| --- | --- | --- |
| [Model catalog](models/README.md) | 2 → 2 records; atlas changes, nova added, retired proposed removed | Empty collection blocks all update proposals |
| [Transit stops](transit/README.md) | 2 → 3 records; S02 accessibility changes, S03 added | Duplicate S01 key blocks the candidate |

Read [installation](../../docs/install.md), [the full trial and feedback guide](../../docs/trial-guide.md) and [the demo script](../../docs/demo-script.md). Use fresh paths for packages, diffs and reports. `prepare-update` can replace declared catalog files and the baseline.

For the **optional live** Models.dev example, pair [spec.json](models/spec.json) with [live-outputs.json](models/live-outputs.json). The offline example uses [offline.json](models/offline.json), [updated.json](models/updated.json) and [outputs.json](models/outputs.json). Keep separate baselines for the two sources.

Copy the [read-only workflow](update-workflow.yml) plus both live configuration files into a consumer repository to try the GitHub Action. Hosted PR creation and updates still need end-to-end verification.

本地合成模型目录使用 `outputs.json`。可选的 Models.dev 实时来源使用 `live-outputs.json`，两种配置需分别建立基线。
