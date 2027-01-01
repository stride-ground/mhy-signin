# Changelog

## v0.14.0 - 2027-01-01

同出口长间隔调度实验、批量账号出口配置、QR 两步启用和 import-legacy 整批原子导入；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包（不含 `plus/`），不重新发布插件或 full 包；本变更不修改 reference 插件源码或共享 `pluginapi`，已部署插件 artifact 不需要随本次宿主升级替换。数据库 schema 升级为 v11，启动时自动迁移。升级前必须备份数据库，并完成两项只读核查：不存在显式 `session_prep` 绑定；不存在“已停用但仍被引用”的代理。回滚需同时回滚二进制与数据库备份。本实验默认关闭，不承诺降低验证码或风控。

### Added

- 管理端新增默认关闭的同出口长间隔调度实验：按 system/direct/代理标签或 endpoint fingerprint 分组，同组首波从 04:15 起以 60–90 分钟间隔加正微扰拉开，每组最多 9 个启用账号；调度表显示实验模式、组内序号、计划间隔/微扰和“无自动重试”标注。
- 管理端新增批量账号出口配置：一次最多 50 个账号，可分别配置 BBS/game.cn 出口；整批原子写入，显式代理必须显式选择 failure_policy，二次确认会显著提示从 `fail_closed` 降级为 `fallback_direct` 的真实出口暴露风险。
- 代理池新增出口组标签、分模块绑定计数和使用中代理停用保护；`proxy.update` 审计记录 endpoint/标签变化事实与 pseudonymous surrogate key。
- agent 日志导出新增单类型 `before_id` 分页、`truncated`/`next_before_id`，调度任务可输出实验 metadata；运行记录 admin/授权 agent 视图可关联执行时刻出口快照。

### Changed

- QR 扫码新建账号先创建禁用凭据占位，前端随后通过账号 PATCH 启用；PATCH 失败时账号保持禁用但凭据保留，并有显式提醒。同名覆盖/重新授权只更新凭据，不再被表单默认配置静默覆写。
- legacy YAML 批量导入改为整批原子：任一项非法、批内重名或容量超限则整批拒绝；拒绝响应仍逐项标示 `failed`/`not_applied`，前端保留可编辑内容且不再误显示绿色成功 badge。
- 调度派发、崩溃清理和中断对账加强：派发失败保留可见错误、queue full backoff 不阻塞后续 job、启动残留 running fail-closed 清理，符合规则时当天自动补签一次。
- 管理端用户/代理操作菜单改为浮层，不再撑开表格或页面布局，并补齐 Escape 焦点回归、滚动/缩放关闭和层叠顺序。

### Fixed

- 修复签到或扫码写回凭据/设备信息时可能整行覆盖管理员并发修改的问题，改为列级定向写回。
- 修复调度派发错误被后续成功规划抹掉、QR 建号失败被吞掉的问题。
- 修复批量出口配置初始化失败可能阻断普通签到页加载的问题。

### Security

- 出口分组不探测、不保存、不展示真实公网 IP；分组 key 使用持久随机 salt 的加盐 HMAC 摘要。
- 普通用户不接收出口标签、endpoint、分组键或新增实验快照细节；agent 输出不包含标签原文、endpoint、代理认证材料或账号秘密。
- 批量导出 YAML 仍只在请求内存中解析；导入响应和审计不包含 YAML 原文或凭据秘密。

## v0.13.0 - 2026-12-30

按账号与签到模块配置代理出口；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包（不含 `plus/`），不重新发布插件或 full 包；代理路由在宿主 `http_json` capability 层完成，已部署 reference 插件 artifact 不需要随本次宿主升级重发或替换。数据库 schema 升级为 v10（新增 `proxies` 与 `account_proxy_assignments`），启动时自动迁移。升级前必须备份数据库，回滚需同时回滚二进制与数据库备份。

`main` 中的 `bbs-mainline` reference 插件源码已为 1.2.0（B 行为模型），但本次宿主 release 不包含也不发布该插件 artifact；是否独立发布插件 release 是单独授权事项，不是启用代理功能的前提。

### Added

- 管理员代理池：支持 `http`/`https`/`socks5`/`socks5h` 代理的新增、编辑、启停、删除和连通性测试；测试使用无凭据的米游社/米哈游只读接口，限流并记录审计。
- 账号网络出口配置：米游社社区签到与国服游戏签到可分别选择系统默认、严格直连或指定代理；普通用户只能选择管理员已维护的代理。
- 代理失败策略：显式代理默认在代理连接建立阶段失败时回退严格直连，也可按账号/模块改为 `fail_closed`；连接建立后的失败不重放写请求。
- `session_prep` 网络作用域已在 schema 与 runner 中预留；第一版不开放单独配置，凭据补齐自动跟随首个启用签到模块。
- builtin 与签到插件的 `http_json` capability 都按模块使用对应网络出口；验证码恢复服务端 phase 1/2 使用社区签到代理配置。
- 运行明细新增非秘密 `network` 观测字段，可查看本次各作用域的 mode、来源、代理显示名和是否发生预派发回退。
- 新增 `proxy_invalid` 与 `proxy_unavailable` 操作指引，区分代理配置无效和 fail-closed 代理不可用。

### Fixed

- 账号创建/更新与代理绑定写入改为同一数据库事务，避免并发或约束失败时留下半配置账号/半保存修改。
- 修复动态任务 schema 异步加载后默认社区板块勾选被清空，导致新账号表单误报“请至少勾选一个社区板块”的问题。

### Security

- 代理密码使用既有 `enc:v1:` 秘密信封加密落库，API、审计、run summary、插件调试 transcript 和测试结果不回显密码；代理用户名/密码的原始与 URL userinfo 编码形态均纳入脱敏材料。
- 普通用户代理选项只暴露 id、显示名、启用状态和最近测试状态，不暴露代理端点或认证材料；代理 host/port/username 仅管理员可见。
- 显式代理缺失、停用或配置无效时直接失败且不发出签到网络请求，不静默降级直连。

### Known limitations

- 代理连通性测试只证明代理到上游 HTTP 层可达，不证明账号凭据有效、签到会成功或风控会通过。
- `fallback_direct` 一旦触发会暴露服务器原出口 IP；需要避免混合出口时应选择 `fail_closed`。
- 第一版不开放 `session_prep` 独立选择；如需单独控制凭据补齐出口，需要后续产品变更。

## v0.12.0 - 2026-12-21

BBS 社区签到硬 1034 的人机协作验证码恢复；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包（不含 `plus/`），不重新发布插件或 full 包。数据库 schema 升级为 v8+v9（新增 `captcha_recoveries` 表、`notification_settings.public_base_url`、审计详情双层列），启动时自动迁移，升级前必须备份数据库，回滚需同时回滚二进制与数据库备份。`bbs-mainline` 插件源码升级为 1.1.0（契约加法演进，见 PLUGIN_CONTRACT §6.6），`game-cn-mainline` 因共享 `pluginapi` ABI 变化同步提升为 1.0.2（无行为变化）；两个 reference 插件的独立 release 需另行授权发布，未发布前已部署旧版 reference 插件的签到功能不受影响，但恢复执行只有 builtin 实现与支持两阶段交互契约的插件可用。

### Added

- 验证码恢复邮件链路：captcha 通知邮件携带一次性恢复链接（fragment 密钥、24h 有效、发送时才生成明文），用户免密进入专属恢复页完成 Geetest 真人验证，服务端两阶段非阻塞完成签到恢复；恢复会话 2 小时、窄权限、误刷新/误关闭可在同一浏览器继续。
- 恢复页面 `/recover/<id>`：Geetest v3 组件集成、v4 形态检测与保守降级、挑战刷新（最多 3 次）、验证提交、状态轮询、重发邮件入口（邮件只发往注册邮箱，最多 3 次）。
- 恢复执行：builtin 与 bbs-mainline 插件均实现两阶段协议（重试 signIn -> 1034 才创建挑战；verifyVerification + x-rpc-challenge 重试 + readback 归因）；写入证据分级 `write_accepted`/`write_confirmed`。
- 管理端通知设置新增 `public_base_url` 配置项；未配置时通知邮件不含恢复链接。
- 审计详情拆分为两层：通知设置成功保存在普通行为审计中记录 `public_base_url_present/configured/changed` 布尔状态；新增显式授权的 `audit_logs_privileged` agent 日志类型，可读取白名单非秘密配置 `public_base_url` 的规范化 before/after，用于排查恢复链接公开地址错配。数据库 schema 升级为 v9。
- 操作指引：captcha 场景文案优先引导恢复链接，保留官方 App 手动验证兜底。

### Fixed

- 通知邮件改为 `multipart/alternative`（纯文本 + HTML），验证码恢复链接等 URL 可在邮件客户端渲染为可点击超链接，同时保留纯文本兜底。
- 修复恢复页 Geetest v3 组件无法显示的问题：改用仍可用的版本化 `gt.0.5.0.js`，不再使用对 `appendTo` 无效的 `bind` 隐形模式，并补齐 Geetest 样式与备用域名所需的 CSP 放行。
- 修复恢复到达终态后恢复页必然误显“链接已失效或已被使用”的问题：恢复会话原来只在 `active` 状态有效，进入 success/failed/superseded 终态瞬间轮询即失去认证，用户不可能看到签到成功结果，且被误导点击对终态恢复必然静默空操作的重发邮件；现按 CR-0003 批准的会话能力（含“查看最终结果”）保持终态只读可读，终态写操作仍全部拒绝。
- 恢复页验证码组件加载期间新增“验证码组件加载中，请稍候…”占位与提示，避免秒级加载被误认为页面卡死而反复重启恢复、浪费挑战刷新次数；superseded 终态明确提示使用最新邮件中的链接，不再显示必然空操作的重发按钮；重发应答补注到达延迟与 10 分钟限流说明。

### Security

- bootstrap 密钥一次性、至少 128 bit、服务端只存哈希、兑换即作废、10 次失败尝试后作废；恢复会话为 `HttpOnly; Secure; SameSite=Lax` 窄权限 cookie，不进入正常 WebUI 会话体系，不能访问任何账号管理或凭据接口。
- 验证材料（validate/seccode 等）按秘密级脱敏：终态即清除，不落 run 日志、邮件、审计或 API 响应；浏览器任何时刻不接触 Cookie/SToken。
- 恢复页 CSP 限定 Geetest 必需源、禁止 iframe 嵌入；兑换/启动/提交/重发全部限流并写审计。
- `audit_logs_privileged` 必须单独显式勾选，不随“全部常规类型”授权，既有 token 不自动获得；普通 `audit_logs` 仍只暴露 `detail_json_safe` 布尔状态。`detail_json_privileged` 不是秘密通道，SMTP 密码、Cookie/SToken/Token、加密密钥和日志 token 等秘密不得写入。

### Known limitations

- Geetest v4 形态（`captcha_id` 无 `gt` 响应）当前保守失败并引导官方 App；v4 链路未验证前不猜测实现。
- 2026-12-21 已在生产完成一次真实恢复链路端到端验证（captcha 邮件 → 恢复链接 → Geetest 真人验证 → 签到 write_confirmed），但混合链路（服务端业务请求 + 用户浏览器真人验证）的普遍风控通过率仍需持续观察，不承诺降低风控。
- 仅限 BBS 社区签到硬 1034；游戏签到验证码与其他场景不在范围内。
- solver/打码集成与 `direct_network` 仍是明确非目标。

## v0.11.0 - 2026-12-14

agent 日志观测与显式调试授权增强；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包，不重新发布插件或 full 包；插件 artifact 与 v0.10.0 相同（`bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1），已部署 v0.10.0 的管理员只需替换宿主（含 `static/`）。无数据库 schema 变化。

### Added

- agent 日志接口新增 `plugin_observations` 与 `plugin_debug_transcripts` 两种显式授权类型，并新增 `run_id` 精确查询参数（D-0031）。
- `plugin_observations` 从既有插件 transcript 派生日常运维投影，包含插件日志摘要、capability 摘要、设备/fp 存在性、挑战/任务白名单事实和 `signin_evidence`；用于保守区分真实写通过、写被接受、已签假绿、验证码/风控、写拒绝、凭据失效、混合结果和证据不足，不要求修改插件或重新执行签到。
- `plugin_debug_transcripts` 面向管理员显式授权的开发排查 token，返回已存储 transcript 中除凭据秘密外的原始协议字段（可含上游 body、设备 ID/fp、gt/challenge）；包含该类型时单次最多返回 20 条。
- 管理端日志令牌表单新增两种类型选项；“全部常规类型”不会自动勾选高风险调试 transcript。

### Security

- `plugin_debug_transcripts` 必须单独显式勾选，不随“全部常规类型”隐式授权；Cookie/SToken/LToken/ticket/云游戏 token/SMTP 密码/加密密钥/日志 token 等凭据秘密在输出前继续 redacted。既有 token 不自动获得新增类型。

### Known limitations

- 未连接真实米哈游服务器，未用生产历史 transcript 校准投影；`signin_evidence` 是只读保守分类，部署后如需复核应由管理员签发窄范围 debug token 抽查。
- `plugin_debug_transcripts` 属高风险授权，可能包含上游 body、设备 ID/fp、gt/challenge 和账号相关标识；有效期、次数和日期范围由管理员按排查任务显式把控。
- 自动 tag/release/CD 流水线仍未批准。

## v0.10.0 - 2026-12-11

管理端可观测性与文档定位修正；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包，不重新发布插件或 full 包；插件 artifact 与 v0.9.1 相同（`bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1），已部署 v0.9.x 的管理员只需替换宿主（含 `static/`）。无数据库 schema 变化。

### Added

- 管理端审计日志 API 支持按日期、操作者、动作关键词、查询/登录噪声开关和服务端分页筛选；通知发送记录 API 支持按日期、签到账号、事件类型、投递状态和服务端分页筛选。响应主体仍保持数组兼容，新增 `X-Total-Count`/`X-Limit`/`X-Offset` 分页头（D-0030）。
- 管理员手动发送测试邮件和手动日报时，成功或失败尝试都会写入通知发送记录，事件类型分别为 `test`/`digest`（D-0030）。
- 管理页新增顶部锚点导航，便于在长页面中跳转通知设置、登录用户、插件、日志令牌、公告、调度、审计和通知记录。

### Changed

- README 重写为当前项目定位：起初参考上游 Python 社区项目、现在独立演进的熟人社群签到管理平台；明确列出插件化、账号级 canary、agent 运维等独立能力，也诚实标明继承/参考自上游的协议和兼容语义。
- 登录用户日常列表只显示未归档用户；归档用户移到默认折叠的只读查看面板。每个用户的四项操作收纳为单行“操作”菜单，避免不规则两行按钮簇。
- 用户行为审计和通知发送记录默认只显示当天数据；显式切换“全部历史”后取消日期限制并分页浏览。审计摘要和长错误文本改为紧凑折叠展示。

### Fixed

- 管理端通知发送记录现在由后端填充 `account_display_name`，账号列不再长期为空。
- 修复手动日报按钮未提交 recipient、导致无法触发后端发送/记录路径的问题；测试邮件和手动日报失败后会刷新通知记录。
- 修复 `styles.css` 使用但未定义的 `--line` CSS 变量，并更新静态资源 cache-buster，避免浏览器继续使用旧 JS/CSS。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实外部 SMTP 投递验证；测试邮件/手动日报的成功路径使用本机 fake SMTP server 验证发送和入册链路，不代表真实外部邮箱最终送达。
- 自动 tag/release/CD 流水线仍未批准。

## v0.9.1 - 2026-12-11

日志令牌表单 UI 遗漏修复；面向线上试运行环境发布，稳定性不做保障。本次提供宿主-only 包与 full 包；插件 artifact 与 v0.9.0 相同，已部署 v0.9.0 的管理员只需替换宿主（含 `static/`）。无数据库 schema 变化。

### Fixed

- 修复 v0.9.0 遗漏：管理员设置页日志令牌表单的类型复选框为硬编码 HTML，未包含 `plugin_diagnostics`，导致管理员无法勾选授权该类型（后端 scope 强制正确，旧令牌按设计不溯及）；同时补齐类型中文标签，并将「smoke 必须枚举功能涉及的全部 UI 表面、表单类功能须真实提交并走通下游」写入 DEVELOPMENT 规则。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。
- 自动 tag/release/CD 流水线仍未批准。

## v0.9.0 - 2026-12-11

插件诊断链结构化修复；面向线上试运行环境发布，稳定性不做保障。本次提供宿主-only 包与 full 包；插件 artifact 与 v0.8.1 相同（`bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1），已部署 v0.8.x 的管理员只需替换宿主。数据库自动迁移至 schema v7。

### Added

- 插件诊断链结构化修复（D-0029）：`run_plugin_debug` 持久化 `runtime_error` 失败详情（schema v7，写入前按账号秘密脱敏）；插件运行失败写一行脱敏日志到服务 stdout（journalctl 可见）；管理员 WebUI 运行详情醒目展示失败原因；诊断写入失败不再静默吞掉。
- agent 日志接口新增可选类型 `plugin_diagnostics`：暴露 runtime_error/stderr 摘录等脱敏诊断子集，不含 transcript；需管理员在 token 上显式授权。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。
- `plugin_diagnostics` 类型只对新创建的日志访问令牌可选授权；既有 token 不自动获得该类型。
- 自动 tag/release/CD 流水线仍未批准。

## v0.8.1 - 2026-12-11

外部插件 spawn 路径热修复；面向线上试运行环境发布，稳定性不做保障。本次提供宿主-only 包与 full 包；插件 artifact 与 v0.8.0 相同（`bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1），已部署 v0.8.0 full 包的管理员只需替换宿主。

### Fixed

- 修复默认 `MHY_PLUGIN_ROOT=./plus`（相对路径）下外部插件必败的问题：扫描在宿主进程内相对宿主 cwd 解析正常，但执行时子进程 cwd 被设为 /tmp 临时目录，`os/exec` 相对该目录解析相对可执行路径，导致 fork/exec 瞬间失败。该 bug 自插件化引入起即存在，使用默认相对插件根的部署中外部插件从未成功启动过；`LoadPackage` 现在统一返回绝对路径。已自行配置绝对路径 `MHY_PLUGIN_ROOT` 的部署不受影响。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。
- 插件运行失败的诊断链缺陷（RuntimeError 未持久化、agent 日志 API 不暴露诊断）仍在修复中，本次不包含。
- 自动 tag/release/CD 流水线仍未批准。

## v0.8.0 - 2026-12-11

插件传输协议纠错与契约 v2 里程碑；面向线上试运行环境发布，稳定性不做保障。**本次为 full 里程碑发布**：同时提供宿主-only 包与 full 包，full 包携带 `bbs-mainline` 1.0.2 和 `game-cn-mainline` 1.0.1。

### Breaking

- 插件契约提升为 v2，新宿主明确拒绝执行 v1 插件 artifact（D-0028）。升级宿主必须同时部署 v2 插件包，并在 WebUI 重新扫描、显式选择；仍指向 v1 插件的选择会 fail closed，不会静默回退 builtin。首次部署或插件基线整体升级建议使用 full 包，避免漏装。
- 插件传输/运行资源上限从写死的协议常量改为宿主部署配置：`MHY_PLUGIN_MAX_MESSAGE_BYTES`、`MHY_PLUGIN_STDOUT_BYTES`、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`、`MHY_PLUGIN_MAX_LOG_BYTES`、`MHY_PLUGIN_RUN_SECONDS_CAP`。默认值与原保护量级相当，无自定义需求时不需要修改 `.env`；宿主启动会校验配置一致性，无效配置拒绝启动。

### Fixed

- 修复较大上游 JSON 响应经 `http_json` 返回时因 `body_text`/`body_json` 重复编码超过固定 NDJSON 上限，宿主误报 `write capability response: message too large` 并把 `bbs-mainline` 判为 `plugin_runtime` 的问题。插件契约 v2 移除重复传输的 `body_json`，配置范围内的上游响应必须完整穿过内部协议，不再靠截断适配帧大小。
- `bbs-mainline` 帖子列表只请求实际需要的 5 条而不是固定 20 条，降低不必要响应体积；插件版本提升为 1.0.2。`game-cn-mainline` 因共享 `pluginapi` ABI 变化提升为 1.0.1。该修复只解决插件运行时可靠性，不声称改变米游社风控/验证码结果。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。
- 本次不发布插件独立包；使用宿主-only 包升级时需要手动放置 v2 插件或改用 full 包。
- 自动 tag/release/CD 流水线仍未批准。

## v0.7.0 - 2026-12-10

Web 用户归档与运行实现可见性修正；面向线上试运行环境发布，稳定性不做保障。本次只发布宿主-only 包，不重新发布插件或 full 包。

### Added

- 管理员可在 WebUI 归档删除登录用户；归档是软删除，数据库行保留用于审计，WebUI 不提供物理删除（D-0027）。
- 归档时用户名改为带用户 id 和唯一后缀的归档名，原用户名可立即复用；归档用户不能登录、不能通过 WebUI 修改或恢复。
- session 绑定用户 id，防止原用户名复用后旧 session 继承新同名用户身份。

### Changed

- 普通用户不再接收或展示签到运行的实现细节；管理员仍可在运行详情中核验本次实际执行实现和插件 hash 摘要。
- SQLite schema 升级到 v6，为 `web_users` 增加 `archived_at`；升级前应按部署文档备份数据库。

### Fixed

- 修复账号列表凭据 badge、最近签到状态和操作按钮在窄宽度下错位的问题。

### Known limitations

- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。
- 自动 tag/release/CD 流水线仍未批准；归档用户的 WebUI 恢复能力未开放，确需恢复时应创建新用户或由 DBA 处理。

## v0.6.0 - 2026-12-10

插件分层发布与 full bundle 基线；面向线上试运行环境发布，稳定性不做保障。

### Added

- 新增 reference 插件独立发布模型：插件版本独立于宿主版本，按 `plugin/<plugin-id>/v<version>` tag/release 分发单个 Linux/amd64 插件包（D-0026）。
- 新增宿主 host-only 与 full 包的明确分层：普通宿主包不包含 `plus/`；full 包包含宿主与同一 release commit 上全部 reference 插件，本发布按要求提供 full 包。
- 新增发布 artifact 构建与复核脚本：自动发现全部 reference 插件，生成 tar、SHA-256 校验材料和 release manifest，并机器复核 host-only/full 边界、插件 hash、执行位和包内布局。
- 新增 CI 插件不可变版本检查：插件目录或共享 `pluginapi` 变化时必须提升对应插件版本，避免同名 artifact 被静默改变。

### Changed

- 发布治理明确插件修复/协议适配不再需要重发宿主；full 包只在明确指定的里程碑发布，并且必须从目标 release commit 重新构建全部最新 reference 插件（D-0026）。
- 部署说明补充插件独立包与 full 包的受信安装方式；普通宿主-only 升级不得误删既有 `plus/`，新插件放入后仍需管理员扫描、预检并显式选择。

### Known limitations

- CI 只构建并复核 artifact；自动 tag/release/CD 流水线仍未批准。
- 插件 artifact 签名、验证码 solver、国际服/云游戏/网页活动插件化仍不属于本版本。
- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。

## v0.5.0 - 2026-12-10

签到实现插件化重构批次；面向线上试运行环境发布，稳定性不做保障。

### Added

- 新增签到插件契约 v1 与宿主插件运行时：外部 Go 插件经隔离进程和 NDJSON 执行，网络访问由宿主 `http_json` capability 代理，秘密只在宿主发请求前注入，插件选择按 hash 钉住并 fail closed。
- 新增 reference `bbs-mainline` 与 `game-cn-mainline` 插件；管理员可按模块选择全局实现或账号 canary 覆盖，预检影响并回退 builtin。
- 新增账号级插件覆盖、凭据兼容三档预检和重新授权闭环；管理员可查看插件调用 transcript 与实现 hash，普通用户不接收调试细节。
- 新增 manifest `tasks` 元数据与账号任务 schema；社区板块和国服游戏开关按生效实现渲染，新增游戏可随插件包出现。

### Changed

- 签到协议 URL、salt、版本、板块和游戏元数据收敛到 profile，并为外部插件化拆分模块执行边界；签到仍保持串行执行。
- 保存账号任务配置时保留未被当前 UI/插件元数据管理的既有键，避免升级或插件切换时静默丢失配置。
- 运行摘要按模块记录 builtin 或外部插件实现 id/version/hash；运行结果与通知继续在落库/外发前统一脱敏。

### Known limitations

- 插件 artifact 签名、自动发布打包、验证码 solver、国际服/云游戏/网页活动插件化仍不属于本版本。
- 未做真实米哈游签到、真实扫码或真实 SMTP 投递验证；线上试运行不代表稳定性或生产可用性承诺。

## v0.4.0 - 2026-12-09

社区签到配置与异常操作指引批次；面向线上试运行环境发布，稳定性不做保障。

### Added

- WebUI 支持按账号勾选米游社社区签到板块，默认仅大别野；扫码添加确认后保留并保存用户已选择的签到/通知配置，不再静默重置（D-0023）。
- 账号列表的最近签到结果可展开模块明细，便于区分米游社社区签到与各游戏签到结果。
- 新增统一异常操作指引权威表：后端按结构化异常分类向 WebUI 和用户/管理员邮件输出下一步建议，覆盖验证码、凭据失效、网络失败、米游社任务列表/签到接口、游戏签到信息/频率/接口、帖子任务、角色列表和通用异常等场景（D-0024）。

### Changed

- 社区签到 captcha 的提示从泛化失败改为引导用户去官方米游社 App 手动打卡并完成人机验证，明确不要连续重试、重新扫码通常无效（D-0023）。
- 普通用户看到的是当前情况和下一步操作，不直接暴露“过程态/终态”等内部重试状态术语；混合异常只重复一次场景说明（D-0024）。
- 文档状态修正：项目当前按线上试运行定位，稳定性不做保障；试运行事实记录在项目状态文档，GitHub Release/CI 等外部状态仍以现场查询为准。

### Known limitations

- 国际服、云游戏、网页活动尚未移植。
- 社区签到 captcha 取决于米游社风控状态；本项目不接入打码服务，不能保证自动恢复。
- 完整真实联调、至少一个生产自动调度窗口观察和生产切换验收仍未完成；线上试运行不代表稳定性或生产可用性承诺。

## v0.3.0 - 2026-12-09

agent 运维能力与签到反馈批次；仍为预生产发布。

### Added

- 新增无需认证的 agent 服务发现端点 `GET /api/agent`（JSON）与 `GET /api/agent/guide.md`（Markdown），说明服务版本、token 获取方式、通用约定和每个 agent 能力的完整用法；`/api/agent` 下所有接口统一在能力注册表登记，路由与文档同源驱动，新增 agent 接口必须登记能力才会被路由（D-0022）。
- 管理员 WebUI 新增 agent 公告增删改查：公告实时出现在公开发现文档中，用于临时通知/应急提示；创建/更新时服务端拒绝高置信度秘密形状，公开输出不含发布者用户名，最多 20 条（D-0022）。
- 管理员 WebUI 可生成限时、限范围、只读的日志访问令牌，用于授权运维 agent 查询 SQLite 中的结构化日志而无需服务器权限（D-0021）。支持 1/2/12/24 小时默认有效期与自定义整小时数（最短 1 小时）、一次性或有效期内不限次数、日志类型范围和日期范围限制、列表查看与撤销。
- 新增 agent 只读日志接口 `GET /api/agent/logs`：使用 `Authorization: Bearer` token，可按一个/多个已授权类型或全部授权类型查询，并按日期范围过滤。token 明文只在创建时显示一次，服务端只保存哈希；通知邮件正文、扫码 ticket/二维码、设备 ID 和凭据内容不会进入 agent 响应。
- 管理员创建日志令牌后，WebUI 展示可整体复制的 agent 使用说明文本块（含 token、发现文档 URL、curl 示例与安全规则），便于一次性转交给运维 agent。

### Changed

- `GET /api/agent/logs` 的 `types` 参数省略时默认按 token 授权的全部类型处理，与显式 `types=all` 等价，不再返回 403（D-0022 修订 D-0021 细节）。
- 账号列表不再暴露容易误导的本地“校验”入口；后端字段检查 API 仍保留为诊断用途。手动执行入口改名为“立即签到”，UI 明确“已保存凭据”不代表凭据有效、真实签到结果会异步写入“最近签到结果”；凭据 badge 改为中性的“已存/未填”，不再用绿色对勾暗示已通过验证。
- 数据库 migration 自动新增日志访问令牌与 agent 公告表（schema v2/v3），既有数据库启动时自动升级，无需手工操作。

### Fixed

- 签到失败、验证码或凭据失效提醒的主题和正文现在包含任务级结果明细，能区分米游社社区签到与各国服游戏签到，并给出用户安全的原因摘要（如验证码、网络失败、retcode），不再只显示泛化失败提示。
- 游戏角色列表拉取的网络/API 失败现在会计入对应游戏签到失败明细并参与重试，不再被误当作“未绑定角色”而静默成功。

### Known limitations

- 国际服、云游戏、网页活动尚未移植。
- agent 日志接口只覆盖 SQLite 中已有的结构化运营记录，不覆盖 stdout/systemd journal。
- 完整真实联调和至少一个生产自动调度窗口观察仍未完成；本版本不应视为生产切换完成。

## v0.2.0 - 2026-12-06

编辑体验与扫码重新授权批次；仍为预生产发布。

### Added

- 编辑既有账号时可通过扫码重新授权：编辑表单内生成二维码，米游社 App 扫码确认后直接把国服 Cookie/SToken 加密写入当前账号，不再要求手动填写凭据（D-0018）。
- 编辑账号新增“退出编辑”按钮；存在未保存更改时弹出二次确认（确认退出/留在本页继续），切换到其他账号编辑时同样保护。
- 右上角会话标识改为显示当前登录用户名（欢迎用户/管理员 XXX），多账号场景可确认登录身份。
- 扫码确认写入凭据（含按展示名 upsert 的既有路径）现在会写审计记录。

### Changed

- 保存账号修改后停留在编辑模式并保留全部勾选与填写状态，顶部以持久横幅显性提示“对 XX 的修改已保存成功”，便于核对刚保存的配置；创建账号成功同样给出持久横幅。
- 扫码通道下拉移除服务端本就不支持的 Web 选项，避免误选后报错。
- 数据库 migration：`login_sessions` 新增 `bind_account_id` 列，既有数据库启动时自动补齐，无需手工操作。

### Known limitations

- 国际服、云游戏、网页活动尚未移植。
- 扫码确认后的真实端到端凭据回写尚未完成真人扫码验证；完整真实联调和至少一个生产自动调度窗口观察仍未完成；本版本不应视为生产切换完成。

## v0.1.0 - 2026-12-06

首个 Go 版预生产发布。

### Added

- Go v1 Web 服务、SQLite 存储、session/CSRF、账号管理和静态前端。
- App-BBS 扫码登录、legacy YAML Web 批量导入、米游社/国服游戏签到链路。
- 串行 runner、SMTP 通知首版、自动调度与 retry 首版。
- 每个账号独立展示下一次自动执行时间，前端按 UTC+8 秒级显示。

### Governance

- 建立 Go 重写项目的文档治理、CI、release 流程与实施基线。
- 添加 MIT License，并记录公开仓库与 `main` 保护决策。

### Known limitations

- 国际服、云游戏、网页活动尚未移植。
- 完整真实联调和至少一个生产自动调度窗口观察仍未完成；本版本不应视为生产切换完成。
