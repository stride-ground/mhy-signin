# Python → Go 重写调研与实施基线

> 初版调研日期：2026-12-06
> 当前修订：2026-12-06，按 Python fork 最新主干和用户 Go 版范围决策更新
> 源项目：`stride-ground/MihoyoBBSTools`（社区版 fork，`Womsxd/MihoyoBBSTools` 的下游）
> 参照基线：fork `master` 短 SHA `d265ab8`；上游 runtime 基线短 SHA `33a012d`
> 当前状态：用户已批准按修订后的基线开工；正式产品范围以 [PRD](PRD.md)、决策证据以 [DECISIONS](DECISIONS.md) 为准

## 1. 结论摘要

**Go 版可以开工，转化难度中等，没有硬技术障碍。**

- 前端是无构建链的原生 HTML/CSS/JS，按用户决策采用外部 `static/` 目录语义复用。
- Python 依赖在 Go 生态都有成熟替代；部署产物可以是静态 Linux/amd64 二进制。
- SQLite 数据库文件格式兼容，现有数据目标是备份后零迁移或最小迁移。
- Go 版目标是完整替代 Python 社区版 Web 服务能力，但第一版签到 runtime 只覆盖米游社社区签到和国服游戏签到。
- 真正成本在：米哈游协议真实环境验证、测试向量/测试套件重写、YAML 导入安全边界和部署切换验收。

重要变化：初版调研把“消除明文临时 YAML”视为 Go 重写收益之一；Python fork 阶段 5 已经在进程边界消除了该问题。因此 Go 重写的主要剩余收益是**磁盘/内存占用、部署简化、长期架构清晰和独立演进**，不再是唯一能解决明文 YAML 的方案。

## 2. 用户已批准的关键方向

以下决策已经写入 [DECISIONS](DECISIONS.md)：

1. Go 版完整替代 Python 社区版，但分阶段实施。
2. Go 独立演进；Python 上游只作为功能参考与对齐来源。
3. 完整移植 Web YAML 批量导入。
4. 国际服、云游戏执行、网页活动延后；验证码 provider 和云游戏 Token 捕获器不进第一版。
5. 扫码只保留已验证的 App-BBS 通道。
6. 外部 `static/`，不使用 `go:embed` 作为默认形态。
7. 部署目标为 Linux/amd64 + systemd + nginx HTTPS 反代。
8. API 采用语义兼容，不追求 FastAPI/Pydantic 错误 body 字节级一致。
9. 接受少量静态编译进二进制的 Go module。
10. 使用 `main` 主分支、分支 + PR + CI 绿后合并，保留 AI 署名。

## 3. Python fork 当前架构事实

Python fork 包含两层：

1. **legacy 签到 runtime**：上游遗留扁平模块，例如 `main.py`、`login.py`、`mihoyobbs.py`、`gamecheckin.py`。这些文件与上游几乎一致，只有 `main.py` 为显式 execution context 做了小改动。
2. **社区版 Web 服务** `mhy_web/`：FastAPI 应用，提供管理员/用户登录、账号管理、Fernet 加密凭据、扫码、串行执行、自动调度、SMTP 通知、审计和 YAML 批量导入。

当前 Python 执行路径：

```text
手动触发或自动调度
  -> RunnerManager 单 worker 串行
  -> 解密账号到内存
  -> 单账号 JSON execution context 经 stdin 传给子进程
  -> legacy runtime 执行
  -> 结构化结果和加密账号状态返回
  -> 父进程筛选字段并重新 enc:v1: 入库
```

Python 版已经不再写临时明文 `config.yaml`；但 legacy runtime 内部仍使用全局 `config.config`，所以 Python 版仍必须串行。

## 4. 当前规模盘点

按 2026-12-06 复核：

| 部分 | 约行数 | 说明 |
|---|---:|---|
| `mhy_web/` Python | 3,795 | 含 scheduler、notifier、repository、runner、legacy_import、QR、schemas 等 |
| legacy runtime Web 路径实际相关 | 1,962 | login/mihoyobbs/gamecheckin/cloudgames/hoyo_checkin/web_activity/tools/setting 等 |
| pytest | 2,037 | 10 个测试文件，77 个测试 |
| 前端 `mhy_web/static/` | 1,253 | 原生 HTML/CSS/JS，可语义复用 |

有效规格来源约 5,800 行 Python。Go 版可省掉 Python 子进程 execution-context 桥和 legacy YAML 全局配置兼容层，但 Go 的错误处理、HTTP/validation 和类型代码通常更显式；估计第一版 Go 代码仍在 5,000–7,000 行量级，不含前端。

## 5. API 与数据契约

按当前 Python 代码重新计数：**26 个 API 路由 + 2 个静态页面路由**。关键新增包括：

- `POST /api/accounts/import-legacy`
- `GET /api/admin/scheduler`

SQLite 关键表：

- `schema_meta`
- `web_users`
- `accounts`
- `run_records`
- `notification_settings`
- `login_sessions`
- `audit_logs`
- `notification_events`（已扩展为持久化邮件队列）
- `schedule_jobs`

兼容目标：表名、关键列、`enc:v1:` 信封、PBKDF2 密码哈希和任务配置 JSON 语义兼容；session cookie 是瞬态状态，不要求跨实现兼容。

## 6. 依赖映射与 Go 侧方案

| Python 依赖 | Go 替代 | 风险 |
|---|---|---|
| fastapi / uvicorn | 标准库 `net/http`（Go 1.22+ 路由能力足够） | 低 |
| pydantic | 手写 struct + 校验函数 | 低（繁琐但简单） |
| sqlite3 | `modernc.org/sqlite`（纯 Go、无 CGO） | 低 |
| cryptography Fernet | 标准库 `crypto/aes` + `crypto/hmac` 实现 Fernet 规范 | 中，必须测试向量锁定 |
| itsdangerous session | HMAC 签名 cookie 或等价自实现 | 低，session 无需跨实现兼容 |
| httpx | 标准库 `net/http` | 低 |
| segno | `skip2/go-qrcode` | 低 |
| smtplib | `net/smtp` + `crypto/tls` | 低 |
| pytz | `time` + `time/tzdata` | 低 |
| PBKDF2 | `golang.org/x/crypto/pbkdf2` | 低 |
| PyYAML | 稳定 YAML parser | 中，仅在 Web 导入边界使用 |

用户已接受“部署无依赖，但允许少量 Go module 静态编译进二进制”的策略。真正要避开的是 CGO，因此 SQLite 驱动不能用需要 CGO 的方案。

## 7. 第一版移植范围

### 7.1 第一版包含

- 管理员/用户两层登录、session/CSRF；
- 账号 CRUD、展示名、任务配置、审计；
- 凭据加密存储、运行记录；
- Web YAML 批量导入；
- App-BBS 扫码登录与 V2 exchange；
- 米游社社区签到；
- 国服游戏签到；
- 手动运行、串行 runner；
- 自动调度、一次重试、持久化邮件队列；
- SMTP 用户/管理员通知和每日摘要；
- 管理员调度状态和用户管理。

### 7.2 第一版延期/不做

- 国际服游戏签到；
- 国服/国际服云游戏签到执行；
- 米游社网页活动；
- 验证码 provider / 打码服务；
- 云游戏 Token 自动捕获器；
- 旧 HYPContainer `flow=app` 和 Web 扫码 flow；
- 上游 CLI、青龙、Docker、多推送渠道等兼容入口。

延期模块的配置可能被 YAML 导入或账号数据保留，但 Go 第一版不得表现为已支持执行；精确保留、提示和不计入执行结果的语义由 D-0014 规定。

## 8. 移植陷阱备忘

1. **Fernet 字节兼容**：版本字节、timestamp、IV、AES-CBC、HMAC-SHA256 和 base64url 细节必须完全一致；key ring 加密用第一个 key，解密尝试多个 key。
2. **PBKDF2 格式兼容**：`pbkdf2_sha256$210000$salt_hex$digest_hex`。
3. **JSON key 序**：Go `encoding/json` 对 map key 排序；协议请求体应使用 struct 构造，确保字节可预测。
4. **Cookie 格式化顺序**：固定 `_COOKIE_ORDER` 和 V1/V2 字段别名同步必须忠实移植。
5. **DS 签名变体**：web salt、x6 salt、passport salt 三套；salt 与米游社版本号对应。
6. **uuid v3/v4**：Go 标准库没有 uuid v3，v3 需手卷；v4 可自己用 crypto/rand 或选小依赖。
7. **set-cookie 解析**：扫码确认后从响应头提取 cookie，并合并 tokens 数组和 `_v2` 后缀命名。
8. **随机 sleep 节奏**：签到流程中的随机间隔是风控规避的一部分，不能省略。
9. **YAML 安全**：解析错误不得回显 YAML 片段；批量导入只在内存处理，不写服务端临时明文。
10. **调度确定性**：分钟格分配、秒级微扰和重试窗口需要测试向量锁定。

## 9. 建议实施路径

总原则：**保持 API 语义、SQLite schema 语义、Fernet/PBKDF2 和前端契约稳定**。

1. **阶段 0 — 规格与测试向量**：生成 Fernet/key ring、PBKDF2、cookie 格式化、DS 签名、passport exchange、调度分钟格、通知文案测试向量。
2. **阶段 1 — 地基**：Go 项目骨架、配置、Fernet、PBKDF2、SQLite migration、静态文件服务。
3. **阶段 2 — Web API**：第一版 API、session/CSRF、用户/账号/审计/设置。
4. **阶段 3 — 扫码与导入**：App-BBS QR、V2 exchange、cookie 补全、完整 Web YAML 批量导入。
5. **阶段 4 — 签到 runtime**：米游社社区任务、国服游戏签到、runner 串行执行、凭据回写。
6. **阶段 5 — 通知与调度**：SMTP、用户/管理员分层、每日摘要、调度、重试、邮件节拍。
7. **阶段 6 — 并行验证**：Python/Go API 对比；真实扫码、手动签到、真实调度窗口、真实 SMTP。
8. **阶段 7 — 切换部署**：交叉编译、备份、systemd/nginx 部署、回滚演练、退役 Python 环境。

## 10. 开放问题

1. PR 合并方式和合并后分支清理策略。
2. release artifact 细节在实施到可构建阶段时按 `docs/RELEASE.md` 复核。

许可证、公开仓库可见性和延期模块语义已分别由 D-0012/D-0014 决定，不再是开放问题。这些开放问题不阻塞阶段 0/1，但必须在对应审核门前解决。

## 11. 2026-12-09 社区签到验证码风控调查经验

### 11.1 定论

2026-12-09 的社区签到异常直接原因是米游社风控/人机验证状态，不是凭据过期、扫码换票失败、游戏签到接口失败、设备 ID 缺失、`device_fp` 缺失、扫码 profile 落后、社区版本号落后或特定板块配置错误。

决定性对照是：用户在官方米游社 App 内手动完成社区打卡并完成弹窗验证后，**原凭据不做任何修改**，本地服务和生产服务器上的未修改旧版本都恢复签到成功。该对照排除了“必须修改客户端实现才能恢复”的解释。

### 11.2 已验证事实

- 2026-12-08 同一批账号自动签到成功；2026-12-09 同一批账号社区签到集中触发验证码，说明存在风控状态突变。
- 失败集中在米游社社区签到/米游币打卡，游戏签到在同一运行中仍可成功；聚合状态 `captcha` 会掩盖游戏模块成功。
- 社区签到 `retcode=1034` 表示需要人机验证；它不是 Cookie 过期。Cookie 过期通常是 `retcode=-100`。
- 重新扫码不能解除该风控状态；密集手动重试也不能，并可能增加风险信号。
- 把社区板块从“大别野 + 原神”改为“星布谷地 + 绝区零”后仍触发验证码，说明该次问题不是某个板块单独失败。
- 稳定设备 ID、官方 `device_fp`、扫码 profile 对齐和社区版本号对齐均未能在未手动验证前解除该次验证码；这些实验不能作为“已修复风控”的证据。
- 外部项目在当时出现极验 v4 适配讨论，但本项目日志只到 `1034`，没有进入验证码初始化流程，因此不能证明本次挑战类型就是 v4，也不能据此接入打码。

### 11.3 排查方法经验

1. 先按时间和模块拆分运行记录，不要只看聚合状态；至少区分社区签到、每个国服游戏、凭据补齐和调度触发方式。
2. `retcode=1034`、`-100`、网络错误、HTTP 状态和“获取角色列表失败”是不同失败层，不能混写成“签到失败”。
3. 对照实验一次只改一个变量；真正有力的对照是“同一凭据、同一实现、同一网络环境下，仅官方 App 验证状态变化”。
4. 不要因为一个 profile 改动后偶发成功就归因；风控状态可能自然衰减或因用户手动操作变化。
5. 真实扫码 canary 必须使用独立数据库、独立端口和独立密钥；不得污染生产数据，也不得把凭据、ticket、设备 ID 或指纹写入日志/issue/PR。
6. 客户端身份/profile 健壮性改进可以单独评审，但不能包装成验证码修复；验证码风控的产品响应应是明确用户指引、减少重复写请求和模块结果透明化。

### 11.4 对后续 agent 的操作建议

- 看到社区签到 captcha 时，首先建议用户在官方米游社 App 手动完成一次社区打卡/签到并完成弹窗验证；不要建议反复重新扫码或连续重试。
- 若用户已完成官方 App 验证，等待一段时间后再观察一次自动签到；不要在短时间内密集重跑。
- 分析日志时同时读取 run_records、login_sessions、audit_logs 和 notification_events，但不得输出秘密字段。
- 如需改社区签到 profile，必须先声明假设、单变量修改、保留可回滚证据，并用真实对照验证；禁止把未经证实的协议改动作为故障修复推送。
- 默认社区签到板块为大别野；增加更多板块会增加写请求面，必须让用户可见、可选择、可回显。

## 插件化技术选型调研证据（2026-12-10）

- Go 原生 `-buildmode=plugin`：仅 Linux/FreeBSD/macOS、不可卸载、host/plugin 工具链与依赖版本强耦合，且依赖动态链接/cgo，与本项目 `CGO_ENABLED=0` 静态单二进制目标冲突——排除。
- 外部可执行插件：静态二进制、表达力完整、崩溃隔离、Windows 开发机可交叉测试——选定（Terraform/Vault 的 hashicorp/go-plugin 同族，本项目自建轻量 NDJSON 契约）。
- Starlark：纯 Go、默认无文件/网络访问的沙箱脚本，安全优先场景的备选；配置导向、表达复杂协议逻辑弱于 Go——未选。
- WASM/wazero：隔离最强但 HTTP/crypto 全需宿主桥接、插件需独立编译链，成本最高——未选。
- 上游 Python 实现的 captcha hook 链路（createVerification→solver→verifyVerification）证明协议挑战流程可外置；本项目不接入打码属延期决策不变。

## 验证码签到与自动过码专题调研（2026-12-15）

详细证据、成本测算、风险矩阵和可选路线见专题附录：[米游社验证码签到与自动过码调研报告](research/2026-12-15-captcha-solver.md)。本节只保留供后续实施使用的结论索引：

1. 公开生态中确实存在米游社验证码签到实现：MiyoQian、Axiu-Plugin 等接入商业或自托管 solver；MihoyoBBSTools 上游提供 hook 但不自带可用 solver；另有手动 HTML、一次性网页链接和 App 内嵌 Geetest 的人机协助路线。
2. 验证码风控当前仍存在，但不是所有账号、所有任务、所有时间必弹；社区/米游币写操作通常比游戏签到更容易触发，稳定设备 fp/profile 不能保证消除。
3. 协议接入难度中等，公开实现已覆盖社区硬 `1034` 与游戏签到内嵌风控两类流程；真正难点在 v3/v4 差异、挑战一次性语义、行为轨迹/风控、重试放大和真实写成功归因。
4. 商业 solver 单次现金成本通常是人民币分位级，但本项目 PLUGIN_CONTRACT v2 明确排除 solver/打码 provider，且没有 solver API key 秘密模型；生产级接入需要显式产品决策、契约演进和宿主侧能力设计，不是单纯插件修改。
5. 商业 solver 路线未获批准；若未来重新评估，较稳妥的形态是默认关闭、显式 opt-in、宿主托管 solver key、只发送挑战材料、严格限制重试，失败仍回落到官方 App 手动验证指引。

后续决策（2026-12-18）：用户已批准对 BBS 社区签到硬 `1034` 采用“一次性邮件链接 + 专用恢复会话 + 用户浏览器官方 Geetest 真人验证 + 服务端中继”的人机协作恢复路线，明确不引入 solver；决策与范围不变量见 [D-0032](DECISIONS.md) 与 [CR-0003](changes/CR-0003.md)。
