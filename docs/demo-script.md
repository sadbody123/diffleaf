# 75-second demo / 75 秒演示流程

Show how a maintainer can inspect one value, prepare a JSON update and reject an empty input. The demo uses the synthetic model catalog included with Diffleaf v0.1.0-alpha.1 and runs entirely offline.

用随包提供的合成模型目录展示三个步骤。先对照原文核验变化，再生成普通 JSON，最后看空结果如何被阻断。全程离线，不需要账号或 API 密钥。

## Before recording / 录制前

1. Follow [installation](install.md), verify checksums and run `./diffleaf --version`. The released binary shows `v0.1.0-alpha.1` and the `BUILD.json` source commit.
2. Follow the model section of [the trial guide](trial-guide.md) to create `models-before`, `models-after`, `models-empty` and `models-blocked.html`. If these paths already exist from a verified rehearsal, retain them; do not recapture over them.
3. Choose a new candidate working directory and initialize its catalog from the before package:

```sh
mkdir recording-worktree
./diffleaf dataset prepare-update --root recording-worktree --candidate models-before --initial --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

4. Rehearse the following sequence with distinct report paths and a separate `rehearsal-worktree`. For the actual take, reserve new `recording-01.json` / `recording-01.html` paths and the initialized `recording-worktree`. Its JSON should show atlas at 32000 and retired present before recording.
5. Keep a regular browser and text editor ready. Use a readable terminal font; hide unrelated private files and notifications. Do not record while another process modifies the candidate working tree.

## Run of show / 演示顺序

| Time | Action | Say / 解说 |
| --- | --- | --- |
| 0–8s | `./diffleaf --version` | “This alpha includes source context and ordinary catalog updates, with no extra runtime.” / “原文审阅和目录更新都在独立 Go 二进制里。” |
| 8–18s | Run the diff/report commands below | “These are complete synthetic before/after collections.” / “比较的是两份完整合成集合。” |
| 18–33s | Open `recording-01.html` | Show atlas context 32000 → 64000 and the original fragments beside `/models/atlas/limit/context`. Show nova added and retired proposed removed. |
| 33–46s | Run the explicit prepare command below | “Only the declared catalog and baseline are prepared in this local candidate working tree.” / “只准备明确声明的目录文件和基线。” |
| 46–55s | Open `recording-worktree/catalog/models.json` | Show ordinary array fields `context_window: 64000` and `tool_call: true`, nova present and retired absent. “Whole-file managed output; nothing committed or merged.” |
| 55–65s | Open `models-blocked.html` | “An empty source is blocked, with zero deletion proposals.” / “空输入被阻断，不会变成全部删除。” |
| 65–75s | `./diffleaf dataset verify models-after`; show [trial guide](trial-guide.md) | Show integrity verified / valid / 2 records. “Try your own JSON or CSV, including dry-run and invalid input, then tell us if you would use it again.” |

Diff and report commands for the take:

```sh
./diffleaf dataset diff --out recording-01.json models-before models-after
./diffleaf dataset report --out recording-01.html recording-01.json
```

Explicit catalog preparation:

```sh
./diffleaf dataset prepare-update --root recording-worktree --candidate models-after --before recording-worktree/baseline.json --baseline baseline.json --outputs ../examples/datasets/models/outputs.json
```

The CLI prepares a local candidate. It replaces the entire declared file, so handwritten fields would be lost. It keeps the full evidence packages unchanged. A metadata-only Git baseline cannot reproduce old source bytes.

PowerShell resolves `./diffleaf` to `diffleaf.exe`; an explicit `.exe` also works. Open HTML with `Start-Process ./recording-01.html` on Windows, `open recording-01.html` on macOS, or the Linux desktop file manager. The CLI does not launch a browser itself.

## If something fails / 遇到问题

- `output exists`: choose new report paths and a new working tree for the next take; do not erase useful evidence on camera.
- Missing report: inspect the exit status first; do not show a stale report from another run.
- Baseline drift or changed rules: inspect the candidate and configuration. Do not bypass the guard to finish recording.
- A live-source network failure: use the offline fixtures and label them synthetic; this demo never needs Models.dev access.
- To demonstrate failed preparation itself, run the invalid candidate command from the [trial guide](trial-guide.md). It intentionally exits 1 and leaves the prepared catalog and baseline unchanged.

For a longer demo, show transit CSV row and header context, preview the change with `--dry-run` and inspect the duplicate-key failure. GitHub PR mode is experimental and still needs hosted acceptance.
