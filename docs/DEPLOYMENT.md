# 部署说明（目标契约）

本文件描述已批准的目标部署形态和升级/回滚契约；它不是部署状态证据。当前是否处于线上试运行、验证快照和未完成风险以 [PROJECT_STATUS](PROJECT_STATUS.md) 为准。

## 目标形态

- OS/arch：Linux/amd64
- 进程：单个静态 Go 二进制 `mhy-signin`
- 前端：同目录外部 `static/`
- 数据库：SQLite，默认 `./data/mhy.db`
- 进程管理：systemd
- 对外入口：nginx HTTPS 反向代理

## 构建

目标交叉编译命令：

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin
```

CI 已验证该命令。release 流程的实际打包产物为 `mhy-signin-vX.Y.Z-linux-amd64.tar.gz`，并随包生成/上传 `SHA256SUMS.txt`；安装后可用 `sha256sum -c SHA256SUMS.txt` 复核。

## 目录布局建议

```text
/opt/mhy-signin/
  mhy-signin
  static/
  data/
  .env
```

`.env` 权限建议为 `0600`，`data/` 只允许服务运行用户访问。数据库和密钥必须分开备份。

## 环境变量

以 `.env.example` 为权威模板。生产最低要求：

- `MHY_ENV=production`
- `MHY_SECRET_KEY=<Fernet key>`
- `MHY_ADMIN_USERNAME=<初始管理员>`
- `MHY_ADMIN_PASSWORD=<强初始密码>`
- `MHY_DATABASE_PATH=./data/mhy.db`
- `MHY_WEB_HOST=127.0.0.1`
- `MHY_WEB_PORT=8000`

插件运行资源上限可选配置为 `MHY_PLUGIN_MAX_MESSAGE_BYTES`、`MHY_PLUGIN_STDOUT_BYTES`、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`、`MHY_PLUGIN_MAX_LOG_BYTES`、`MHY_PLUGIN_RUN_SECONDS_CAP`。前三者与日志上限单位是字节，默认分别为 4 MiB、4 MiB、1 MiB、64 KiB；capability 调用默认且硬上限 200 次，只能下调，执行上限默认 600 秒且不得超过 900 秒。宿主启动要求 `max_message_bytes >= 2 * max_http_response_bytes + 256 KiB`，不满足会拒绝启动。部署者上调上游响应边界时必须同步检查该不等式，详见 [PLUGIN_CONTRACT](PLUGIN_CONTRACT.md)。

## systemd 示例（待实现后验证）

```ini
[Unit]
Description=mhy-signin
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/mhy-signin
EnvironmentFile=/opt/mhy-signin/.env
ExecStart=/opt/mhy-signin/mhy-signin
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
```

## nginx 示例（待实现后验证）

```nginx
server {
    listen 443 ssl;
    server_name example.invalid;

    location / {
        proxy_pass http://127.0.0.1:8000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

真实证书、域名、访问控制和 TLS 配置按服务器实际环境补充；不要把真实域名、证书私钥或访问凭据提交进仓库。

## 备份与回滚

升级前至少备份：

1. `data/mhy.db`；
2. `.env` 中的密钥材料（按秘密单独保存，不与数据库同权限备份）；
3. 上一版本二进制、`static/` 与 `plus/` 插件目录。

回滚时必须同时回滚二进制和数据库备份，避免 schema 版本不匹配。任何自动 migration 必须先验证备份可恢复。

## 切换验收

生产替换 Python 服务前必须完成：

- 真实账号扫码/手动签到验证；
- 至少一个真实自动调度窗口观察；
- SMTP 事件邮件真实投递验证；
- nginx HTTPS 下 session cookie 验证；
- 备份与回滚演练。

## 插件目录部署契约（D-0025/D-0026，2026-12-10）

新增 `plus/` 版本化插件目录：`<kind>/<plugin-id>/<semver>/` 每版本一个目录，包不可变、多版本并存用于回滚；目录对服务运行用户只读；artifact 经 CI 构建 + 校验和核对 + 管理员受信拷贝部署，禁止 Web 上传/自动更新。`plus/` 纳入备份与回滚范围。

插件安装包有两种受信来源：

1. `<plugin-id>-<version>-linux-amd64.tar.gz` 插件独立 release：解包后把其中的 `plus/` 合并到部署目录；
2. `mhy-signin-vX.Y.Z-linux-amd64-full.tar.gz` full 包：解包后同时包含宿主与当前全部 reference 插件，适用于首次部署或明确指定的整体基线升级。

普通宿主-only 包不包含 `plus/`；升级宿主-only 包时不得误删既有 `plus/`。无论使用哪种包，新插件放入后都不会自动生效，管理员必须在 WebUI 重新扫描、预检并显式选择/canary；旧版本目录应保留用于回滚。细节以 [PLUGIN_PLAN](PLUGIN_PLAN.md) 横切设计和 [RELEASE](RELEASE.md) 为准。

插件契约 v2 传输纠错后（D-0028），当前宿主会明确拒绝执行 v1 artifact。升级包含该修复的宿主时，必须同时部署对应 v2 插件包，并在 WebUI 扫描后把账号 canary/全局选择切换到 v2 版本；仍钉在 v1 版本的选择会 fail closed，不会静默回退 builtin。
