# 自建低延迟 WSS 中继（Custom Relay）

当你在国内网络使用手机访问 Carrel、且 Tailscale（海外 DERP）或 Cloudflare Tunnel 延迟偏高时，可以在自己的国内轻量云 / VPS 上部署一个极简纯 Go 中继服务 `carrel-relay`。

## 特点

- **端到端加密零信任**：手机与 Carrel 桌面之间仍使用原有的 Noise IK 端到端加密协议，`carrel-relay` 只按二进制帧盲转发密文，不解密、不存储会话内容。
- **零外部依赖、零 CGO**：单二进制文件，内存占用极低，流量仅传输增量文本与终端流。
- **免装手机 VPN**：手机浏览器 / PWA 直接访问你的 HTTPS 域名即可配对连接。

## 1. 编译中继服务端

在本地或服务器上执行（交叉编译 Linux amd64 示例）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o carrel-relay ./cmd/carrel-relay
```

将生成的 `carrel-relay` 上传到服务器（例如 `/usr/local/bin/carrel-relay`）。

## 2. 启动服务

设置一个强随机密钥（至少 8 位，建议 32 位）：

```bash
export CARREL_RELAY_TOKEN="replace-with-a-strong-random-token"
export CARREL_RELAY_LISTEN="127.0.0.1:8080"
carrel-relay
```

可用参数与环境变量：

| 参数 | 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-listen` | `CARREL_RELAY_LISTEN` | `:8080` | 监听地址 |
| `-token` | `CARREL_RELAY_TOKEN` | （必填） | 与桌面端共享的 Bearer 密钥 |
| `-cert` | `CARREL_RELAY_CERT` | 空 | 可选，直接启用 TLS 时的证书路径 |
| `-key` | `CARREL_RELAY_KEY` | 空 | 可选，直接启用 TLS 时的私钥路径 |

健康检查接口：`GET /_relay/health`，返回 `{"ok":true,"connected":true}`。

## 3. 配置 HTTPS 反向代理（推荐 Caddy）

```caddyfile
relay.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Caddy 会自动签发 HTTPS 证书并原生支持 WebSocket 转发。

## 4. 在 Carrel 桌面端接入

1. 打开 Carrel **设置 → 手机访问**，开启手机访问。
2. 在地址下拉框中选择 **自定义中继（Custom Relay）**。
3. 填入：
   - **中继地址**：`https://relay.example.com`
   - **中继密钥**：与 `CARREL_RELAY_TOKEN` 一致的密钥（会使用系统安全存储加密保存，不写入 `workspace.json`）
4. 点击 **连接（Connect）**，连接成功后用手机扫码或打开配对链接即可低延迟访问。
