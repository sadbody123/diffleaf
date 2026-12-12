# Install Diffleaf / 安装 Diffleaf

Download the ZIP for your computer and `SHA256SUMS` from [Diffleaf v0.1.0-alpha.1](https://github.com/sadbody123/diffleaf/releases/tag/v0.1.0-alpha.1). Put both files in one directory. The CLI runs without additional software or a service account. Open the generated reports in a regular browser.

从[发布页](https://github.com/sadbody123/diffleaf/releases/tag/v0.1.0-alpha.1)下载对应平台的 ZIP 和 `SHA256SUMS`，放在同一目录。按下方步骤验证校验和再解压。无需安装额外运行时或注册账号，演示可以完全离线运行。

| Your computer / 设备 | Archive / 压缩包 | Validation / 验证范围 |
| --- | --- | --- |
| Windows x64 | `diffleaf-v0.1.0-alpha.1-windows-amd64.zip` | Extracted binary tested on the maintainer's Windows machine; clean-machine CI pending |
| Linux x64 | `diffleaf-v0.1.0-alpha.1-linux-amd64.zip` | Experimental cross-build; native execution pending |
| macOS Apple Silicon | `diffleaf-v0.1.0-alpha.1-darwin-arm64.zip` | Experimental cross-build; native execution pending |

The Windows binary is unsigned and the macOS binary is not notarized. Follow your device's security policy. For other platforms, build from source using the instructions below.

此版本没有 Windows 代码签名或 Apple 公证。遇到系统阻止时，请核对文件来源并遵守设备安全策略。

## Windows PowerShell

Put the ZIP and `SHA256SUMS` in the same directory, then run:

```powershell
$archive = 'diffleaf-v0.1.0-alpha.1-windows-amd64.zip'
$line = @(Get-Content ./SHA256SUMS | Where-Object { $_.EndsWith("  $archive") })
if ($line.Count -ne 1) { throw 'Missing or duplicate checksum entry' }
$expected = ($line[0] -split '\s+')[0].ToLowerInvariant()
$actual = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
if ($actual -ne $expected) { throw 'Checksum mismatch: do not run this archive' }
Expand-Archive -LiteralPath $archive -DestinationPath ./diffleaf-trial
Set-Location ./diffleaf-trial
./diffleaf.exe --version
./diffleaf.exe dataset demo --out review-demo
./diffleaf.exe dataset verify review-demo/after
Start-Process ./review-demo/report.html
Start-Process ./review-demo/blocked.html
```

`--version` must show `v0.1.0-alpha.1` and the source commit recorded in `BUILD.json`. Verification prints `integrity: verified`, `quality_valid: true`, `records: 2`. The normal report shows three record changes with before/after excerpts. The empty-input report shows a blocked update and zero proposed changes. Keep the extracted directory for the [two-example walkthrough](trial-guide.md). Only `diffleaf.exe` is needed for your own data.

## Linux / macOS terminal

Use **one** archive name that matches your platform. Run the checksum command for your OS, before extracting:

Linux x64:

```sh
archive=diffleaf-v0.1.0-alpha.1-linux-amd64.zip
grep -F "  $archive" SHA256SUMS | sha256sum --check --strict -
```

macOS Apple Silicon:

```sh
archive=diffleaf-v0.1.0-alpha.1-darwin-arm64.zip
grep -F "  $archive" SHA256SUMS | shasum -a 256 --check -
```

Continue **only** if the selected ZIP is reported `OK` and the checksum command exits 0:

```sh
unzip "$archive" -d diffleaf-trial
cd diffleaf-trial
chmod +x ./diffleaf
./diffleaf --version
./diffleaf dataset demo --out review-demo
./diffleaf dataset verify review-demo/after
```

Open `review-demo/report.html` and `review-demo/blocked.html` in your browser (`open review-demo/report.html` on macOS, or your desktop file manager on Linux). These builds have not yet passed native hosted acceptance. Please include the OS/architecture and `--version` output if an experimental build fails.

## Updating, rerunning and uninstalling / 更新、重跑和卸载

- Extract a newer version into a new directory; do not overwrite an existing trial. Keep your own specs and accepted baseline outside the application directory.
- Package, diff and report output paths must be new. For a repeat demo use `--out review-demo-2`; a refusal to overwrite is intentional. Explicit `prepare-update` replaces only declared fully managed working-tree files and its baseline. Do not delete accepted evidence to make a command succeed.
- Use the same CLI version to replay its evidence packages. Alpha package/parser formats are not a compatibility promise.
- No service or PATH change is installed. To uninstall, remove only the extracted application directory after preserving the output packages you want to retain.

新版本解压到新目录，自己的配置和已接受基线单独保存。重复演示换输出目录；不要为了消除“文件已存在”而删除有用证据。卸载仅需移除解压目录，无后台服务、自动更新器或遥测。

## Build from matching source / 从对应源码构建

The release includes `diffleaf-v0.1.0-alpha.1-source.zip`, containing the exact tracked source identified in `BUILD.json` and the release manifest. Verify it against `SHA256SUMS`, extract it, then from its root:

```sh
go build -trimpath -o diffleaf ./cmd/diffleaf
./diffleaf dataset demo --out source-demo
```

Use `-o diffleaf.exe` and `./diffleaf.exe` on Windows. Building needs Go 1.26 and network access to fetch Go modules on the first build; the offline examples need no network. Only release builds embed the release version and source commit. Preserve `LICENSE` and dependency notices when redistributing.

## Common problems / 常见问题

| Symptom | Next step |
| --- | --- |
| Checksum mismatch | Stop; download the matching ZIP and checksum file again from the same trusted source |
| Output exists / output locked | Choose a fresh output path; inspect interrupted work before removing any lock |
| Unknown command | Run `./diffleaf --help` and use `dataset` before the subcommand |
| Live capture is blocked | First run both offline examples; check `quality.json`, network reachability and upstream structure |
| `verify` succeeds with `quality_valid: false` | The diagnostic package is intact, but its candidate is invalid and must not be accepted |
| Report shows rule/parser changes | Review the configuration migration explicitly; do not label it as an upstream-only change |

A checksum verifies file integrity. It does not authenticate a publisher. Alpha limitations and remaining acceptance are in the [release notes](releases/v0.1.0-alpha.1.md).
