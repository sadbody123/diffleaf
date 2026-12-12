# Diffleaf

**合并 JSON 或 CSV 更新前，先看每个值的原文依据。** Diffleaf 按主键匹配记录，区分新增、字段修改和待审阅移除。空结果、重复主键或不符合约束的数据会阻断更新。

[在线查看示例](https://sadbody123.github.io/diffleaf/) · [查看空结果阻断](https://sadbody123.github.io/diffleaf/blocked.html) · [下载 CLI](https://github.com/sadbody123/diffleaf/releases/tag/v0.1.0-alpha.1) · [English](README.md)

[![Diffleaf 展示 atlas 上下文长度的前后值和对应 JSON 原文](docs/review.png)](https://sadbody123.github.io/diffleaf/)

按照[安装说明](docs/install.md)校验并解压，在解压目录运行以下命令。Windows 也可以使用 `./diffleaf.exe`。

```sh
./diffleaf dataset demo --out review-demo
./diffleaf dataset verify review-demo/after
```

打开 `review-demo/report.html`。在这份合成示例中，`atlas` 的上下文长度从 32000 变为 64000，`nova` 为新增记录，`retired` 需要人工确认是否移除。点击右上角的 **Blocked example**，可以看到空结果为何没有产生任何删除建议。报告可离线查看，无需账号、密钥或额外运行时。

已有 Go 1.26 的开发者可在仓库根目录直接执行 `go run ./cmd/diffleaf dataset demo --out review-demo`。

## 接入自己的数据

1. 跟着[模型 JSON 与公交 CSV 示例](docs/trial-guide.md)完成一次采集和比较。可以导入现有采集器生成的 JSON、CSV、JSONL，或指定完整的公开 HTTPS 数据源。
2. 根据[命令与配置](docs/datasets.md)选择记录、稳定主键、字段映射和 JSON Schema。保留完整证据包，历史快照元数据无法还原旧原文。
3. 用 [`prepare-update --dry-run`](docs/managed-updates.md) 预览改动，再决定是否准备受管文件。受管输出会整体替换指定的 JSON 数组或 CSV 表，请将手写字段单独保存。
4. 需要定时检查时，复制[只读 GitHub Action 示例](examples/datasets/update-workflow.yml)。创建和更新数据 PR 的托管流程仍处于实验阶段。

适合 Git 中的小型完整目录。登录、分页、动态网页和 PDF 由上游采集器处理。格式合法的截短数据仍可能通过最低条数检查，移除记录需要人工核对。原文片段可能包含未映射字段，分享前请检查报告与证据包。

首个公开 alpha 的 Windows x64 压缩包已在本机解压运行。Linux x64 和 Apple Silicon 提供交叉编译试用包。详见[版本说明](docs/releases/v0.1.0-alpha.1.md)、[安全说明](SECURITY.md)和[贡献指南](CONTRIBUTING.md)。项目采用 [AGPL-3.0-only](LICENSE)。
