# 架构说明

## 目标形态

mhy-signin 是一个单进程 Go Web 服务：

```text
mhy-signin 二进制
static/                 外部原生 HTML/CSS/JS，不嵌入二进制
data/mhy.db             SQLite 数据库（部署时路径可配置）
.env / 环境变量          密钥、bootstrap 管理员、监听地址等
systemd unit             进程管理
nginx                    HTTPS 反向代理
```

构建目标：`linux/amd64`、`CGO_ENABLED=0`、静态编译。部署服务器不需要 Python、Node、Docker 或其他语言运行时。

## 建议模块边界

下面是目标模块划分，具体包名可以在实现时微调，但边界不应倒退为“所有逻辑塞进 main”。

```text
cmd/mhy-signin/          进程入口、配置加载、生命周期组装
internal/config/         环境变量与 .env 读取、生产配置校验
internal/httpapi/        路由、JSON API、静态文件、错误语义
internal/auth/           session cookie、CSRF、admin/user 角色
internal/store/          SQLite 连接、migration、repository
internal/crypto/         Fernet 兼容实现、PBKDF2、脱敏/掩码
internal/accounts/       账号模型、展示名唯一性、凭据写入语义
internal/qrlogin/        App-BBS 扫码、V2 exchange、cookie 补齐
internal/importer/       legacy YAML 解析、批量导入、覆盖保护
internal/signin/         米游社社区签到 + 国服游戏签到 runtime
internal/runner/         串行执行队列、run_records、凭据回写
internal/scheduler/      每日调度、重试编排、邮件节拍
internal/notify/         SMTP、用户/管理员通知、持久化邮件队列
```

## 数据流

### 凭据写入

```text
UI/API plaintext input
  -> 服务端校验
  -> crypto 立即加密为 enc:v1:<fernet-token>
  -> SQLite 只保存密文或字段存在状态
  -> API response 只返回 has_* / masked 状态，不回显秘密值
```

编辑已有账号时保持 Python 版语义：凭据修改必须显式确认；留空字段不修改。

### 扫码绑定

```text
创建扫码会话（仅 app_bbs）
  -> passport createQRLogin
  -> 前端展示二维码
  -> 轮询 queryQRLoginStatus
  -> confirmed 后提取 set-cookie/tokens
  -> SToken V2 exchange 补齐 ltoken/cookie_token
  -> cookie alias 同步与固定顺序格式化
  -> 秘密字段加密入库
  -> 创建/绑定账号并写审计
```

### 手动签到执行

```text
手动触发 API
  -> runner 单 worker 串行队列
  -> 读取账号并解密到内存
  -> 构造 per-account execution context（结构体显式传递，不写 YAML）
  -> 执行米游社社区签到 + 国服游戏签到
  -> 捕获刷新的凭据状态并重新加密入库
  -> 写 run_records / accounts.last_status
  -> 事件进入持久化通知队列
```

Go 版不需要 Python 版的子进程 stdin/stdout 桥，也不需要一次性 Fernet key 回传桥；但“哪些字段允许回写、哪些破坏性占位符禁止覆盖”的语义必须保留。

### 自动调度与通知

```text
scheduler 后台循环
  -> 04:30-06:00（半开区间）规划 90 个分钟格
  -> 按日期/波次/账号 ID 确定性伪随机分配，秒级微扰 20-39 秒
  -> 到点进入 runner 串行队列
  -> credential_expired/captcha 不自动重试
  -> failure/partial 在 06:30-08:30（半开区间）重试一次
  -> 通知写入 notification_events 持久化队列
  -> 08:45 后每分钟最多投递一封
```

## 第一版 runtime 范围

第一版只实现：

1. 米游社社区签到；
2. 国服游戏签到。

以下 runtime 模块延期：国际服游戏、云游戏、网页活动。相关配置可能因账号导入而存在，但不得被误认为已执行能力；API/UI 对延期模块的具体提示语义在 API/data contract 审核门确定。

## SQLite 兼容策略

目标不是复制 Python 实现，而是保持数据语义兼容：

- 表名、关键列、`enc:v1:` 信封、PBKDF2 哈希格式保持兼容；
- 现有 Python 版 `mhy.db` 在备份后应能被 Go 版读取；
- migration 必须可重复执行、可回滚到有备份的状态；
- 任何 schema 差异必须写入 migration 设计和测试。

## API 兼容策略

采用**语义兼容**而非 FastAPI 实现级兼容：

- 路由、方法、JSON 字段、权限、状态码和前端依赖的行为保持一致；
- 不承诺 Pydantic/FastAPI 错误 body 的逐字段一致；
- 前端依赖的错误提示和校验行为必须通过 API 测试锁定。

## 依赖策略

部署产物无运行时依赖，但开发时允许少量静态编译进二进制的 Go module：

- `modernc.org/sqlite`：纯 Go SQLite，避免 CGO；
- `skip2/go-qrcode`：二维码 PNG；
- `golang.org/x/crypto`：PBKDF2 等；
- YAML parser：仅因为用户已批准完整 Web YAML 导入而需要，实施时选择稳定版本。

其余优先使用 Go 标准库。

## 并发约束

- 第一版签到执行默认串行。
- Web API 可以并发接收请求，但实际签到进入单 worker 队列。
- 自动调度只负责到点入队、重试编排和邮件节拍，不并行执行签到。
- 是否允许并发签到是后续单独安全和风控评审事项。

## 安全边界

安全资产和处理规则以 [SECURITY.md](../SECURITY.md) 为准。架构上最重要的边界是：

1. 明文秘密只在内存中短时存在；
2. 服务端不写临时明文 YAML；
3. 日志、运行记录、审计、API 响应和邮件都必须脱敏；
4. 数据库和密钥分开备份。
