# 测试计划

## 测试原则

- 安全关键行为必须有自动化测试：加密落库、API 不回显秘密、SMTP 密码加密、CSRF、通知脱敏。
- 不使用真实米哈游账号做默认自动化测试；真实扫码/签到验证只能作为人工 smoke test。
- 失败通知测试不得连接真实邮件服务器。
- Python 版 pytest 套件是行为参照，不是直接运行依赖；Go 版需要用测试向量和 Go test 锁定语义。
- 第一版签到位移只覆盖米游社社区签到和国服游戏签到；延期模块不得被误报为已执行。

## 阶段 0：测试向量

先用 Python 参照实现生成并固定以下测试向量：

| 编号 | 场景 | 关键断言 |
|---|---|---|
| T-0001 | Fernet 单密钥加密/解密 | Go 解密 Python token；Go 加密结果可被 Python 解密；格式为 0x80 + timestamp + IV + ciphertext + HMAC |
| T-0002 | Fernet key ring | 加密永远使用第一个 key；旧 key 密文仍可解密 |
| T-0003 | PBKDF2 密码哈希 | `pbkdf2_sha256$210000$salt_hex$digest_hex` 与 Python 样例一致 |
| T-0004 | Cookie alias 同步与排序 | `_v2` 别名同步、 `_COOKIE_ORDER` 顺序和末尾分号语义一致 |
| T-0005 | DS 签名 | web/x6/passport 三类 salt、body/query 字节和时间戳/nonce 固定时输出一致 |
| T-0006 | passport exchange 请求体 | JSON key 顺序、字节内容、DS header 与参照一致 |
| T-0007 | 调度分钟格 | 同一日期/波次/账号集合得到相同伪随机顺序；分钟格唯一且在窗口内 |
| T-0008 | 通知文案 | 用户简版/管理员详版分层、任务级结果明细，且不包含秘密值 |

## 阶段 0 向量产物

阶段 0 向量已固定在 [testvectors/README.md](../testvectors/README.md)；生成脚本为 `scripts/generate_test_vectors.py`。Go 测试必须读取这些 JSON 作为只读兼容性输入。

## 自动化测试范围

### 1. crypto/security

- `enc:v1:` 信封校验；
- 错误 key 解密失败；
- key ring 解密旧 key；
- 输出脱敏；
- session 签名、CSRF 常时间比较。

### 2. store/repository

- SQLite schema 创建与幂等 migration；
- 读取 Python 版 schema fixture；
- 账号凭据加密落库；
- 展示名唯一性语义；
- 凭据编辑显式确认；
- 云游戏 Token 状态能存储但第一版不执行云游戏。

### 3. Web API

- 未登录不可访问账号 API；
- 普通用户不可访问管理员 API；
- CSRF 缺失不可写；
- 账号 CRUD、运行记录、审计、通知设置的语义兼容；
- 422/400/403 等错误状态码满足前端依赖，不要求 FastAPI 错误 body 字节级一致。

### 4. YAML 批量导入

- 需要登录和 CSRF；
- 每批最多 50 个文件、单个文件最大 256 KiB UTF-8；
- 服务端按提交顺序逐项处理，单项失败不阻止后续项；
- 默认拒绝同名覆盖，显式确认后按替换语义更新；
- API 响应和审计日志不包含 YAML 原文、Cookie、SToken 或 Token；
- YAML 解析错误不回显原文片段；
- 国际服/云游戏/网页活动配置被导入或警告的语义必须明确测试，不得表现为已支持执行。

### 5. 扫码登录

- QR 创建/确认状态解析；
- App-BBS 产品身份使用 `bll8iq97cem8` / client_type `2` / `bbs_cn`，但走 app endpoint；
- SToken V2 exchange 补齐 LToken/CookieToken；
- 确认后自动建号且不 echo secret；
- 不实现旧 HYPContainer `flow=app` 和 Web flow。

### 6. 签到 runtime

- 米游社社区任务HTTP 请求、重试、随机 sleep 注入点；
- 国服游戏签到请求、DS 签名、cookie header；
- 凭据刷新回写；
- `StokenError`/`CookieError` 破坏性占位符不覆盖 Web 凭据；
- 触发验证码时产生结构化 captcha 状态；
- 不使用真实服务器做默认测试，外部 HTTP 全部可注入/fake。

### 7. runner/scheduler/notifier

- runner 单 worker 串行；
- 手动/调度触发写 run_records；
- run_records.summary_json 保留 task_results；用户/管理员通知包含任务级结果明细与用户安全原因，不向用户邮件倾倒内部日志；
- 第一波 04:30-06:00 持久化规划且不重复规划；
- failure/partial 自动安排一次 06:30-08:30 重试；
- credential_expired/captcha 不重试；
- 重试成功不发送第一波失败通知；
- 签到事件邮件最早 08:45 后投递，最多每分钟一封；
- 管理员每日摘要只在邮件窗口后排队一次。

### 8. 日志访问令牌

- 管理员创建/列表/撤销必须要求管理员 session；创建和撤销必须要求 CSRF。
- token 明文只在创建响应出现；列表、审计和 agent 响应不得包含完整 token 或 token hash。
- 有效期至少 1 小时；过期、撤销、未知 token 返回 401；自定义超过 24 小时的正整数有效期仍允许创建，不新增硬上限。
- 一次性 token 第一次成功查询后次数用尽，第二次返回 401；不限次数 token 在有效期内可重复查询。
- 未授权日志类型和超出授权日期范围返回 403，且不消耗使用次数。
- `types` 支持逗号分隔多类型和 `all`；省略 `types` 时默认按 token 授权的全部类型处理，且不得放大到未授权类型；常规类型 `limit` 限制在 1-500，包含 `plugin_debug_transcripts` 时显式 limit 限制在 1-20，未显式指定时默认降为 20。
- `run_id` 只支持 run_records 与插件诊断/观测/transcript 类型，非法值或不支持类型返回 422 且不消耗次数。
- 日期范围按调度时区转换为 UTC 边界，起止日期闭区间；边界前后的记录必须准确包含/排除。
- 常规 agent 响应不得包含通知邮件 subject/body、扫码 ticket、二维码 URL、设备 ID、凭据明文/密文或完整日志 token。
- `plugin_observations` 不输出设备 ID/fp/gt/challenge 原值、上游 body 原文或请求/响应头原文；`signin_evidence` 对预查未签→写成功→回读已签、已签 retcode、预查已签、1034/aigis、写拒绝、任务推断、无写尝试、多板块混合和证据不足给出保守分类。
- `plugin_debug_transcripts` 只允许显式授权 token 查询；响应可保留上游 body、设备 ID/fp、gt/challenge 等原始协议字段，但 canary Cookie/SToken/LToken/ticket/凭据密文/完整日志 token 必须被 redacted，秘密引用占位符应保留以便判断注入形状。
- 管理端“全部常规类型”不得自动勾选 `plugin_debug_transcripts`；该类型必须单独勾选，且创建后的使用说明应包含高风险提示。
- 浏览器 smoke test 覆盖管理员登录、令牌表单控件、两种新增类型 checkbox、全部常规类型不误选 debug 类型、一次性令牌生成、首次/二次 agent 查询和列表状态更新；表单类流程必须真实提交并用生成 token 实际调用对应 agent API。

### 9. agent 服务发现文档与公告

- `GET /api/agent` 与 `GET /api/agent/guide.md` 无需认证即可访问；响应 `Cache-Control: no-store`；非 GET 方法返回 405。
- 发现文档包含服务名、与 `VERSION` 同步的版本、认证获取方式、通用约定和全部已登记能力；`logs.query` 必须包含参数/错误/示例/边界文档。
- 能力登记质量机器强制：每个能力必须有 id/name/summary/method/path/auth/success 文档，path 必须在 `/api/agent` 命名空间内，示例不得包含真实形状 token；每个已登记能力的 path 必须真实可路由（不返回 404）。
- 发现文档和示例中使用 `<token>` 占位符，不得出现 `mhyla_` 真实形状 token。
- 公告 CRUD 要求管理员 session；创建/更新/删除要求 CSRF 并写审计。
- 空标题/正文、超长输入返回 422；包含日志 token 明文形状、`enc:v1:`、cookie/token 赋值形状的内容被拒绝；公告超过 20 条拒绝新建。
- 公告实时出现在发现 JSON 与 Markdown 中；公开输出不含 `created_by`；删除后立即消失；无公告时 Markdown 不渲染公告章节。
- 浏览器 smoke test 覆盖管理员登录、公告创建/编辑/删除、公开发现页匿名可见公告、令牌创建后使用说明块包含发现文档 URL 与 token。

## 人工/真实环境验证

以下场景不能由普通自动化测试替代：

- 真实米游社 App-BBS 扫码闭环；
- 真实 SToken 换 LToken/CookieToken；
- 真实账号米游社社区签到和国服游戏签到；
- 真实凭据刷新回写；
- 至少一个真实每日自动调度窗口；
- 真实 SMTP 服务发送邮件；
- nginx HTTPS 反向代理后的 session cookie 行为。

## 验收证据

本地验证结果写入 [PROJECT_STATUS](PROJECT_STATUS.md)，并注明命令、时间和限制。CI 结果以 GitHub Actions 页面为准，不把“当前 CI 状态”写成仓库内静态事实。

## 插件契约测试策略（D-0025）

新增硬门槛（各阶段验收前置）：宿主契约测试（mock 插件验证消息/能力/安全策略/fail closed）、插件侧 fake-host harness、与内置实现的等价性夹具、秘密边界测试（消息流/产物无秘密明文）；明细权威 [PLUGIN_CONTRACT](PLUGIN_CONTRACT.md) §12。schema 迁移重复执行与旧库升级测试纳入 Phase 2 验收。
