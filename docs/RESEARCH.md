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

## 社区签到实现变体对照调研（2026-12-10）

> 本节原文写于 2026-12-10（`docs/captcha-impl-compare` 分支，当时编号 §12），实验收尾时并入本文档；子节编号保留原貌。后续设计迭代与结论见文末实验结论章节及 [归档](archive/bbs-signin-experiments-2026-12/README.md)。

### 12.1 触发事实

用户在官方米游社 App 手动完成打卡/验证后，次日社区签到再次集中触发验证码。这与 2026-12-09 的结论一致：验证码首先是风控状态；但当前仍值得利用插件化架构，把不同低风险实现作为可回滚变体做受控对照，目标是降低“手动验证后次日再次触发”的概率，而不是声称能解除风控。

### 12.2 本项目 builtin 与 reference `bbs-mainline` 1.0.0

| 维度 | builtin | `plugins/bbs-mainline` 1.0.0 | 风控意义 |
|---|---|---|---|
| 核心 endpoint | `getUserMissionsState`、`/apihub/app/api/signIn`、帖子列表/详情/分享/点赞 | 相同 | 无差异 |
| BBS App version | 编译期 profile `2.117.0` | 包内 profile `2.117.0` | 无差异，且都偏旧 |
| DS/salt | app/web/x6 同一组旧 salt | 相同值外置到 profile | 只提升可替换性，不改变请求指纹 |
| 签到头 | `client_type=2`、okhttp UA、SToken cookie、x6 DS、device id/name/model/fp（如有） | 相同 | 指纹基本相同 |
| 任务列表头 | WebView UA + 国服 Cookie | 相同 | 无差异 |
| 行为顺序 | 任务列表 → 逐板块签到 → 阅读/点赞/分享 → 再查任务 | 相同 | 无实质行为差异 |
| 帖子选择 | 取前几条随机打乱，未过滤主题 | 过滤含“冒险/招募”的帖子，不随机打乱；点赞 `7102` 视为已成功 | 有轻微行为差异，但不是主要风控指纹 |
| 凭据缺失 | builtin 主要由宿主/凭据链路处理 | 插件显式 `reauth_required` | 可观测性差异，不影响风控 |
| 秘密边界 | 宿主进程内直接持秘密 | 插件只持 opaque ref，宿主代理注入 | 安全边界差异，不改变米游社看到的请求 |

结论：`bbs-mainline` 1.0.0 是“同协议主线行为的插件化承载版本”，不是新的低风险实现。把账号从 builtin 切到它，理论上不应期待次日验证码率变化；它适合作为控制组和后续变体基座。

### 12.3 外部项目对照

| 实现 | 关键差异 | 可借鉴点 | 不能直接采用/风险 |
|---|---|---|---|
| `Womsxd/MihoyoBBSTools` | 与本项目主线高度同源；遇到 `1034` 后走 `createVerification`/solver，并把 challenge 放入 `x-rpc-challenge` 重试，单个板块最多两次 | 证明“挑战重试”是上游既有路径；也提示单纯重发写请求不是低风险方向 | 本项目打码仍延期；solver 不能作为默认实现；连续写请求可能加重风控 |
| `Marchen-orz/MiyoQian` | 常量拆分 BBS/QR/passport 版本；公开代码检索显示 BBS/WebView/QR/passport 版本和 UA 更贴近新客户端，且有设备指纹与验证码渠道设计 | 可作为“现代客户端 profile 对齐”变体来源；尤其适合只提取版本、UA、设备身份策略，不接入打码 | 版本/UA 证据需要逐文件复核；其有打码能力，但打码仍不属于本项目默认范围 |
| BetterGI 米游社脚本 PR #3926 | 先按具体板块查询 `querySignInStatus?gids=<id>` 的布尔状态；只有确认 false 才提交；提交后回读确认；遇到验证码/风险头/403/429 立即停止，不自动解、不切换接口重发 | 最符合降低风控信号的方向：减少无效写请求、避免重复提交、把不确定状态当作不可提交、挑战后及时停止 | 该证据来自脚本 PR/说明，需复核实际代码与 endpoint；其凭证语境与本项目不完全相同 |

### 12.4 候选试验变体

按“先行为、后指纹、最后组合”的顺序建议做 reference 插件变体，均可账号级 canary、可回滚：

1. **V0 控制组：builtin / `bbs-mainline` 1.0.0**
   不改行为，作为对照。预期不能改善次日验证码。
2. **V1 行为降风险：预查 + 条件提交 + 回读确认 + 挑战即停**
   对齐 BetterGI 思路：逐板块先查真实签到状态；已签不提交；不确定不提交；提交后回读确认；遇到 `1034`/403/429/挑战头立即停止后续社区写请求。它不依赖打码，也不改变客户端指纹，是最低 risk 的第一候选。
3. **V2 客户端 profile 对齐：MiyoQian 风格版本/UA/设备身份**
   在不接 solver 的前提下，对齐较新 BBS/WebView/passport 版本、UA、稳定设备 ID 与可信 `device_fp` 策略。它只改变指纹，不改变写请求节奏，作为第二候选。
4. **V3 组合变体：V1 + V2**
   行为降风险与客户端 profile 对齐同时启用。若 V1/V2 单变量都不稳定，再评估组合；不建议一开始直接全量组合，否则难以归因。
5. **V4 上游 challenge-flow 观测变体（不接 solver）**
   只在 `1034` 后安全记录是否进入 v3/v4 初始化、返回类型和头信息，不解验证码、不自动重发。用途是证据收集，不是通过率候选；是否实现需单独评估隐私与合规边界。

### 12.5 次日验证设计

- 以账号级 canary 分组，串行不变；每组至少一个账号，优先 2–3 个账号，避免单账号偶然性。
- 手动验证当天记为 D0；D1 只运行自动首轮和既有的一次自动重试，不额外手动补跑。
- 指标按模块细分：社区 `captcha`、成功、已签、接口失败、网络失败；游戏签到只作对照，不与社区风控混算。
- 判定标准不能是“某一天成功”：至少连续观察 D1/D2；若某变体 D1 通过但 D2 又 captcha，只能说明可能降低概率，不能宣称修复。
- 若所有变体在同一出口 IP 上同时 captcha，而官方 App 手动验证后恢复，应继续定性为账号/IP/行为风控，而不是插件 profile 单因素。

## 验证码签到与自动过码专题调研（2026-12-15）

详细证据、成本测算、风险矩阵和可选路线见专题附录：[米游社验证码签到与自动过码调研报告](research/2026-12-15-captcha-solver.md)。本节只保留供后续实施使用的结论索引：

1. 公开生态中确实存在米游社验证码签到实现：MiyoQian、Axiu-Plugin 等接入商业或自托管 solver；MihoyoBBSTools 上游提供 hook 但不自带可用 solver；另有手动 HTML、一次性网页链接和 App 内嵌 Geetest 的人机协助路线。
2. 验证码风控当前仍存在，但不是所有账号、所有任务、所有时间必弹；社区/米游币写操作通常比游戏签到更容易触发，稳定设备 fp/profile 不能保证消除。
3. 协议接入难度中等，公开实现已覆盖社区硬 `1034` 与游戏签到内嵌风控两类流程；真正难点在 v3/v4 差异、挑战一次性语义、行为轨迹/风控、重试放大和真实写成功归因。
4. 商业 solver 单次现金成本通常是人民币分位级，但本项目 PLUGIN_CONTRACT v2 明确排除 solver/打码 provider，且没有 solver API key 秘密模型；生产级接入需要显式产品决策、契约演进和宿主侧能力设计，不是单纯插件修改。
5. 商业 solver 路线未获批准；若未来重新评估，较稳妥的形态是默认关闭、显式 opt-in、宿主托管 solver key、只发送挑战材料、严格限制重试，失败仍回落到官方 App 手动验证指引。

后续决策（2026-12-18）：用户已批准对 BBS 社区签到硬 `1034` 采用“一次性邮件链接 + 专用恢复会话 + 用户浏览器官方 Geetest 真人验证 + 服务端中继”的人机协作恢复路线，明确不引入 solver；决策与范围不变量见 [D-0032](DECISIONS.md) 与 [CR-0003](changes/CR-0003.md)。

## 社区签到变体对照实验结论（2026-12-26）

> 归因定论与处置决策的权威记录是 [D-0034](DECISIONS.md)；实验设计/调研/操作手册与插件源码快照归档于 [docs/archive/bbs-signin-experiments-2026-12](archive/bbs-signin-experiments-2026-12/README.md)。本节是面向后续调研者的结论性证据摘要。

### 实验设计回顾

天花板优先反向消融：控制组 mainline（现状不动）、A 组 MiyoQian 式全套（设备档案自举 + 服务器签发 fp + 协议指纹对齐 + 全任务）、B 组 BetterGI 式极简（逐板块预查 + 条件提交 + 回读 + 挑战即停）、观测组（控制基线 + 挑战流捕获）；9 个生产账号分组，2026-12-12 D0 手动归一化后每日自动批量运行，只认"预查未签 → 写 retcode 0 → 回读已签"的真实写通过，"已打卡"假绿不计入。

### 核心证据（2026-12-13 至 12-25，严格 signin_evidence 口径，剔除 captcha_recovery 交互运行）

| 北京日期批次 | 结果 |
|---|---|
| 12-13、12-14 | 9/9 全部写通过（含控制组） |
| 12-15 至 12-18 | 9/9 全部 captcha，连续 4 天零例外 |
| 12-19、12-20 | 9/9 全部写通过（插件已跨账号轮换） |
| 12-21 至 12-24 | 9/9 全部 captcha，连续 4 天 |
| 12-25 | 首次分化 6 过/3 captcha，但分化沿账号维度而非方案维度 |

1. 四种实现（含"什么都不改"的控制组）在 13 个批量日完美同步翻转，方案变量（行为/指纹/设备身份/写足迹）无可测效应；12-18/19 插件跨账号轮换不打破同步。
2. 真人交互验证（CR-0003 恢复链路，官方 Geetest 由真人在浏览器完成）后当次写通过，但 12-21 至 12-24 次日批量照样全 captcha——"手动验证清零风控状态"假说被否定。
3. A 组账号全部持有服务器签发 fp 且机型档案自洽，翻转日与无 fp 控制组完全相同——设备身份建设对风控无可测收益。
4. 结论：风控开关由全部账号共享的外部因素驱动；用户 infra 侧观察定性为**出口 IP 强相关**，日志证据与该定性互补一致（日志不直接观测 IP）。今后不再以降风控为目的调整签到实现的行为/指纹变量。

### 副产品事实（独立于风控结论成立）

1. 任务列表推断退化：日常任务 58-61 经常整个缺席 `getUserMissionsState`，推断式"是否已签"判定不可靠，缺席被当未签会产生重复写。
2. 挑战流形态：1034 后 createVerification 返回 geetest 体系挑战；gt 跨账号恒定为静态配置标识，challenge 为单次 nonce，signIn 端点挑战信号纯靠 body retcode（无 x-rpc-aigis 头）。
3. fp 结构发现：独立设备 fp 前 8 位相同、签发相隔数小时仍共享前缀——fp 含服务器侧结构化分量，fp 新鲜度大概率服务器可辨。
4. B 组行为模型（预查/条件写/回读/挑战即停）已与风控无关地移植进 `plugins/bbs-mainline`：唯一能产出 write_confirmed 证据、写足迹最小、不受任务列表退化影响。

## 同出口长间隔实验调研背景（H-IPGAP，issue #66/D-0036）

> 决策与实施口径权威是 [D-0036](DECISIONS.md) 与 [CR-0005](changes/CR-0005.md)；本节只保留提出实验的因果背景和分析混杂因素，不把假设写成已证实结论。

1. H-IPGAP 假设：同一稳定出口 IP 上相邻账号的签到写请求间隔越短，后续账号触发 1034/captcha 的边际概率可能越高；把同出口相邻间隔提高到 60–120 分钟，可能降低风险。零假设是日期级风控、出口质量或账号黏性主导，分钟级间隔没有可测效应。
2. D-0034 反向消融已否定“签到实现行为/指纹差异主导 1034”的解释：多种实现与控制组在批量日完美同步翻转，证据更支持共享外部因素；用户 infra 侧观察定性为出口 IP 强相关。H-IPGAP 是在这个背景下的下一步可观测性试验，不是对既有结论的重复验证。
3. 本实验按用户裁决是治疗优先：不做同日短间隔对照桶，不为证明而故意增加风控暴露；观测分析只用于保守评估，不承诺降低验证码或风控。
4. 主要混杂因素必须在分析中保留：system/direct 在未配置环境代理时可能共用同一宿主机公网 IP；代理 endpoint 可能轮换或被多个逻辑组共享；同账号非首个模块可能使用不同出口；`fallback_direct` 预派发回退会污染出口；手动签到与验证码恢复会产生额外写流量；日期级风控和账号黏性仍可能主导结果。
5. 数据侧只能关联配置分组、计划间隔、执行时刻快照和结果，不能探测真实出口 IP；跨组真实 IP 重叠时应保守合并判断，任何因果表述都必须低于“关联/观察”强度。

## 代理出口实现调研（2026-12-29/30，issue #63）

> 决策权威是 [D-0035](DECISIONS.md)；本节只保留实现选型的技术证据，不重复产品裁决。

1. Go 标准库 `net/http` 已支持 `http`、`https`、`socks5`、`socks5h` 代理；`socks5` 与 `socks5h` 在当前 Go 版本均由标准库 transport 处理，因此第一版不需要新增 Go module 依赖。
2. 现有默认 HTTP client 不显式设置 transport，实际会继承 `http.DefaultTransport` 的 `ProxyFromEnvironment` 行为。因此“系统默认”不是无代理，而是尊重进程环境变量；若用户需要确保绕过环境代理，必须单独提供严格 `direct` 语义。
3. 插件进程不直接持有凭据也不直接网络访问，宿主 `http_json` capability 是统一网络出口；因此插件路径可以通过宿主注入模块专属 HTTP client 覆盖。builtin 路径原先由共享 `signin.Client` 同时承担请求与日志收集，需要克隆 client 并共享日志 sink，才能按模块替换 transport 而不丢失模块日志。
4. passport exchange 凭据补齐发生在签到模块之前，既不是 BBS 写请求也不是游戏签到请求；把它简单固定在系统默认出口会绕过用户为模块选择的代理。架构上需要独立 `session_prep` 作用域，即使第一版 UI 只让它派生跟随首个启用模块。
5. 代理失败后的直连重试必须区分失败阶段：dial/CONNECT/代理认证失败时请求尚未发给上游，可以安全改用严格直连；连接建立后的 EOF、读失败、上游 5xx 或业务失败不能断定写请求未到达，盲目重放会产生重复签到写和混合出口。因此 `fallback_direct` 只能是预派发失败策略，不是通用网络重试。
6. 代理连通性测试不能使用带账号凭据的真实签到写请求。米游社 `getUserMissionsState` 与国服游戏角色查询端点在无凭据 GET 时返回 HTTP 200 + retcode `-100`，足以证明代理到上游 HTTP 层可达，同时不验证也不消耗任何账号凭据。
7. 该功能来源于 D-0034 后“出口 IP 强相关”的运维观察，但技术调研没有发现任何可以承诺规避风控的证据；代理只提供出口控制能力，风控响应仍以 CR-0003 人机协作恢复与官方 App 兜底为准。

