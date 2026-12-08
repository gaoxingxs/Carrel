# GitHub Release

`.github/workflows/release.yml` 将以下五个目标的产物放入同一个 Release，并生成覆盖所有附件的 `SHA256SUMS.txt`。

| 系统 | 架构 | 下载包 | 原生构建 runner |
| --- | --- | --- | --- |
| Windows | amd64 | 安装 EXE、便携 ZIP | windows-latest |
| Linux | amd64 | tar.gz、DEB、RPM | ubuntu-24.04 |
| Linux | arm64 | tar.gz、DEB、RPM | ubuntu-24.04-arm |
| macOS | Intel amd64 | DMG | macos-15-intel |
| macOS | Apple Silicon arm64 | DMG | macos-15 |

Linux 包依赖 GTK 4.14 或更新版本，`mygo.json` 的 `linux.webview: false` 排除 WebKitGTK；tar.gz 完整解压后运行 `carrel`，并保留同目录终端库。macOS 最低版本为 13.0，从 DMG 将 `Carrel.app` 拖入 Applications。当前使用 MyGo 默认的 ad-hoc 签名，未配置 Developer ID 或 Apple 公证，下载后可能需要在系统“隐私与安全性”中确认打开；工作流的签名检查不等于 Apple 公证。

## 触发

先更新并提交 `mygo.json` 的版本与 `CHANGELOG.md`。Windows 构建前运行 `go run ./tools/icon -syso` 生成版本资源；`.syso` 自 0.8.0 起由构建生成，不提交到仓库。工作流要求标签去掉 `v` 后与 `mygo.json` 完全一致；图标资源测试和打包时的 EXE 版本检查会校验生成的资源。

推送 `vMAJOR.MINOR.PATCH` 标签会自动构建并发布，例如 `v0.3.0`。预发布使用 `v0.3.0-alpha.1`、`v0.3.0-beta.1` 或 `v0.3.0-rc.1`，对应 GitHub 的 prerelease。标签必须指向包含工作流及打包脚本的提交。

也可在 Actions → Release → Run workflow 输入已经存在的标签。手动运行默认保留草稿；取消 `draft` 后会在上传完成后发布。输入的是标签，构建代码取自该标签，而非操作界面选择的分支。首次使用手动入口前，工作流需已合入默认分支。

## 构建与发布

准备作业校验标签与配置版本，并解析为固定提交 SHA。五个构建作业都检出该 SHA，分别执行 gofmt / vet、一次 MyGo 正式构建、按包顺序执行的完整 Go 测试、手机通知脚本测试和 UI 基准。测试使用各平台随包的 `ghostty-vt` 动态库；Linux 在 Xvfb 中测试，macOS 在相同架构的 runner 中测试。MyGo 负责准备终端库、Windows NSIS 和 macOS DMG；保持 `mygo_nowebview`、`CGO_ENABLED=0` 及 MyGo 的正式构建标签。

Windows 的 `scripts/package-release.ps1` 根据 MyGo 的 `.mygo-files` 清单打包运行资源与许可证。ZIP 不包含安装器或构建清单，每个压缩条目的 SHA-256 都与源文件核对；安装器通过 `7z t` 检查。

Linux 校验 DEB / RPM 版本、架构、清单和依赖，确保没有 WebKitGTK；`scripts/release-assets.py` 校验 tar.gz 的主程序执行权限、必需资源、ELF 架构和所有文件的 SHA-256。macOS 校验 bundle 版本、主程序和终端库架构、应用签名及 DMG 完整性。Linux / macOS 直接复用 MyGo 的压缩产物，不重复打包。

附件命名如下，其中 `<架构>` 为 amd64 或 arm64，RPM 架构为 x86_64 或 aarch64。预发布 DEB / RPM 的版本以 `~` 代替 `-`，遵循包管理器的版本排序。

- `carrel-setup-<版本>-amd64.exe`
- `Carrel-<版本>-windows-amd64.zip`
- `carrel-<版本>-linux-<架构>.tar.gz`
- `carrel_<包版本>_<架构>.deb`
- `carrel-<包版本>-1.<RPM架构>.rpm`
- `carrel-<版本>-<架构>.dmg`
- `SHA256SUMS.txt`

发布作业只有在五个构建全部成功后才运行。每个平台的 artifact 和校验文件先保存在独立目录，由 `scripts/release-assets.py collect` 核对完整的十五个包及各自 SHA-256，然后生成统一校验文件。缺少任一平台、附件损坏或多出意外文件都会停止发布；不会因同名 `SHA256SUMS.txt` 被覆盖而漏校验。

发布前后还会核对远程标签对应的提交，先建立草稿、上传全部附件，再发布。失败后可重跑以补齐草稿；已发布 Release 会拒绝覆盖。

## 中英文变更说明

准备作业在构建前生成说明，固定为 `## 中文` 在上、`## English` 在下，两段具有相同的变更条目、提交链接与完整比较链接。基线来自 GitHub 实际已发布的 Release：按发布时间选取当前提交祖先中的最近版本，排除草稿和本次标签，包含已发布的预发布版本；重生成已发布版本时排除比本次发布时间更晚的记录。未发布的 Git 标签不作为基线。首次发布包含所有主线提交。

`scripts/release-notes.py` 读取 `上一版本..本次固定SHA` 的 first-parent 提交。普通提交和 squash 提交各有一条说明；合并提交由其双语条目概括分支变化，不重复列出分支内部提交。后续每个提交用以下尾注提供正文，英文必须是真实译文：

```text
feat: describe the change

Release-Note-zh: 这里说明本次提交带来的变化。
Release-Note-en: Describe the change introduced by this commit.
```

已有历史或无法改写的提交，在 `docs/release-notes/commits.json` 中以完整 SHA 补充 `zh`、`en`。缺少任一语言或英文正文仍为中文时，准备作业失败，避免产生内容不完整的发布说明。现有 `v0.2.0` 之后的历史已补齐双语条目。

说明作为独立 artifact 在准备和发布作业间传递；五个平台构建期间不重新计算范围。草稿新建、失败后重试及最终发布都使用同一份文件，通过 `gh release create/edit --notes-file` 写入。重跑会更新草稿正文，手工编辑草稿应在工作流完成之后进行。

本地预览（只生成文件，不创建标签或 Release）：

```powershell
git fetch origin --tags
python -B scripts/release-notes.py --repo gaoxingxs/Carrel --tag v0.3.0 --commit HEAD --output artifacts/release-notes-preview.md
```

构建作业只有仓库读取权限；发布作业使用内置 `GITHUB_TOKEN` 的 `contents: write`，无需额外 PAT。仓库或组织的策略仍需允许该工作流写入 Releases。相同标签串行运行，发布中途不会因另一次运行自动取消。

## 资源开销与验收

工作流只在推送版本标签或手动运行时启动，各目标主程序和安装包只构建一次，最多同时运行三个构建作业。双语说明在准备作业中只生成一次，增加一次完整 Git 历史获取、分页查询已发布版本和本地 Git 日志读取；不调用模型或翻译服务，不新增 API 密钥。验收要求范围正确、中英文条目一一对应，缺失译文在昂贵的矩阵构建之前失败。

五个原生目标会增加 CI 总计算时间，Go 缓存按系统和架构复用依赖与编译结果；已压缩附件上传时使用 `compression-level: 0`，Actions 产物保留 7 天。每个构建作业上限 45 分钟，发布作业上限 10 分钟。本变更不增加 Carrel 的扫描或常驻进程；Linux 运行依赖是 GTK 4.14 和随包终端库，不引入 WebKitGTK。

每个目标记录发布包大小，并运行现有的 1000 会话保留式 UI 帧和稳定状态变更列表基准，各采样三次，报告耗时及分配量。结果放在 Actions Summary 和各目标独立的 diagnostics artifact。验收要求这些检查完成、十五个发布包完整且可校验；云端 runner 的耗时只作记录，不用不同系统、架构或机器的绝对耗时判定回退。功能涉及性能时，应在同机做前后对比，并将结果写入对应版本的验收文档。

工作流不替代各平台实机窗口、PTY、退出及安装流程验收；Windows 发布前继续按 `scripts/verify.ps1` 和 `scripts/verify-installer.ps1` 检查。真实 iPhone 推送仍按 `docs/phone-notifications.md` 的未完成项目验收。

日常 CI 也在 Ubuntu 22.04 amd64 上运行原生终端和 UI 测试，提前发现 Linux 字体、进程和路径差异；因此每次推送增加一个 Linux 作业，使用已有 Go 缓存。Release 仍负责五个目标的完整打包和性能记录。Agent 卡片使用明确的预览行高，保持两行区域和页脚位置稳定，不增加绘制节点或后台任务。

本地只验证打包时，可在 MyGo 构建后运行 `pwsh -NoProfile -File scripts/package-release.ps1 -OutputDir artifacts/release-package-check`。输出目录必须尚不存在；脚本不清空已有产物。

发布步骤参考 [GitHub CLI release create](https://cli.github.com/manual/gh_release_create)、[release edit](https://cli.github.com/manual/gh_release_edit)；附件传输使用官方 [upload-artifact](https://github.com/actions/upload-artifact) 与 [download-artifact](https://github.com/actions/download-artifact)。

runner 的系统和架构按 [GitHub 托管 runner 列表](https://docs.github.com/en/actions/reference/runners/github-hosted-runners) 选择。当前打包能力与 Linux 原生依赖配置依据 [MyGo v1.0.0-beta.6 打包代码](https://github.com/egoist/mygo/blob/v1.0.0-beta.6/cmd/mygo/deb.go)；GTK 4.14 最低版本也由原生后端在启动时检查。升级评估及 Windows 性能样本见 [MyGo 1.0 迁移记录](mygo-v1-migration.md)。

## Windows 首版验证（2026-12-01）

`actionlint v1.7.12` 和所有内嵌 PowerShell 语法检查通过；标签格式、版本不一致和已有输出目录保护均通过。使用 mock `gh` 执行实际发布脚本，覆盖新发布、保留草稿、补齐草稿、拒绝覆盖已发布版本、上传失败、上传前后标签移动、校验失败和预发布九种路径，未调用 GitHub 发布接口。

MyGo 0.10.0 正式构建、图标版本资源测试、打包脚本、安装器与 ZIP 的 `7z t`、真实附件的 `sha256sum --check --strict` 均通过。主程序 29,099,008 字节，安装包 10,012,161 字节，ZIP 13,144,382 字节。便携目录内程序使用隔离数据运行原生 smoke：窗口、PTY 往返、Chat 切换、退出通过，`webview=false`；PTY 就绪 2418 ms，结束后窗口已关闭。

两项基准各三次通过：稳定变更列表 9.619–10.84 ns/op，0 分配；1000 会话 UI 重绘 0.446–0.615 ms/op、181 分配。这些是同次本地样本，期间有构建活动，不作为性能改善或回退结论。证据位于忽略目录 `artifacts/release-workflow-validation/`。本轮未重跑全套 Go 测试、安装／卸载流程，也未实际触发 GitHub Actions；首次云端运行仍需确认 runner 与仓库发布权限。

## 跨平台扩展验证（2026-12-01）

`actionlint v1.7.12`、工作流 Bash / PowerShell 语法检查、`go test ./tools/icon -count=1` 和 `python -B -m unittest discover -s scripts -p test_release_assets.py -v` 通过。附件测试覆盖五个目标合并、稳定版与预发布文件名、缺包、损坏、重复校验项、路径越界、Linux ELF 架构和执行权限；模拟发布脚本的九种成功／失败路径再次通过，没有调用发布接口。

在 Windows 使用 MyGo 0.10.0 执行 `go tool mygo build -platform linux/amd64,linux/arm64,darwin/amd64,darwin/arm64 -skip-dmg`，四个目标交叉构建成功。检查了两个 Linux DEB 的版本、架构、GTK 依赖及程序／终端库内容摘要；WSL 中的 `rpm` 确认两个 RPM 摘要、版本、架构及依赖正确。两个 macOS bundle 的版本、最低系统版本及主程序／终端库 Mach-O 架构正确。

Windows 交叉生成的 Linux tar.gz 和 DEB 不保留程序执行权限，这些本地产物不能用于正式发布；工作流使用原生 Linux runner，并检查 tar.gz 和 DEB 中的执行权限。macOS DMG、签名验证、Linux / macOS 原生测试及五目标完整云端流水线仍待首次 Actions 执行；交叉编译与模拟检查不能替代它们。证据保存在忽略目录 `artifacts/multiplatform-release-validation/`。

## 双语说明验证（2026-12-01）

九项发布工具测试及 actionlint 检查通过。说明测试覆盖发布时间与提交祖先筛选、草稿排除、预发布基线、当前与未来发布排除、首次发布、空范围、合并提交去重、中英文顺序和缺失译文拒绝。读取真实 GitHub Release 列表，以唯一已发布的 `v0.2.0` 为基线生成了本地主线预览；未创建版本标签或 Release。使用 mock `gh` 复核新草稿、草稿重试、发布和失败路径，确认发布正文来自双语文件。证据保存在忽略目录 `artifacts/bilingual-release-validation/`。
