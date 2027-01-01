# 安全说明

## 项目处理的敏感资产

- 米游社 Cookie / CookieToken / LToken；
- SToken、stuid、mid；
- 云游戏 `x-rpc-combo_token`（即使第一版暂不执行云游戏，导入功能仍可能接触该类秘密）；
- SMTP 用户名、密码或授权码；
- 代理认证用户名/密码（代理密码按秘密处理；代理 host/port 与内部出口拓扑也应视为受限运维元数据）；
- `MHY_SECRET_KEY` / `MHY_SECRET_KEY_RING` / session 签名密钥；
- 日志访问令牌明文（agent 只读日志令牌）；
- 用户邮箱、UID、签到状态、审计日志、通知邮件正文和结构化运营日志。

这些凭据本质上等价于账号会话或邮件发送能力，必须按秘密信息处理。

## 加密存储政策

- 数据库中不得保存明文 Cookie、SToken、云游戏 Token、SMTP 密码或代理密码。
- 秘密字段使用与 Python 版兼容的 `enc:v1:` + Fernet 认证加密信封。
- 主密钥通过 `MHY_SECRET_KEY` 或 `MHY_SECRET_KEY_RING` 环境变量提供。
- 只有签到执行、凭据校验、扫码绑定或发送邮件前才在内存中短时解密。
- 数据库和密钥必须分开备份、分开授权；同时拥有二者等价于拥有全部账号会话。
- 密钥丢失则历史密文不可恢复；密钥轮换必须作为有计划迁移执行。

## 禁止事项

- 不得把 `.env`、真实 Cookie、SToken、Token、SMTP 密码、数据库文件或密钥提交进仓库。
- 不得在日志、异常、邮件、API 响应、截图、commit message、issue/PR 中输出秘密值。
- 不得把 token 拼进 Git remote URL。
- 不得默认反向代理米哈游密码登录主流程。
- 不得为了让测试通过而把真实账号凭据写入自动化测试、fixture 或 CI。

## YAML 导入边界

- Web 批量导入只在请求内存中解析 YAML；服务端不得写临时明文 YAML。
- 导入响应、页面提示和审计日志只允许包含文件名、展示名、账号 ID、动作和警告等元数据，不得包含 YAML 原文或秘密值。
- YAML 解析失败必须返回通用错误，不得回显可能包含秘密的 YAML 片段。
- 覆盖同名账号必须由用户显式确认；该操作是替换语义。

## 扫码与签到执行边界

- 扫码登录只保留已验证的 App-BBS 通道。
- 扫码凭据入库前必须加密；API 只回显字段存在状态，不回显秘密值。
- 第一版默认串行执行签到；即使 Go 版没有 Python legacy 全局配置限制，未经单独评审不得并发执行多个账号。
- 签到运行记录和通知邮件只保存脱敏错误摘要，不保存完整 Cookie/Token 或完整请求头。

## 代理出口边界（D-0035）

- 代理池只能由管理员维护；普通用户只接收代理 id、显示名、启用状态和最近测试状态，不接收 scheme/host/port/username、`has_password`、password 或任何认证细节。
- 代理密码只在签到执行或管理员显式连通性测试前于内存中短时解密；连接错误、测试结果、run summary、审计、插件调试 transcript、日志和 API 响应必须同时覆盖原始与 URL userinfo 编码形态的用户名/密码脱敏。
- 管理员代理列表可以显示端点和认证用户名，因为管理员本就是代理池信任边界内的操作者；这些字段不得进入普通用户选项、公开 agent 文档或审计详情。
- `fallback_direct` 是用户可见的可用性优先策略：只有代理连接建立阶段失败才允许回退严格直连。该回退会让本次后续请求暴露服务器原出口 IP；需要避免混合出口时必须由用户选择 `fail_closed`。
- 显式代理缺失、停用或配置无效时不得“尽力直连”；对应模块必须 fail closed 为 `proxy_invalid` 且不发出签到网络请求。
- 代理连通性测试访问真实米游社/米哈游只读接口但不携带账号 Cookie/SToken；测试结果只说明代理到上游 HTTP 层可达，不代表凭据有效或风控可通过。

## 出口分组与实验观测边界（D-0036）

- 出口组标签、代理 endpoint、内部出口拓扑和分组成员关系属于受限运维元数据；只有管理员管理面可以展示标签原文或 endpoint，普通用户 API/页面不得输出这些信息。
- 系统不探测、不保存、不展示真实公网出口 IP；分组只是根据 system/direct/代理配置与管理员声明推导的实验分组，不等于真实 IP 证明。
- 分组 key 使用 `runtime_state` 中持久随机 salt 的加盐 HMAC 摘要，禁止回到无盐 digest；该 key 只用于跨天关联同一配置组，不是访问控制凭证。salt 与数据库一样应按敏感运维材料保护。
- 普通用户 `summary.network` 只保留既有白名单字段，不接收 `network.run`、组类型/组键、出口标签、endpoint 或新增实验快照细节。admin 与显式授权 agent 通道可以读取完整快照，但仍不得包含代理密码、Cookie/SToken/Token 或任何凭据明文/密文。
- agent `schedule_jobs` additive metadata 只允许输出 pseudonymous group key、组内序号、计划间隔、微扰和 censored 标记；不得输出标签原文、endpoint、代理认证材料或账号秘密。
- `proxy.update` 审计只记录 endpoint/标签是否变化和 surrogate key，不记录原始标签、host、port、用户名或密码。批量出口配置审计只记录账号、模块、mode、failure_policy 与 surrogate key，不记录 endpoint 或认证材料。

## 日志访问令牌边界

- 日志访问令牌明文等价于受限日志读取能力，必须按秘密信息处理；不得放入 URL、issue/PR、截图、commit message、公开日志或不受信任的 agent 上下文。
- 服务端只保存 token 的 SHA-256 哈希和短前缀；完整明文只在创建响应和创建后的管理员页面中出现一次，刷新或再次进入后不可恢复。
- 生产环境只能通过 HTTPS 以 `Authorization: Bearer` 使用 token；不得把 token 作为 query parameter、cookie 或表单字段传输。
- 签发时应按任务选择最小日志类型、最小日期范围、最短可用有效期和一次性/不限次数模式；自定义有效期没有硬编码上限，管理员对高风险授权的持续时间和撤销时机负责。通用“全部常规类型 + 全部日期 + 不限次数”只适合明确需要的排障。
- agent 日志接口不提供写操作，但会记录使用次数、最近使用 IP 并写审计；管理员发现误发或泄露后应立即在 WebUI 撤销对应 token。
- 常规 agent 响应不得包含通知邮件 subject/body、扫码 ticket、二维码 URL、设备 ID、Cookie/SToken/Token/SMTP 密码或任何凭据密文/明文；`plugin_observations` 只提供投影事实和哈希，不提供设备 ID/fp/gt/challenge 原值或上游 body 原文。
- `audit_logs_privileged` 是管理员单独显式授权的高权限审计详情类型，可在普通审计布尔状态之外返回白名单非秘密配置原值（当前仅 `public_base_url` 的规范化前后值），用于排查配置错写。它不是凭据秘密通道：Cookie/SToken/LToken/ticket/云游戏 token/SMTP 密码/加密密钥/日志 token、邮箱密码和其他秘密仍不得进入 `detail_json_privileged` 或 agent 响应；该类型必须单独勾选，不随“全部常规类型”自动授权。
- `plugin_debug_transcripts` 是管理员单独显式授权的高风险调试类型，可包含 transcript 中除凭据秘密外的原始协议字段（包括上游 body、设备 ID/fp、gt/challenge、挑战材料和账号相关内容/标识）；Cookie/SToken/LToken/ticket/云游戏 token/SMTP 密码/加密密钥/日志 token 等凭据秘密仍不得输出。该类型必须单独勾选，不随“全部常规类型”自动授权；不含秘密值的秘密引用占位符可为判断注入形状而保留。

## agent 发现文档与公告边界

- `GET /api/agent` 与 `GET /api/agent/guide.md` 是无需认证的公开端点，只提供接口使用说明与管理员公告；不得包含运营记录、token 元数据、可登录用户名或任何秘密。
- 文档中的示例一律使用 `<token>` 占位符；管理员创建令牌后页面中一次性显示的“agent 使用说明”文本块包含真实 token，整块按秘密信息处理，只能通过受信任渠道转交。
- agent 公告内容公开：管理员不得写入 Cookie、token、密码、密钥或私密配置；服务端在创建/更新时拒绝高置信度秘密形状，但这只是纵深防御，不替代管理员自律。

## 验证码恢复链接与会话边界（CR-0003）

- 恢复邮件链接形态为 `https://server/recover/<recovery-id>#k=<一次性随机密钥>`：密钥至少 128 bit，置于 URL fragment，不随 HTTP 请求发送到服务端，不进入 access log、Referer 或浏览器历史的服务端可见部分。
- 服务端只保存 bootstrap 密钥与会话 token 的 SHA-256 哈希；明文密钥只出现在实际发出的邮件正文中，不落库、不进日志、不进审计。
- bootstrap 密钥一次性：用户显式点击确认后经 POST 兑换，兑换即作废；数据库记录的密钥哈希只用于那一次比对。连续 10 次兑换失败后密钥作废。
- 恢复会话是 `bbs_1034_recovery` 用途的窄权限会话，不是 WebUI 登录态：只能查询本次恢复状态、启动恢复、提交验证结果；不能查看账号列表、日志、通知设置或任何凭据材料，不能修改任何配置。cookie 为 `HttpOnly; Secure; SameSite=Lax`，path 限定 `/recover`，绝对有效期 2 小时。
- 恢复 API 写操作要求会话级 CSRF token；兑换、启动、提交、重发均按 IP/恢复维度限流。
- 验证材料（Geetest `validate`/`seccode`/`captcha_output`/`pass_token`）按秘密级处理：只允许在恢复执行所需的内存与数据库 resolution 暂存中存在，终态后立即清除；不得出现在 run 日志、通知邮件、审计详情或 API 响应中。
- 浏览器页面任何时刻不接触 Cookie、SToken 或业务签名材料：挑战创建、验证提交、签到重试全部在服务端以既有凭据完成。
- 重发恢复邮件不需要会话，但邮件只发往账号注册邮箱；重发会作废旧会话、旧密钥与未消耗的挑战材料，此后到达的旧执行结果由 stale-run 防护丢弃。
- 恢复页面 CSP 仅放行自身与官方 Geetest 组件必需的 `geetest.com` / `geevisit.com` 脚本、API、图片、样式、字体和 frame 源，禁止被 iframe 嵌入，`Cache-Control: no-store`。

## 部署建议

- 生产环境必须配置 `MHY_SECRET_KEY` 和强初始管理员密码。
- 使用 nginx 反向代理 HTTPS 暴露服务；session cookie 在生产模式标记为 HTTPS only。
- 仅向熟人社群开放，必要时增加 IP allowlist、VPN 或反向代理认证。
- 定期更换管理员/用户密码和 SMTP 授权码。
- 服务器磁盘、数据库备份和密钥备份都应限制访问。

## 泄漏响应

如果怀疑 Cookie/SToken/Token、SMTP 密码或密钥泄露：

1. 立即停止服务或禁用受影响账号。
2. 让用户在米哈游/HoYoLAB 侧重新登录或重置会话。
3. 轮换 `MHY_SECRET_KEY`；旧密文需要重新录入或执行有计划的密钥轮换迁移。
4. 更换 SMTP 授权码和后台登录密码。
5. 撤销可能泄露的日志访问令牌，并按需要重新签发更窄范围的新令牌。
6. 检查审计日志、运行记录、服务器访问日志和仓库历史。

## 插件化下的凭据进程边界（D-0025，2026-12-10）

批准演进：秘密明文仍只在宿主服务进程内存短时存在；插件进程**不含**秘密明文——插件以不透明秘密引用标记引用凭据（语法权威 PLUGIN_CONTRACT），宿主在代理发出 HTTP 请求前于内存中注入。插件子进程不继承宿主环境变量，输出按受众分层脱敏后落库/外发。插件是可信代码而非沙箱：受信分发 + hash 钉住 + fail closed 为控制前提，残余风险已录 D-0025。
