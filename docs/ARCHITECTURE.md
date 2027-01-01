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
internal/mhyproto/       米哈游协议 primitives 与编译进宿主的协议 profile
internal/importer/       legacy YAML 解析、批量导入、覆盖保护
internal/signin/         米游社社区签到 + 国服游戏签到 runtime
internal/netproxy/       代理端点校验、按作用域构造 HTTP client、失败策略与代理凭据脱敏材料
internal/runner/         串行执行队列、run_records、凭据回写
internal/scheduler/      每日调度、重试编排、邮件节拍
internal/notify/         SMTP、用户/管理员通知、持久化邮件队列
internal/guidance/       异常分类、重试场景与操作指引权威对照表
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

### Web 登录用户生命周期

```text
管理员创建/停用/改角色/重置密码
  -> web_users 保存用户名、密码哈希、角色、enabled、审计时间
管理员归档删除
  -> 写入 archived_at
  -> username 改为 <原用户名>#archived-<用户 id>-<唯一时间后缀>
  -> 原用户名释放，可再次创建同名新用户
  -> session 按用户 id 校验，旧 session 不会继承新同名用户身份
```

归档是软删除审计语义：归档行保留在 SQLite，不能登录，不能通过 WebUI 修改或恢复；WebUI 不提供物理删除，物理删除只能由 DBA 直接操作数据库。

### 扫码绑定

```text
创建扫码会话（仅 app_bbs）
  -> passport createQRLogin
  -> 前端展示二维码
  -> 轮询 queryQRLoginStatus（服务端对同一扫码会话做幂等占位防护）
  -> confirmed 后提取 set-cookie/tokens
  -> SToken V2 exchange 补齐 ltoken/cookie_token
  -> cookie alias 同步与固定顺序格式化
  -> 秘密字段加密入库
  -> 新建账号落 enabled=false 凭据占位；同名覆盖/重新授权只写凭据并保留配置
  -> created=true 时前端 PATCH 启用/配置，服务端 PATCH 做权威容量与配置校验
  -> 写审计
```

### 手动签到执行

```text
手动触发 API
  -> runner 单 worker 串行队列
  -> 读取账号并解密到内存
  -> 构造 per-account execution context（结构体显式传递，不写 YAML）
  -> runner 按账号代理绑定构建 network plan（session_prep/bbs/game.cn 三个网络作用域）
  -> runner 先按 session_prep 网络作用域执行会话准备（CompleteCookies 补齐/刷新），再进入模块执行
  -> builtin bbs/game.cn 模块或插件 capability 使用各自模块网络作用域的 HTTP client 串行执行；task_config 只传模块子树，协议材料来自 mhyproto.Profile
  -> 捕获刷新的凭据状态并重新加密入库
  -> 写 run_records / accounts.last_status（summary_json 含 impl=builtin、task_results 任务级结果与 task_issue_keys 分类元数据）
  -> summary/message/用户安全明细在持久化或通知前统一脱敏；异常分类使用脱敏前文本
  -> 事件进入持久化通知队列
```

Go 版不需要 Python 版的子进程 stdin/stdout 桥，也不需要一次性 Fernet key 回传桥；但“哪些字段允许回写、哪些破坏性占位符禁止覆盖”的语义必须保留。

### 自动调度与通知

```text
scheduler 后台循环
  -> legacy 默认：04:30-06:00（半开区间）规划 90 个分钟格
  -> legacy 按日期/波次/账号 ID 确定性伪随机分配，秒级微扰 20-39 秒
  -> 实验开启：同出口组首节点 04:15-04:30，后续节点按 60-90 分钟加 20-39 秒正微扰
  -> 已开始日期冻结；04:15 cutoff 后新进入实验范围账号回退 legacy 并标 censored
  -> 到点原子抢占后进入 runner 串行队列
  -> credential_expired/captcha 不自动重试
  -> failure/partial 在 06:30-08:30（半开区间）重试一次
  -> 通知写入 notification_events 持久化队列
  -> 08:45 后每分钟最多投递一封
```


### 验证码人机协作恢复（CR-0003）

BBS 社区签到硬 `1034` 的两阶段非阻塞恢复链路：

```text
签到执行 1034
  -> runner 创建 captcha 通知事件 + captcha_recoveries 记录（issued，无密钥材料）
  -> 邮件实际发送时生成一次性 bootstrap 明文密钥，只落哈希，24h 有效期
  -> 用户打开 /recover/<id>#k=<key>：GET 只渲染中继页，无副作用
  -> 用户点击确认，前端 POST 兑换 -> 密钥作废，签发 2 小时窄权限恢复会话 cookie
  -> 用户在专属页点击开始 -> StartRecovery(phase=1) 进入 runner 队列
  -> 模块（插件或 builtin）重试 signIn；仅 1034 时 createVerification 并交回挑战材料
  -> 状态机进入 awaiting_user，runner 释放（等待不占串行队列）
  -> 用户浏览器加载官方 Geetest JS 完成真人验证，提交 validate
  -> StartRecovery(phase=2)：verifyVerification + 带 x-rpc-challenge 重试 signIn + readback 归因
  -> 终态 write_confirmed/write_accepted 成功，或按原因码重试/失败
```

关键边界：

- 恢复执行复用串行 runner 队列但与普通签到互相独立成 run 记录（`trigger=captcha_recovery`）；两次阶段执行之间状态机在数据库中演进，不占用 worker。
- 每次恢复会话最多 3 次挑战刷新（首次创建不计）；每次恢复最多 3 次重发邮件。
- 恢复状态机：`issued -> active -> success/failed/expired/superseded`；`superseded` 由同账号更新的 captcha 通知触发，保证只有最新恢复可用。
- 恢复会话在 `active` 与终态 `success/failed/superseded` 下均保持可读（CR-0003 会话能力含“查看最终结果”）；终态只读，start/submit 等写操作由 web 层状态机前置校验拒绝。`issued`/`expired` 或会话材料被清空（重发重置）/会话时间耗尽时会话失效；无会话匿名查询只返回 `authenticated: false`，不泄露任何状态细节。
- 重发邮件重置状态机到 `issued` 并清空阶段执行关联；此后到达的旧执行结果由 stale-run 防护（run id 比对）丢弃。重发按恢复维度限流（10 分钟 1 次），对已终态或不存在/不可重发的恢复统一静默 200 空操作，不产生邮件也不写审计，避免泄露恢复存在性与状态。
- 模块契约侧是加法演进（`run.interaction`/`result.interaction`/`write_evidence`，见 PLUGIN_CONTRACT §6.6）；未升级的旧版插件遇到恢复执行时按 `interaction_unsupported` 失败结束，不影响普通签到。
- 服务端配置 `public_base_url` 决定邮件中链接的 host；未配置时通知邮件不含恢复链接只含指引。

### 网络出口与代理（D-0035）

```text
管理员维护代理池 proxies
  -> 代理密码加密落库；普通用户只读取 id/name/enabled/测试状态选项，不读取端点或认证材料
  -> 账号创建/编辑写入 account_proxy_assignments（bbs/game.cn；同一数据库事务）
  -> runner 每次执行构建 network plan
  -> session_prep：显式绑定优先；第一版无显式绑定时跟随首个启用模块（bbs 优先，其次 game.cn）
  -> bbs/game.cn：按各自绑定解析 system/direct/proxy
  -> builtin 模块与插件 http_json capability 共用该模块作用域的 HTTP client
  -> run summary.network 记录 source/mode/status/proxy_name/fallback_used 等非秘密观测事实
```

关键语义：

- 网络作用域包括 `session_prep`、`bbs`、`game.cn`。schema 已支持 `session_prep` 独立绑定，但第一版 Web UI/API 只开放 `bbs` 和 `game.cn`；`session_prep` 默认派生，便于未来无迁移地开放独立配置。
- `system` 保持进程默认 HTTP 行为并尊重环境变量代理；`direct` 显式构造无 proxy 的 transport，忽略环境变量代理；`proxy` 使用管理员代理池中的显式端点。
- `fallback_direct` 只处理代理连接建立阶段失败（例如 dial/CONNECT/代理认证在请求发给上游前失败）。一旦进入连接建立后的读写阶段，不重放请求；一旦某个 client 发生预派发回退，后续使用该 client 的请求保持严格直连，避免同一执行内反复在代理与直连出口间摆动并形成混合出口。
- `fail_closed` 不回退直连；模块产生的 `net_failure` 在用户指引层改写为 `proxy_unavailable`。代理缺失、停用或配置无效时模块被替换为 `proxy_invalid` 失败结果，不发签到网络请求。
- 验证码恢复 phase 1/2 的服务端 BBS 请求使用 `bbs` 作用域；恢复前 passport exchange 凭据补齐使用 `session_prep` 作用域。浏览器中的 Geetest 组件流量不经过该服务端代理机制。
- 代理连通性测试是管理员显式操作，使用独立 8 秒 probe client 访问真实米游社/米哈游只读接口，不携带账号凭据；测试只证明代理到上游 HTTP 层可达，不证明账号能签到或不受风控。
- 代理密码属于秘密材料；run summary、审计和普通用户 API 不输出代理 host/port/username/password。代理名称是面向用户的展示名，可进入 summary 以帮助判断本次出口配置。

### 同出口长间隔调度实验（D-0036）

```text
管理员修改实验开关、账号出口、代理标签或批量出口配置
  -> scheduler planMu 串行临界区
  -> 计算 effective egress grouping snapshot diff 与容量
  -> 同一数据库事务写入配置并局部重排受影响出口组
  -> schedule_jobs 持久化实验 metadata / legacy 回退与 censored 标记
  -> 到点原子抢占 job 后进入 runner 串行队列
  -> run summary.network 记录执行时刻出口快照
  -> admin/授权 agent 读取完整快照；普通用户只看到白名单字段
```

关键语义：

- schema v11 新增 `scheduler_settings`、`proxies.egress_group_label`、`schedule_jobs` 实验 metadata 列，并在 `runtime_state` 持久保存分组 salt、排序 seed、轮换状态和最近开关变更。数据库连接仍是 `SetMaxOpenConns(1)`；事务内只能使用 tx-aware helper，不能嵌套调用 `*store.DB` 方法。
- 分组只根据配置推导：system/direct 是固定组；代理组优先使用管理员标签，否则使用规范化 endpoint fingerprint。首个启用模块决定调度分组，BBS 优先、game.cn 兜底；scope=none 账号保持 legacy 排程且不占容量。
- 实验开启时，同组首节点在 04:15–04:30 内确定并加 20–39 秒正微扰，后续节点递增 60–90 分钟加 20–39 秒正微扰；实验 job 不占用 legacy 分钟格，`slot_index` 为 NULL。
- position 1 使用两桶无放回轮换：未执行过的成员在桶 1，执行到终态后毕业入桶 2；桶 1 空时交换并进入新 cycle。派发前 skipped、queue full 未建立 run、未链接 `dispatch_interrupted` 不消耗毕业名额；已建立 run 的零流量终态按“执行过”消耗名额。
- 已开始日期冻结；04:15 cutoff 后新进入实验范围的账号回退 legacy 并写入 `egress_censored_reason=after_cutoff`。规划期分钟格耗尽的 `slot_exhausted` 行是 terminal，不冻结整天也不复活。
- `planMu` 串行化配置 mutation、容量校验、写库、重排、首波规划和派发抢占；锁序为 `planMu → s.mu`。QR/代理连通性测试/SMTP/`runner.Start` 等外部 I/O 或队列交接不得进入 `planMu`。
- job 状态迁移使用条件 UPDATE。job 终态、首波 retry 插入和 position 1 毕业写在同一事务中；通知负载只在事务提交后发放。正确性读取使用不截断或定向 tx-aware 查询，不使用展示型 LIMIT 查询。
- 运行记录 `summary.network` 新增执行时刻快照与 run 级污染/混合出口标记。普通用户三个 run 展示面只保留既有白名单字段；admin 与显式授权 agent 才能读取完整实验快照。

### 异常操作指引

```text
internal/guidance/registry.json（权威对照表，嵌入二进制）
  -> runner 按脱敏前 task_results 分类异常 issue key，并把安全分类元数据写入 summary
  -> notifier 用同一渲染器生成用户/管理员邮件建议
  -> accounts API 结合 run trigger 与 schedule_jobs 计算当前场景
  -> latest_run.guidance 返回 title/tone/text
  -> 前端只渲染后端返回的指引，不在 JS 中另写操作文案
```

维护规则：

- 异常类型、匹配条件、可重试性和操作文案的唯一权威是 `internal/guidance/registry.json`；新增或调整异常提示必须先改该表。
- `states` 只用于选择合适文案（例如等待自动重试、手动执行不重试、重试后仍失败）；这些内部状态名不得直接展示给普通用户。用户只看到“现在是什么情况、接下来怎么做”。
- 可重试异常按 `process_action`、`manual_action`、`final_action` 区分自动重试进行中、手动执行和最终失败；`captcha` 与 `credential_expired` 不可通过重试恢复，直接使用 `action`。
- 前端不得复制 registry 中的处理文案；邮件也不得另写一份。测试向量和浏览器 smoke 用来锁定渲染结果，而不是第二处文案权威。

### 日志访问令牌

```text
管理员 WebUI 创建 token
  -> 服务端生成 256-bit 随机 Bearer token
  -> 明文只在创建响应/创建后的页面中出现一次
  -> SQLite log_access_tokens 只保存 SHA-256 hash、短前缀、有效期、次数、类型和日期范围
  -> agent 使用 Authorization: Bearer 调 GET /api/agent/logs
  -> 服务端校验 hash、有效期、撤销状态、次数、类型范围和日期范围
  -> 原子递增 use_count，写审计
  -> 按类型返回结构化运营记录、插件投影、显式授权的高权限审计详情或调试 transcript
```

可委托类型与时间过滤列：

| 类型 | 内容 | 日期过滤列 | 输出边界 |
|---|---|---|---|
| `run_records` | 签到运行记录 | `started_at` | 使用既有 `*_safe` 字段，不重新输出秘密 |
| `audit_logs` | 用户/管理员/agent 行为审计 | `created_at` | 只输出 `detail_json_safe`；通知设置审计普通层只含布尔状态，不含配置原值 |
| `audit_logs_privileged` | 高权限审计详情 | `created_at` | 高权限显式授权；返回同一批审计行并额外输出 `detail_privileged`；当前白名单仅 `public_base_url` 规范化前后值这一非秘密配置事实；凭据秘密不得进入 |
| `notification_events` | 通知投递记录 | `created_at` | 不输出邮件 subject/body |
| `schedule_jobs` | 调度任务记录 | `scheduled_at` | 只输出调度状态、结果元数据和 additive `egress_experiment` surrogate 元数据；不输出出口组标签原文、代理 endpoint、用户名或密码 |
| `login_sessions` | 扫码会话状态 | `created_at` | 不输出 ticket、二维码 URL、设备 ID、凭据密文/明文 |
| `plugin_diagnostics` | 插件运行诊断 | `created_at` | 只输出 status/runtime_error/stderr_safe 摘录；不含 transcript |
| `plugin_observations` | 插件运维观测投影 | `created_at` | 查询时从 transcript 派生日志摘要、capability 摘要、设备/fp 存在性、挑战/任务白名单事实和 `signin_evidence`；不输出 body 原文、请求/响应头原文、设备 ID/fp/gt/challenge 原值 |
| `plugin_debug_transcripts` | 插件原始调试 transcript | `created_at` | 高风险显式授权；返回已存储 transcript entries，可含上游 body、设备 ID/fp、gt/challenge 和账号相关内容/标识；凭据秘密仍 redacted；单次最多 20 条，推荐 `run_id` 精确查询 |

接口契约要点：

```text
GET /api/agent/logs?types=run_records,audit_logs&date_from=2026-12-01&date_to=2026-12-09&limit=100
Authorization: Bearer <token>
```

- `types` 可为一个或多个逗号分隔类型；省略或 `types=all` 表示该 token 已授权的全部类型，而不是系统全部类型的强制放大。
- `date_from`/`date_to` 必须同时提供或同时省略，格式 `YYYY-MM-DD`，起止日期均为闭区间；日期按服务调度时区转换为 UTC 查询边界。省略时使用 token 自身日期范围；token 若允许全部日期则不加日期过滤。
- `limit` 默认 100，单类型最大 500；包含 `plugin_debug_transcripts` 时显式 limit 最大 20，未显式指定时默认降为 20。服务端用 `limit+1` one-extra-row 判断后续页。
- 每类结果仍按 `id DESC` 排列；`results.<type>` 内含 `count/items/truncated/next_before_id`。`truncated=false` 时 `next_before_id` 为显式 null。
- `before_id` 可选，语义为只返回 `id` 严格小于该值的行；携带时必须显式查询单一日志类型。非正整数、多类型、`types=all` 或授权多类型 token 的省略默认展开组合在消耗次数前返回 422。完整采集先用多类型首轮，发现某类 `truncated=true` 后对该类单类型逐页翻取；每次翻页消耗一次 token use，签发导出 token 时要按预计页数预留次数。
- `run_id` 可选，仅适用于 `run_records`、`plugin_diagnostics`、`plugin_observations`、`plugin_debug_transcripts`，用于精确复查单个 run。
- token 无对应类型或日期授权时返回 403；token 缺失、过期、撤销或次数用尽返回 401。
- 查询成功前先原子消耗次数；即使后续数据库查询失败，一次性 token 也可能已被消耗。审计只记录 token 前缀、类型、日期、limit、run_id 和 before_id，不记录完整 token。
- schema v9 起 `audit_logs` 同时保存 `detail_json_safe` 与 `detail_json_privileged`：普通 `audit_logs` agent 类型和既有 token 只使用前者；`audit_logs_privileged` 才把后者作为 `detail_privileged` 输出。管理员 WebUI/管理 API 属于全权限操作面，会把后者与普通详情并排展示给管理员。后者不是秘密通道，只允许写经过评审的白名单非秘密配置原值；当前唯一写入点是通知设置成功保存时的 `public_base_url` 规范化 before/after。

该功能不提供服务器 stdout/systemd journal 访问；这些进程日志没有进入 SQLite，不在当前数据流内。例外桥接：插件运行失败时宿主会写一行脱敏日志到 stdout（`插件运行失败 run=<id> kind=<kind> plugin=<id>@<version> runtime_error=<原因>`），使 journalctl 等进程日志层能直接定位失败原因，明细仍需经 SQLite 诊断行或管理员 WebUI 查询。

### agent 服务发现文档与公告

```text
能力注册表（编译进二进制）
  -> /api/agent 下所有 agent 接口统一登记：method/path/auth/参数/错误/示例/边界 + handler
  -> HTTP 路由注册与公开文档渲染都由同一张表驱动
  -> 未登记能力的 agent 接口不会被路由，结构性保证文档不缺位
GET /api/agent        无需认证，JSON 服务发现文档（服务/版本/认证获取方式/通用约定/公告/能力清单）
GET /api/agent/guide.md  无需认证，同一张表渲染的 Markdown 版本
GET /api/agent/logs   首个消费者：使用说明迁入能力表，随发现文档公开
```

- 发现文档除公告外是静态内容：服务版本来自 `internal/buildinfo`（有测试强制与 `VERSION` 文件同步），调度时区来自配置；不包含运营记录、token 元数据或任何秘密，也不做按 token 内省。
- 新增 agent 接口时：在能力表登记描述并绑定 handler，文档自动出现在两种格式中；描述写在与实现同一文件内，随同一 PR/发版上线，不存在文档滞后的独立步骤。

```text
管理员 WebUI 公告 CRUD（session + CSRF，写审计）
  -> SQLite agent_announcements 表（schema v3）
  -> 创建/更新时服务端拒绝高置信度秘密形状（日志 token 明文、enc:v1: 信封、cookie/token 赋值、私钥块等）
  -> 实时出现在发现文档 announcements 数组与 guide.md 公告章节，不需要发版
  -> 公开输出不含发布者用户名，最多 20 条
```

- 公告只覆盖临时通知/应急提示；接口契约、参数语义等随实现变化的内容仍必须编译在能力注册表中，不得用公告替代文档同步。
- 管理员创建日志令牌后，WebUI 展示可整体复制的“agent 使用说明”文本块（含该次真实 token、发现文档 URL、curl 示例与安全规则），该文本块整体按秘密处理。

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

## 签到插件化架构（已批准方向，D-0025）

目标形态在单进程服务基础上演进：签到协议逻辑迁移为外部 Go 可执行插件（`plus/<kind>/<id>/<version>/`），宿主经 NDJSON stdin/stdout 与插件通信，`http_json` capability 由宿主代理并在发请求前注入秘密；插件调用严格发生在串行 runner 内。选择/回滚以数据库持久化 + hash 钉住 + fail closed 为信任链。契约权威 [PLUGIN_CONTRACT](PLUGIN_CONTRACT.md)；迁移分阶段进行，builtin 实现永久保留为回退。

当前实现状态：`pluginapi/` 是宿主与插件共享的 v2 消息/manifest ABI；`internal/pluginhost` 负责包扫描、manifest/hash 校验、插件进程隔离、NDJSON 循环、`http_json` policy/秘密注入/响应脱敏、按部署配置执行传输/上游响应资源上限、result 校验与 runtime 错误归类；v2 已移除重复传输的 `body_json`，配置范围内的上游响应必须完整穿过内部协议，不靠截断适配帧大小；`plugins/bbs-mainline` 与 `plugins/game-cn-mainline` 是 reference 插件源码。SQLite schema v6 在 schema v5 基础上为 `web_users` 增加 `archived_at`；插件相关表自 schema v4 起保存 `plugin_selections`、`run_plugin_debug`、`runtime_state`；schema v7 起 `run_plugin_debug` 增加 `runtime_error` 列，持久化宿主侧失败直接原因（启动失败/协议违反/超时/无结果退出等），写入前与 stderr 一样按账号秘密脱敏，写入失败不再静默吞掉；schema v9 起 `audit_logs` 增加 `detail_json_privileged`，用于与普通安全审计详情分离存放白名单非秘密配置原值；schema v10 起新增 `proxies` 与 `account_proxy_assignments`（语义见“网络出口与代理”）；schema v11 起新增 `scheduler_settings`、代理出口组标签与 `schedule_jobs` 实验元数据（语义见“同出口长间隔调度实验”）。启动时可用 `MHY_PLUGIN_BBS=<id>@<version>` / `MHY_PLUGIN_GAME_CN=<id>@<version>` 只在尚无对应全局选择时 bootstrap；执行时按数据库选择和 sha256 fail closed，不做自动回退。外部插件参与运行时 summary 的 `impl` 为按模块对象；纯 builtin 运行保持兼容值 `builtin`。Phase 3 已增加账号级覆盖解析（账号覆盖 > 全局选择 > builtin）、schema v5 非秘密 `credential_schema`/`reauth_required` 标记、三档凭据兼容预检、扫码重授权/手动清除/重新预检三条清除路径、reauth 专属指引与插件运行时指引。管理端插件页支持按 `bbs`/`game.cn` 列表、扫描问题、全局选择、账号 canary、预览、确认与回退 builtin；运行详情对管理员展示逐调用 transcript、stderr 与实现 hash，普通用户不接收 `plugin_debug`。Phase 4 增加 manifest `tasks` 元数据：宿主为 `/api/task-schema` 与账号响应生成按生效实现解析的任务 schema；账号表单的社区板块与国服游戏子项由该元数据渲染，保存时只覆写已声明/既有 UI 管理字段并保留未知键。
