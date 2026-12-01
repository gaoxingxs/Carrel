# 手机访问隧道

在「设置 → 手机 → 地址」选择 Cloudflare Tunnel 或 Microsoft Dev Tunnels。
Carrel 在后台调用本机的官方 CLI，获取 HTTPS 地址后生成配对二维码。
选择和手机访问开关会保存；重开 Carrel 时，已启用的手机访问会重新建立所选隧道。
临时公网地址不保存，每次连接可能变化，需重新扫码进入；已有设备的配对身份保留。
原来的局域网地址与手动填写「隧道」仍可使用。Cloudflare 的账号隧道和 Token 模式
可直接使用固定域名，公网地址与隧道名称会保存。

## 客户端与登录

### Tailscale 固定 HTTPS 地址

Tailscale 使用现有手动“隧道”地址入口。先让电脑和 iPhone 登录自己的 tailnet，并确认允许互访、MagicDNS 和 HTTPS 证书可用。使用完整 `https://节点名.网络名.ts.net`，裸主机名或 Tailscale IP 不等于受信 HTTPS 域名。

在电脑核对已有配置和本地 Carrel 端口后执行；默认端口示例：

```powershell
tailscale serve status
tailscale serve --bg http://127.0.0.1:7391
```

以设置里实际显示的端口为准。首次启用 HTTPS 时按官方 CLI 提示完成授权；Windows 按安装环境在具备所需权限的终端执行。若入口已用于其他服务，先核对映射，不覆盖整个 Serve 配置。Carrel 不自动安装、登录或管理 Tailscale。

把 Serve 提供的完整 HTTPS 根地址填入“设置 → 手机 → 地址 → 隧道”，用该地址生成二维码完成配对。iPhone 随后通过“分享 → 添加到主屏幕”，从图标打开，再点铃铛开启和发送测试通知。新协议、域名或端口属于新浏览器来源，可能需要独立配对和通知授权；原来源私钥不会迁移。

Serve 访问限定在 tailnet 内，无需开启 Funnel 或把页面公开到互联网；节点证书域名会进入公开证书透明度日志。Serve 自动处理证书，不需要给 Carrel 搬运私钥。`--bg` 配置由用户管理，关闭 Carrel 后可能仍保留，但后端已不可访问、Carrel 不再发送新通知。

手机打开页面和点击通知回到会话需要 Tailscale 可达；发送通知需要电脑能够访问浏览器推送服务，iPhone 对应 Apple 的 `https://*.push.apple.com`。Tailscale HTTPS 不能替代这条互联网出口。完整通知状态和验收边界见 [手机通知](phone-notifications.md)。

官方依据：[Tailscale Serve](https://tailscale.com/docs/features/tailscale-serve)、[HTTPS certificates](https://tailscale.com/docs/how-to/set-up-https-certificates)、[Serve examples](https://tailscale.com/docs/reference/examples/serve)。

Windows 安装命令：

```powershell
winget install --id Cloudflare.cloudflared --exact
winget install --id Microsoft.devtunnel --exact
```

macOS 可用 `brew install cloudflared` 和 `brew install --cask devtunnel`。
Linux 按各自官方安装说明安装并加入 PATH。缺少客户端时，设置里提供安装说明和
适用平台的安装命令复制按钮；安装后点「连接」重试。

- Cloudflare 的「临时地址」使用 Quick Tunnel，不需要账号或域名。客户端使用独立的临时空配置，
  避免读取用户已有的 named tunnel ingress；禁用客户端自动更新，metrics 仅监听回环地址。
- Dev Tunnels 必须登录隧道所有者账号。设置里可以选择微软或 GitHub 设备码登录，
  复制登录信息并在浏览器授权，完成后自动连接。也可先在终端运行 `devtunnel user login`。
  凭据由官方 CLI 保管，Carrel 不读取或保存令牌。
- Dev Tunnels 首次浏览可能出现微软的防钓鱼确认页，按页面提示继续。

## Cloudflare 账号与 Token

选择 Cloudflare Tunnel 后，有「临时地址」「账号隧道」「Token」三种模式。

**账号隧道**：点击「登录 Cloudflare」，由官方客户端打开浏览器完成授权。
已有 `~/.cloudflared/cert.pem` 时复用该凭据，不覆盖证书。填写隧道名称或 ID，
以及已托管到 Cloudflare 的 HTTPS 公网域名。新隧道点「创建并绑定」；已有本地管理的
隧道可点「绑定域名」，然后点「连接」。已有隧道也需要本机具备对应的 UUID.json 凭据，
通常由此前的 `cloudflared tunnel create` 生成。控制台管理的隧道应选 Token 模式。

只有点击创建或绑定按钮才会修改 Cloudflare 账号。绑定不强制覆盖已有 DNS 记录。
如果创建成功但绑定失败，错误中会指出隧道已创建，修正后可单独重试「绑定域名」。
登录、创建和绑定不会自动启动隧道，连接前可核对配置。

**Token**：粘贴控制台给出的 Tunnel Token，填写对应公网地址，在 Cloudflare 控制台
把该域名的服务指向界面显示的 `http://127.0.0.1:7391`（使用自定义端口时以界面为准），
然后点「连接」。Token 模式采用 Cloudflare 远端路由配置，本地无法覆盖远端 ingress；
应使用专门服务于 Carrel 的隧道。控制台中其他路由也会由该客户端提供服务。

Token 输入隐藏内容，连接时保存到数据目录 `phone/cloudflare-token`，不进入
`workspace.json`。Windows 使用当前用户 DPAPI 加密；其他系统使用 0600 文件、
0700 目录。下次连接可留空使用已保存 Token，输入新值即可替换；Windows 数据迁到
不同用户或机器后需重新输入。运行时通过子进程环境传入 Token，不放在命令行或
明文临时文件中，诊断输出中的 Token 会被遮盖。账号证书和隧道凭据继续由官方客户端管理。

## 连接和生命周期

临时隧道、本地管理的账号隧道和 Dev Tunnels 转发手机访问的本地 HTTP 端口；
Cloudflare Token 模式遵循控制台配置。Dev Tunnels 对访问端允许匿名进入页面，
设备权限仍由 Carrel 的配对码、Noise IK 和设备密钥控制；Host 和 Origin 显式保留，
继续执行原有域名与 WebSocket 来源检查。密钥和配对码只放在二维码链接的 fragment 中，
不传给客户端进程或隧道服务。隧道供应商终止 HTTPS 并能提供页面内容，仍属于页面交付的信任边界。

临时隧道从客户端输出中识别公网地址；Dev Tunnels 排除带端口的备用 URL 和 inspect 地址。
Cloudflare 账号与 Token 模式使用填写并校验的固定域名，不从诊断中的其他 URL 推断。
收到连接就绪事件后才展示二维码，等待或失败时不会回退成局域网二维码。
切换供应商、回到手动地址、关闭手机访问和退出 Carrel 都会取消旧客户端。
下一客户端在旧进程回收后启动；旧回调不能恢复地址，旧域名从允许列表中撤销。
客户端异常退出会清除二维码并显示可复制的错误，可手动重试。

关闭通过终止进程完成，因此 Dev Tunnels 不保证执行 Ctrl+C 时的云端元数据删除。
新建的临时 Dev Tunnel 使用 `--expiration 1h`，在没有活动一小时后过期；
该期限会随活动延后，并非连接一小时就断开。停止本地客户端后不再提供访问。
连接和断开不删除账号里已有的隧道；Cloudflare 创建与绑定仅由对应按钮触发。

## 资源和验证

未启用管理隧道时没有客户端进程或轮询；启用时最多运行一个客户端。
读管道为事件驱动，日志尾部和未完成行分别限制为 4 KiB；不持续写入日志文件。
启动等待上限 90 秒，登录状态检查 15 秒，授权登录 10 分钟，Cloudflare 创建和绑定 1 分钟。
外部进程和文件操作在后台完成，界面更新投递到主线程。
网络延迟、供应商流量限制与客户端自身内存开销不包含在 Carrel 的 UI 基准内。
Cloudflare Quick Tunnel 没有可用性保证，也不提供固定域名。

自动测试覆盖实际子进程退出、输出解析、启动超时、错误恢复、原生界面切换、
二维码、旧回调与域名撤销，以及账号授权、创建与绑定失败重试、固定域名、Token
加密保存、重开设置后的恢复、命令行和错误输出脱敏。Windows 原生测试使用
`ui.NewTester` 和实际隐藏子进程，账号操作使用临时测试客户端，不触碰真实账号或 DNS。

```powershell
go test -tags=mygo_nowebview ./internal/tunnel ./internal/desktop ./internal/remote
# 可选公网验证：仅暴露临时测试 HTTP 服务，不暴露 Carrel 的终端或用户数据。
$env:CARREL_TEST_PUBLIC_TUNNEL = 'cloudflare' # 或 devtunnel（需预先登录）
go test ./internal/tunnel -run '^TestInstalledTunnelPublicHTTP$' -count=1 -v
```

2026-11-25 账号与 Token 集成验证：`internal/tunnel`、`internal/remote`、
`internal/workspace` 测试，以及桌面的 `TestPhone*` / `TestSettingsSearch*` 专项回归通过；
相关包 `go vet` 与 MyGo Windows 构建通过。默认 800×600 设置弹窗的账号和 Token 布局、
配对区域滚动及按钮操作也通过 `ui.NewTester` 验证。新二进制的 Windows 实机自检确认
原生窗口、真实 PTY 往返、Chat、最小化更新和正常退出，`webview=false`，没有遗留隧道进程。
报告位于 `artifacts/cloudflare-verification-20261125-230554/`；界面截图位于
`artifacts/cloudflare-modes/`。登录、创建和 DNS 绑定使用测试客户端验证，未修改真实账号。
Cloudflare 公网实测未通过：官方客户端预检查报告到边缘节点的 TCP/UDP 7844 不可达，
启动超时后客户端被回收。Dev Tunnels 已核对官方 CLI 参数和未登录状态，因本机没有
登录账号，尚未完成其公网 HTTP / WebSocket 验证。
通配符 `go test ./...` / `go vet ./...` 还会扫描已有的 `artifacts/codex-chat-audit`，
该目录混放多个包的测试文件；正式源码检查可用 `. ./internal/... ./tools/...` 排除它。
本次全量运行中，隧道、远程访问和其余源码包测试通过；desktop 套件出现终端中断与
Git 历史用例的后台等待超时，随后达到整包 10 分钟时限，不能视为全量回归通过。
提交前将本次变更导出为独立源码快照，隧道、远程访问、工作区、中文覆盖和
手机设置专项回归均通过；该验证不包含同工作树其他功能的未提交改动。

参考资料（2026-11-25 核对）：[Cloudflare Quick Tunnels](https://developers.cloudflare.com/tunnel/get-started/quick-tunnels)、
[Cloudflare 下载](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/downloads/)、
[Cloudflare 账号隧道](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/local-management/create-local-tunnel/)、
[Cloudflare Token](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/configure-tunnels/remote-tunnel-permissions/)、
[Dev Tunnels CLI](https://learn.microsoft.com/azure/developer/dev-tunnels/cli-commands)、
[Dev Tunnels 安全说明](https://learn.microsoft.com/azure/developer/dev-tunnels/security)、
[Dev Tunnels 过期规则](https://learn.microsoft.com/azure/developer/dev-tunnels/faq)。
本机命令行参数核对版本：cloudflared 2026.11.2、devtunnel 1.0.2115。
