# GitHub Release

`.github/workflows/release.yml` 发布 Windows amd64 安装包、便携 ZIP 和 `SHA256SUMS.txt`。macOS 继续由 CI 检查，本工作流不生成 macOS 发布包。

## 触发

先更新 `mygo.json` 的版本与 `CHANGELOG.md`，运行 `go run ./tools/icon -syso` 更新 Windows 版本资源，并提交这些文件。工作流要求标签去掉 `v` 后与 `mygo.json` 完全一致；现有图标资源测试和打包时的 EXE 版本检查会拦截遗漏的 `.syso` 更新。

推送 `vMAJOR.MINOR.PATCH` 标签会自动构建并发布，例如 `v0.3.0`。预发布使用 `v0.3.0-alpha.1`、`v0.3.0-beta.1` 或 `v0.3.0-rc.1`，对应 GitHub 的 prerelease。标签必须指向包含工作流及打包脚本的提交。

也可在 Actions → Release → Run workflow 输入已经存在的标签。手动运行默认保留草稿；取消 `draft` 后会在上传完成后发布。输入的是标签，构建代码取自该标签，而非操作界面选择的分支。首次使用手动入口前，工作流需已合入默认分支。

## 构建与发布

Windows 作业校验版本、执行 gofmt / vet、运行一次 MyGo 正式构建，并用 `7z t` 检查安装包完整性。随后用随包的 `ghostty-vt.dll` 执行完整 Go 测试及手机通知脚本测试。MyGo 负责准备终端库与 NSIS；保持 `mygo_nowebview`、`CGO_ENABLED=0` 及 MyGo 的正式构建标签。

`scripts/package-release.ps1` 根据 MyGo 的 `.mygo-files` 清单打包运行资源与许可证。ZIP 不包含安装器或构建清单，每个压缩条目的 SHA-256 都与源文件核对。构建产物为：

- `carrel-setup-<版本>-amd64.exe`
- `Carrel-<版本>-windows-amd64.zip`
- `SHA256SUMS.txt`

发布作业只有在构建与验证成功后才运行。它重新校验附件 SHA-256 和远程标签对应的提交，先建立草稿、上传全部附件，再发布。失败后可重跑以补齐草稿；已发布 Release 会拒绝覆盖。发布说明由 GitHub 根据提交与 PR 自动生成，维护者可在手动草稿中补充说明。

构建作业只有仓库读取权限；发布作业使用内置 `GITHUB_TOKEN` 的 `contents: write`，无需额外 PAT。仓库或组织的策略仍需允许该工作流写入 Releases。相同标签串行运行，发布中途不会因另一次运行自动取消。

## 资源开销与验收

工作流只在推送版本标签或手动运行时启动，Windows 主程序和安装包只构建一次。Go 缓存复用依赖与编译结果，已压缩附件上传时使用 `compression-level: 0`，Actions 产物保留 7 天。构建作业上限 45 分钟，发布作业上限 10 分钟。本变更不增加 Carrel 的运行时依赖、扫描或常驻进程。

每次发布记录主程序、安装包与 ZIP 大小，并运行现有的 1000 会话 UI 重绘和稳定状态变更列表基准，各采样三次，报告耗时及分配量。结果放在 Actions Summary 和 diagnostics artifact。验收要求这些检查完成、附件完整且可校验；云端 runner 的耗时只作记录，不用不同机器的绝对耗时判定回退。功能涉及性能时，应在同机做前后对比，并将结果写入对应版本的验收文档。

工作流不替代 Windows 实机窗口、PTY、退出及安装流程验收；发布前继续按 `scripts/verify.ps1` 和 `scripts/verify-installer.ps1` 检查。真实 iPhone 推送仍按 `docs/phone-notifications.md` 的未完成项目验收。

本地只验证打包时，可在 MyGo 构建后运行 `pwsh -NoProfile -File scripts/package-release.ps1 -OutputDir artifacts/release-package-check`。输出目录必须尚不存在；脚本不清空已有产物。

发布步骤参考 [GitHub CLI release create](https://cli.github.com/manual/gh_release_create)、[release edit](https://cli.github.com/manual/gh_release_edit)；附件传输使用官方 [upload-artifact](https://github.com/actions/upload-artifact) 与 [download-artifact](https://github.com/actions/download-artifact)。

## 工作流本地验证（2026-12-01）

`actionlint v1.7.12` 和所有内嵌 PowerShell 语法检查通过；标签格式、版本不一致和已有输出目录保护均通过。使用 mock `gh` 执行实际发布脚本，覆盖新发布、保留草稿、补齐草稿、拒绝覆盖已发布版本、上传失败、上传前后标签移动、校验失败和预发布九种路径，未调用 GitHub 发布接口。

MyGo 0.10.0 正式构建、图标版本资源测试、打包脚本、安装器与 ZIP 的 `7z t`、真实附件的 `sha256sum --check --strict` 均通过。主程序 29,099,008 字节，安装包 10,012,161 字节，ZIP 13,144,382 字节。便携目录内程序使用隔离数据运行原生 smoke：窗口、PTY 往返、Chat 切换、退出通过，`webview=false`；PTY 就绪 2418 ms，结束后窗口已关闭。

两项基准各三次通过：稳定变更列表 9.619–10.84 ns/op，0 分配；1000 会话 UI 重绘 0.446–0.615 ms/op、181 分配。这些是同次本地样本，期间有构建活动，不作为性能改善或回退结论。证据位于忽略目录 `artifacts/release-workflow-validation/`。本轮未重跑全套 Go 测试、安装／卸载流程，也未实际触发 GitHub Actions；首次云端运行仍需确认 runner 与仓库发布权限。
