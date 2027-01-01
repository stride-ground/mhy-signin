# 项目状态

## 当前快照

- 阶段：Go 服务已在线上试运行，稳定性不做保障；`main` 已包含 Phase 1–4 签到插件化重构和 v0.5.0 版本元数据。GitHub Release、CI 和实际部署状态以现场查询为准。
- 基线分支：`main`；后续所有工作必须新建短期分支。
- 主干分支：`main`。
- 本文件只记录仓库/人工控制状态和带时间戳的历史验证观察；CI、远端分支保护、open PR 等外部可变事实需要现场查询。
- 已批准方向：签到实现插件化架构（D-0025，2026-12-10）：可信外部 Go 可执行插件+宿主能力契约，权威 PLUGIN_CONTRACT/PLUGIN_PLAN/CR-0001，Phase 1–4 已合入主干，细节以合并状态和验证快照为准；
- 已批准方向：reference 插件独立 tag/release、宿主 host-only 默认发布、指定里程碑 full bundle 发布及 full 携带全部最新 reference 插件（D-0026，2026-12-10）；CI 只构建/复核 artifact，不自动 release/tag；
- 已批准方向：Go 完整替代 Python 社区版；完整 Web YAML 导入；国际服/云游戏/网页活动延后；Go 独立演进；外部 `static/`；Linux/amd64 + systemd + nginx；语义兼容；只保留 App-BBS 扫码；并行开发采用专用根目录 linked worktrees（D-0020）。
- 远端仓库 `stride-ground/mhy-signin` 已按用户批准创建并改为 public；`main` 平台保护已配置。首个治理 PR #1 已于 2026-12-06 14:33:09 UTC 合并，合并提交短 SHA `00fbc7e`。

## 外部可变事实索引

以下事实的权威在仓库外；不要把查询结果写成“当前值”并长期留在本文件，只能记录带时间的核验观察：

| 外部事实 | 权威查询入口 | 何时核对 |
|---|---|---|
| GitHub 仓库是否存在、默认分支、可见性 | GitHub 仓库页面/API | 创建远端、push、PR 前 |
| `main` 分支保护、required checks、禁止 force push/delete | GitHub branch protection API/页面 | 配置后、授权变更前 |
| open PR 状态和 review/checks | GitHub PR 页面/API | 合并前 |
| CI 运行结果 | GitHub Actions/PR Checks | 每次合并前 |
| 远端分支是否已同步 | `git ls-remote` / GitHub 页面 | push 后、同步本地前 |

## 验证快照

分支 `feat/egress-gap-experiment` 后续门禁与上线前核查观察（2027-01-01 21:06 Asia/Shanghai，notebook 本机 linked worktree，验证基线 `5d006ba`，尚未合并，未开 PR，未 push）：

- 用户在当前会话报告 CR-0005 §23 两项服务器端只读 SQLite 核查已通过：不存在显式 `session_prep` 绑定，且不存在“已停用但仍被引用”的代理。agent 未独立查看 SQL 输出；该条是用户操作结果报告，只清除这两项数据库上线前门槛，不替代真实扫码/手动签到、真实自动调度窗口、SMTP 投递、nginx session cookie、备份与回滚演练等其他部署验收。
- `CGO_ENABLED=1 go test -race ./...` 已在本机 Windows/amd64 + gcc 环境通过。首次未显式启用 CGO 的尝试按 Go 工具链预期拒绝执行（`-race requires cgo`），随后显式 `CGO_ENABLED=1` 全量通过。D-0037 已把同一 race 命令纳入 required check `validate`；实际 GitHub Actions 尚未运行，因为分支仍未 push、未开 PR。
- 已按用户授权使用 Windows Credential Manager 中 `github-yjp` 别名对应的 `stride-ground` token + HTTPS REST API 创建 GitHub issue #67（`runner.Start 队列满时遗留未执行的 running 记录`），并在创建后回读校验标题与正文一致。该 issue 跟踪 `runner.Start` queue full 幽灵 running 行后续小修；本次未 push、未开 PR、未 merge、未改 branch protection 或其他远端设置，issue #66 仍未更新。

分支 `feat/egress-gap-experiment` CR-0005 实施验证观察（2027-01-01 20:37 Asia/Shanghai，notebook 本机 linked worktree，merge-base/main `918bcb1`，验证基线 `c08b721`（本快照入账前最后一个代码与权威文档 commit），尚未合并，未开 PR，未 push）：

- 已按 CR-0005 §18 完成实施与权威文档同步：v2.4 设计/审计证据入账、`.workbuddy-ai/` 本地状态忽略、三项基线缺陷修复、schema v11 与出口分组、实验 scheduler/`planMu`/原子抢占、admin 实验设置、使用中代理保护、批量账号出口配置、import-legacy 整批原子、QR 两步启用、运行时刻出口快照、agent 分页/实验 metadata、操作菜单浮层、终审回归修复和 D-0036 approved 文档同步。全过程只做本地 commit，未 push、未开 PR、未改远端。
- 自动化验证通过：`gofmt -w .` 后 `gofmt -l .` 无输出；`go test ./...` 全部通过；`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/mhy-signin-cr0005-linux-amd64 ./cmd/mhy-signin` 通过且临时产物已删除；`node --check static/app.js` 通过；`git diff --check` 通过。验证执行时工作区干净。
- 回归覆盖重点包括：grouping/HMAC/normalize、两桶轮换与毕业边界、cutoff/censored/slot_exhausted、已开始日期冻结、scope=none、关闭实验恢复 legacy、queue full/backoff/队头不阻塞、启动崩溃清理与中断 retry、展示 LIMIT 截断回归、并发容量不越限、QR 禁用占位容量、import-legacy 原子与 `not_applied`、agent `before_id` 分页、普通用户 network 白名单和三项基线缺陷。
- 受控浏览器 smoke（本机 127.0.0.1、最新代码构建、独立临时 SQLite、假 Fernet key、假代理/假账号、无真实米哈游签到写流量）11/11 通过：实验默认关闭；超限开启失败；合法分组开启成功；分组预览/单边标签和 system-direct 重叠警示/调度 metadata/“无自动重试”可见；批量双模块配置、failure_policy 显式选择与降级警示；容量失败整批拒绝且无半批更新；使用中代理停用/删除按钮禁用并有 409 文案；关闭实验恢复 legacy；用户/代理菜单零布局变化、视口/点击/focusout/Escape/滚动/resize/z-index 通过；import-legacy non-2xx 不误渲染成功、保留内容且修正后可导入；QR PATCH 失败模态、编辑态 PATCH、in-flight/beforeunload 和同名覆盖不自动 PATCH 通过。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_commit_messages.py --git-range main..HEAD --repo . --allow-ai-attribution`、`check_agents_mutation.py --base main`、`check_git_policy.py --require-local-identity`、`check_plugin_versions.py`。
- 未覆盖/限制：未连接真实米哈游服务器，未做真实扫码/签到/真实代理/SMTP 投递；本实验能力已实现但不证明 H-IPGAP 成立或风控会降低。未运行 `go test -race`（不是 §17.2 必需项）。`python scripts/worktree.py sync/check` 是 push 前检查，本次用户明确禁止 push，故未作为 push 前置执行；今后获得 push/PR 授权前必须先按 WORKTREE 执行。上线前仍必须按 CR-0005 §23 用服务器端只读 SQLite 全表核查显式 `session_prep` 绑定和“已停用但仍被引用”代理；issue #66 远端更新仍需用户单独授权；`runner.Start` 先建行后查队列容量的问题已按 CR 登记为独立后续小修，未捆绑进本 CR。

分支 `feat/proxy-ip` 按账号与签到模块代理出口验证观察（2026-12-30 02:03 Asia/Shanghai，notebook 本机 linked worktree，基点 origin/main `57a99ac` 含 bbs-mainline B 行为模型 PR #62，尚未合并，未开 PR）：

- 本分支实施 issue #63/D-0035：schema v10 新增 `proxies` 与 `account_proxy_assignments`；管理员代理池 CRUD/启停/删除保护/连通性测试；普通用户代理选项；账号 `bbs`/`game.cn` 三态出口与失败策略；`session_prep` 架构拆分且首版派生跟随首个启用模块；runner/builtin/插件 capability/验证码恢复链路按作用域注入 HTTP client；`proxy_invalid`/`proxy_unavailable` 指引；管理端代理 UI、账号代理选择 UI、run summary `network` 非秘密观测字段。
- 安全与原子性实现要点：代理密码按 `enc:v1:` 加密落库且不回显；代理用户名/密码原始与 URL userinfo 编码形态进入脱敏材料，并传入插件调试 transcript/runtime stderr 脱敏链；普通用户选项不暴露端点/认证材料；账号创建/更新与代理绑定同事务写入；`fallback_direct` 只允许预派发代理连接建立失败时回退严格直连，且重放前用 `GetBody` 重建请求体，连接建立后失败不重放；代理缺失/停用/无效时 `proxy_invalid` 不发签到请求。
- 自动化验证通过：`go test ./...`、`go vet ./...`、`gofmt -l .` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时 Linux 产物已删除）、`node --check static/app.js`、`git diff --check`。重点回归覆盖代理 endpoint/mode/policy 校验、system/direct/proxy transport、预派发 fallback 与 post-dispatch 禁止回退、proxy RoundTripper 关闭 body 后的安全重放、session_prep 派生与显式覆盖、runner/plugin/recovery client 注入、summary 与插件 transcript 脱敏、管理员 CRUD/CSRF/限流/删除保护、普通用户选项最小披露、账号 API 校验与事务 rollback、guidance 分类。
- 受控浏览器 smoke（本机 127.0.0.1、最新构建二进制、独立临时 SQLite、假 Fernet key、headless Chrome CDP、不可达假代理 `127.0.0.1:1`、假账号凭据、无真实米哈游签到写流量）11/11 通过：管理员登录；管理员表单创建代理；列表显示端点且不显示密码；测试反馈渲染且不泄露密码；编辑回填但不回填密码；账号创建选择代理并持久化；账号 API 秘密脱敏；账号列表只显示代理名；编辑往返并更新绑定；使用中代理删除被拒且前端可见；无 `console.error` 或未捕获异常。smoke 同时确认动态任务 schema 加载后默认社区板块仍为 1 项勾选。临时二进制/数据库/浏览器 profile 已删除，无残留 `mhy-signin` 测试进程。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`；D-0035、ARCHITECTURE、SECURITY、PRD、RESEARCH、TEST_PLAN、README、CHANGELOG 已同步。`generate_test_vectors.py` 已按 guidance 维护流程执行；其随机 Fernet 向量变化与本次无关，未纳入改动。
- 未覆盖/限制：未使用真实可用代理服务器，未用真实米哈游凭据或真实签到写请求验证；管理员连通性测试 smoke 使用不可达代理，只验证 UI/API/错误反馈/脱敏链路，不证明真实代理可达或签到可成功；未验证真实验证码恢复链路经过代理；数据库 migration 仅经自动化测试覆盖，生产升级前仍必须备份并验证回滚。

分支 `feat/bbs-mainline-precheck` B 行为模型移植 bbs-mainline 验证观察（2026-12-26 06:55 Asia/Shanghai，notebook 本机 linked worktree，基点 origin/main `3934416` 含归档 PR #61，尚未合并，未开 PR）：

- 本分支为 D-0034 转正实施：`bbs-mainline` 1.1.0→1.2.0，签到管线改为逐板块 querySignInStatus 预查→已签/不确定不写→写后回读→挑战即停（1034 body/aigis 头/HTTP 403-429 泛化检测）；新增 `bbs_status_url` profile 端点；提交体改字符串形态 gids；任务列表失败/退化不再阻断签到只降级帖子任务；帖子任务能力保留但挑战/凭据/任务列表退化时全部跳过；恢复通道 readback 由任务列表推断切换为同款逐板块布尔直查。builtin 内置实现按"永驻回退、行为不受契约约束"架构定位刻意不改。
- 证据链兼容已核验：宿主 `signin_evidence` 投影器（internal/web/pluginobservations.go）原生识别 precheck→signIn→readback 序列并产出 write_confirmed 高置信分类，无需宿主改动。
- 自动化验证通过：`go test ./...` 全绿（插件单测 26 例：预查已签跳过/未签写+回读确认/字符串 gids 断言/预查拒绝/形态不明/网络失败/凭据过期各不写、1034+aigis+403 挑战即停且帖子任务零写、提交网络失败与回读未确认均不重发且停止后续板块、1008 回读确认、多板块、任务列表失败解耦、帖子任务执行/全完成不拉列表/checkin 关闭不碰签到端点；恢复两阶段 7 例；宿主集成测试含真实插件构建执行）、`go vet ./...`、`gofmt -l plugins internal` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 与插件 linux 构建（临时产物已删除）、`git diff --check`。
- 宿主集成测试基建改进：reference 插件版本从源 plugin.json 动态读取替代硬编码（版本提升不再打破集成测试），canary 复制目标改用固定测试版本 999.0.0；三处上游 mock 补 querySignInStatus 夹具。
- 文档/治理验证通过：`check_plugin_versions.py --base origin/main`（1.1.0→1.2.0 合规提升）、`check_markdown_links.py`、`check_doc_authority.py`、`check_secrets.py`、`check_git_policy.py`、`check_project_status.py`、`check_doc_lifecycle.py`、`check_agents_mutation.py`（未改约束区）；Windows console 中文输出乱码但退出码为 0。
- 未覆盖/限制：未对真实米游社服务器执行（生产切换属后续部署阶段）；fp/设备身份头形态保持 mainline 现状未动（实验已证无风控效应，非本次范围）；设备 id 空引导修复经评估为非授权范围刻意排除。

分支 `docs/bbs-exp-archive` 实验收尾归档验证观察（2026-12-26 00:50 Asia/Shanghai，notebook 本机 linked worktree，基点 origin/main `cdd42c6`，尚未合并，未开 PR）：

- 本分支为文档/证据归档变更：新增 `docs/archive/bbs-signin-experiments-2026-12/`（README 索引与匿名化结论、VARIANT_DESIGN/EXPLAINER/OPS/RESEARCH 终版、2026-12-09 调查完整版、`_code/` 冻结实验插件源码快照 33 文件）；RESEARCH.md 并入变体对照调研（原 `docs/captcha-impl-compare` 分支 §12）并新增实验结论章节；DECISIONS.md 新增 D-0034；authority-registry/INFORMATION_AUTHORITY/AGENTS.md 文档地图登记冻结归档区并豁免权威扫描。EXPLOG 按用户裁决不进仓库。
- 生产日志归因分析（2026-12-25 现场查询，令牌授权范围内 run_records 170 条/plugin_observations 187 条）：12-13 至 12-25 共 13 个批量日四种实现完美同步翻转；恢复验证不复位次日状态；fp 无效应；证据表已匿名化写入归档 README 与 RESEARCH 结论章节。
- 自动化验证通过：`go test ./...`、`go vet ./...`、`gofmt -l .` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时产物已删除）、`git diff --check` 无空白错误；`go list ./...` 确认 `_code` 归档目录不进入包列表（下划线目录 Go 工具链默认跳过），归档源码 gofmt 干净。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`（archive 排除后）、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`check_plugin_versions.py`；Windows console 部分中文输出显示为乱码但退出码为 0。AGENTS.md 约束区经字节级比对与 origin/main 完全一致（仅文档地图新增一行，非约束区）。
- 未改任何 Go/JS 运行时代码、UI、签到逻辑或安全模型；浏览器 smoke 不适用。归档源码为冻结证据，未经本轮重新编译（与原分支验证状态见 VARIANT_OPS 记录）。

分支 `fix/recovery-ui-feedback` 恢复页结果反馈与加载提示修复验证观察（2026-12-21 16:10 Asia/Shanghai，notebook 本机 linked worktree，基点含 PR #56，尚未合并，未开 PR）：

- 修复生产确认的恢复结果不可见缺陷：`SessionValid` 原要求 `state=active`，恢复进入 success 终态后 `/status` 永远返回 `authenticated:false`，页面必然落入“链接已失效或已被使用”+重发入口，用户从技术上不可能看到成功页。按 CR-0003 既定会话能力（含“查看最终结果”）将会话可读状态放宽为 `active/success/failed/superseded`（`issued/expired`、重发重置清空材料、会话时间耗尽仍失效；终态 start/submit 写操作仍被状态机前置校验 409 拒绝，匿名查询仍不泄露任何状态细节）。
- 前端恢复页增加验证码组件加载反馈：挑战渲染后立即在 captchaBox 显示“验证码组件加载中，请稍候…”占位与耐心提示，`initGeetest` 回调挂载组件时清除占位；15 秒渲染超时、脚本加载失败与 `onError` 仍进入“刷新验证码”兜底，文案补充多次失败可刷新页面。
- 终态文案修正：`superseded` 明确提示“已被更新的恢复邮件取代，请使用最新邮件链接”，不再显示对 superseded 必然空操作的重发按钮；重发应答文案补注邮件可能延迟几分钟到达、10 分钟内只能重发一次。
- 重发行为已捋清（生产 audit 佐证）：重发端点对 `success/superseded`/次数用尽的恢复统一静默 200 空操作——不发邮件、不写审计（防枚举设计），但限流预算（10 分钟 1 次）在状态检查前已扣除，导致用户第一次空操作点击后第二次点击必现 429。本次修复通过消除错误入口规避该困惑；限流前置消耗语义未改动。
- 生产日志佐证时间线（2026-12-21，recovery id=2）：exchange→phase1→challenge_created(v3)→35 秒后 phase2→success(write_confirmed)；全程无 `captcha_recovery.resent` 审计与 `captcha_recovery` 类型通知事件，证实重发点击为空操作。
- 自动化验证通过：`go test ./...`、`go vet ./...`、`gofmt -l .` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时产物已删除）、`node --check static/recover.js`、`git diff --check`。
- 新增回归覆盖：域层终态会话可读/错误 token 拒绝/时间耗尽失效矩阵；web 层三终态 status 认证可读+终态写 409+匿名无泄露；静态回归补充加载占位/widget 挂载标记/cache-buster 与 CSP 样式。
- 受控浏览器 smoke（本机 127.0.0.1、真实 Go 服务+临时 SQLite+headless Chrome CDP+fake initGeetest、缺凭据 reauth 账号保证零真实米哈游/极验流量）15/15 通过：phase2 轮询在服务端写回 success 后渲染成功终态（含 write_confirmed 文案、无重发按钮、无“链接已失效”误报）；加载占位在 init 挂起期间持续可见、widget 挂载后占位消失、求解后自动提交并清空组件；superseded 渲染新文案且无重发按钮。
- 阴性对照（同一 smoke 脚本跑未修复 main 二进制+静态资源）：成功终态永不渲染（轮询超时）、页面错误显示“链接已失效”、无加载占位、superseded 显示误导性重发按钮——精确复现生产事故并佐证修复有效。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`check_plugin_versions.py`。
- 未覆盖/限制：未用真实新鲜 Geetest 挑战完成真人交互；修复需部署新二进制与 `static/` 后才影响线上恢复页；跨设备/清 cookie 场景下终态恢复仍显示通用“链接已失效或已被使用”（防枚举设计取舍，详见 ARCHITECTURE 恢复章节）。

分支 `fix/audit-config-detail` 审计详情双层拆分验证观察（2026-12-21 15:51 Asia/Shanghai，notebook 本机 linked worktree，尚未合并，未开 PR）：

- 已形成 D-0033 与 `docs/changes/CR-0004.md`，并实现 schema v9：`audit_logs` 新增 `detail_json_privileged`，与既有 `detail_json_safe` 在同一审计行内分离保存；schema v8 形状旧库可迁移，既有行默认 `{}`，重复打开迁移保持幂等。
- 通知设置成功保存时，普通审计层只记录 `public_base_url_present/configured/changed` 布尔状态；高权限层只记录白名单非秘密配置 `public_base_url` 的规范化 `before`/`after`。新增显式授权 agent 日志类型 `audit_logs_privileged`，普通 `audit_logs` 不输出 `detail_privileged`；管理员 WebUI/管理 API 作为全权限操作面并排展示两层详情。
- 新增/更新回归覆盖：首次设置、字段缺失 PATCH、尾部斜杠规范化后未变化、清空 URL、SMTP 密码 canary 不进入任一审计层、422 非法 URL 不写成功审计、普通 token 不泄露配置原值/未授权高权限类型 403、显式 token 读取 before/after 且 `types=all` 不丢失该显式授权、agent 发现文档同源说明。
- 自动化验证通过：`go test ./...`、`go vet ./...`、`gofmt -l .` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时产物已删除）、`node --check static/app.js`、`node --check static/recover.js`、`git diff --check`。
- 受控浏览器 smoke（headless Edge CDP、独立 fake SQLite、假 Fernet key、127.0.0.1、本机真实 admin UI、无真实米哈游流量/真实凭据）22/22 通过：管理员登录；高权限审计详情 checkbox 存在；“全部常规类型”不误选高权限审计详情或插件调试 transcript；真实创建高权限/普通日志 token 并用生成 token 调 agent API；创建后使用说明含高权限提示；公开访问地址经 UI 保存并去除尾部斜杠；管理员审计表同时显示布尔层与 `detail_privileged`；高权限响应包含规范化 before/after；普通响应不含配置原值或 `detail_privileged` 键但保留布尔层；普通 token 查询高权限类型返回 403；令牌列表 scope 正确；页面无 JS 异常或 console.error。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`check_plugin_versions.py`；Windows console 中部分中文输出显示为乱码，但退出码为 0。
- 未覆盖/限制：未连接生产数据库或真实 HTTPS 部署；不能 retroactively 补齐既有审计行缺失的配置历史；422 校验失败尝试仍不审计（CR-0004 明确为后续独立决策）；当前高权限配置白名单仅 `public_base_url`。

分支 `fix/captcha-recovery-mail-ui` 验证码恢复邮件/组件修复验证观察（2026-12-21 14:25 Asia/Shanghai，notebook 本机 linked worktree，尚未合并，未开 PR）：

- 已修复两类用户可见问题：通知邮件改为 `multipart/alternative`（纯文本 + HTML），HTML 部分由服务端对纯文本做 HTML 转义后生成并把 `http/https` URL 渲染为可点击链接；恢复页 Geetest v3 改用仍可用的版本化 `gt.0.5.0.js`、可见 `popup` 组件和 `https: true`，增加脚本加载超时、初始化异常、渲染超时和 `onError` 的“刷新验证码”兜底，CSP 补齐官方 Geetest fallback 域名与样式/图片/字体/blob 必需源，`recover.js` cache-buster 已提升。
- 自动化验证通过：`go test ./...`、`go vet ./...`、`gofmt -l .` 无输出、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时产物已删除）、`node --check static/recover.js`、`node --check static/app.js`、`git diff --check`。
- 新增/更新回归覆盖：notifier 测试用 RFC5322/MIME parser 验证 multipart 根类型、纯文本/HTML 顺序、quoted-printable、HTML 转义、链接可点击且中文句读不进入 anchor；恢复页测试覆盖 CSP 必需源、版本化 loader、`popup`/`https` 配置、加载中止逻辑和 cache-buster。
- 外部资源观察：未版本化 `https://static.geetest.com/static/js/gt.js` 实测返回 404，版本化 `gt.0.5.0.js` 返回 200；官方 loader 的 `gettype` 响应包含 `static.geevisit.com` fallback，真实 Geetest loader 在本机受控页面中可在更新后的 CSP 下加载并渲染 offline fallback 控件。
- 受控浏览器 smoke（本机 127.0.0.1、实际 `recover.html`/`recover.js`、与生产一致的恢复页 CSP、fake backend/fake `initGeetest`、无真实米哈游流量/真实挑战材料）通过：开始恢复后按 `product=popup`、`https=true` 初始化并渲染控件；点击控件后携带会话 CSRF 提交 v3 validate 并进入成功终态；`onError` 路径显示“验证码组件加载失败”和“刷新验证码”，点击刷新会重新 start/init；`initGeetest` 永不回调时 15 秒渲染超时同样进入可重试失败态。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`check_plugin_versions.py`；Windows console 中部分中文输出显示为乱码，但退出码为 0。
- 未覆盖/限制：未使用真实新鲜 Geetest 挑战完成真人交互，未向真实 SMTP/邮箱客户端发送 multipart 邮件，未连接真实米哈游服务器；修复需部署新二进制与 `static/` 后才影响线上恢复页，已发出的恢复链接在部署后访问时会使用新静态资源。

分支 `research/captcha-solver` CR-0003 实现与冒烟观察（2026-12-18 12:57 Asia/Shanghai，notebook 本机 linked worktree，尚未合并，未开 PR）：

- 已实现 CR-0003 全部范围：schema v8（`captcha_recoveries` 表 + `notification_settings.public_base_url`）、恢复域包（一次性 token/哈希/状态机/惰性过期）、插件契约加法演进（`run.interaction`/`result.interaction`/`write_evidence`，PLUGIN_CONTRACT §6.6）、pluginhost 校验、builtin 与 bbs-mainline 1.1.0 两阶段恢复、runner 两阶段非阻塞编排（发送时生成明文密钥、supersede、stale-run 防护、终态清除 resolution）、恢复 Web API（兑换/session/CSRF/限流/重发）、恢复页面（Geetest v3 组件、v4 保守降级、刷新、重发入口）、admin `public_base_url` 设置与校验、guidance 文案同步。
- 自动化验证通过：`go test ./...` 与 `go vet ./...` 全绿，覆盖恢复域单元、builtin/插件两阶段协议（fake 上游）、pluginhost 交互校验、runner 端到端编排（captcha 通知→恢复创建→发送时链接替换→兑换→phase1 挑战→提交→phase2 write_confirmed，验证明文 token 不落库、validate 不进 run 日志/摘要、x-rpc-challenge 头、verify 请求体）、状态机边界（verify 被拒回 awaiting_user、凭据失效终态、resend 后 stale 结果丢弃、supersede、终态拒绝重启、直接成功跳过挑战）、Web API（错误/正确/已消费密钥、幂等重放、尝试预算作废、CSRF、resolution 不回声、resend 重置与限流、统一应答、CSP/XFO/no-store、惰性过期）。
- 受控浏览器 smoke（本机 127.0.0.1、独立 fake SQLite、假 Fernet key、假凭据、无真实米哈游流量）通过：中继页渲染与文案；fragment 密钥兑换→脱敏账号视图；无密钥刷新经 cookie 续入；带已消费密钥重访原链接直接进入恢复视图（幂等）；awaiting_user 状态真实加载官方 `static.geetest.com/static/js/gt.js`，fake gt 按设计降级为"验证码组件加载失败+刷新验证码"入口；过期链接点击后显示失效文案与重发入口；重发产生统一应答、服务端状态重置（密钥/会话/挑战/阶段关联清空）、`captcha_recovery` 通知事件与审计（exchanged/exchange_failed/resent）；页面 DOM 无 cookie_token/stoken 等秘密，`mhy_recovery` cookie 对 JS 不可见（HttpOnly）；admin 登录、通知设置 `public_base_url` 输入与说明文案、保存回写、`javascript:`/`ftp:` 非法 scheme 拒绝、尾部斜杠归一化。
- 未覆盖/限制：真实 Geetest 滑块交互与真实米哈游链路未验证（按纪律使用 fake 上游）；v4 形态为保守失败路径；混合链路实际风控通过率需部署后试点观察。

分支 `research/captcha-solver` CR-0003 决策观察（2026-12-18 11:55 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已形成 D-0032 与 `docs/changes/CR-0003.md`：对 BBS 社区签到硬 `1034` 批准“一次性邮件链接 + 2 小时专用 recovery session + 用户浏览器官方 Geetest 真人验证 + 服务端两阶段中继”的人机协作恢复路线，明确不引入 solver、不覆盖游戏签到与米游币其他写任务、不改变 captcha 不自动重试与签到串行不变量；`docs/RESEARCH.md` 结论索引已同步后续决策。
- 本分支仍只改文档：未实现恢复链路、未改插件契约条文、未改通知/签到/安全代码；CR 中的契约修订、schema 迁移与安全边界登记均属实施阶段任务。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`git diff --check`；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。未运行 Go 测试或浏览器 smoke（无代码/UI 变化）；未连接真实米哈游服务器。

分支 `research/captcha-solver` 验证观察（2026-12-15 21:40 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已形成专题研报 `docs/research/2026-12-15-captcha-solver.md`，并在 `docs/RESEARCH.md` 增加结论索引；本分支只做文档调研，不改变已批准产品范围、插件契约、签到行为、通知语义或安全边界。
- 研报结论：公开生态确有米游社验证码签到/过码实现；当前验证码风控仍存在但非全账号全时段必弹；商业 solver 单次现金成本通常较低；本项目生产级接入的硬约束是 PLUGIN_CONTRACT v2 明确排除 solver、缺少 solver key 秘密模型和宿主侧能力设计。是否调整“不做验证码 provider/打码服务”仍需用户显式决策。
- 文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`git diff --check`；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 未运行 Go 测试或浏览器 smoke，因为本分支不改 Go 代码、前端或运行逻辑；未连接真实米哈游服务器，未创建/调用真实打码服务账号，报告中的价格、题型支持和成功率均只是公开资料快照。

分支 `feat/agent-log-debug-access` 验证观察（2026-12-14 12:31 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现 D-0031/CR-0002：agent 日志接口新增 `plugin_observations` 日常运维投影与 `plugin_debug_transcripts` 显式高风险调试类型；`run_id` 精确查询；`signin_evidence` 查询时从既有 transcript 保守区分真实写通过、写被接受、已签假绿、验证码/风控、写拒绝、凭据失效、混合和证据不足/矛盾；不修改签到行为、插件契约、插件 artifact 或实验流量，无数据库 schema 变化，既有 token 不自动获得新类型。
- 管理端令牌 UI 新增两种类型；“全部常规类型”不包含 debug transcript，高风险说明、创建后使用说明和 token scope 标签均已覆盖。token 有效期维持管理员自定义正整数小时，不新增 24 小时硬上限，并有超过 24 小时仍可创建的回归测试。
- 自动化覆盖包括真绿/假绿分类矩阵、retcode 1008 + 已签回读、retcode 0 + 未签回读冲突、credential expired、mixed/write_rejected、malformed/non-bbs transcript、未授权 403、run_id/limit 422 且不消耗一次性 token、debug 默认 20 条上限、设备/fp/gt/challenge 与账号标识在 operational projection 中不泄漏、debug transcript 保留原始协议字段、Cookie/SToken/LToken/ticket/通用 token 形字段/password 等凭据 secret 不泄漏、精确秘密占位符和复合 Cookie 形状保留。
- 最终核心验证通过：`gofmt -l .` 无输出、`go test ./...`、`go vet ./...`、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`（临时产物已删除）、`node --check static/app.js`、`git diff --check`。
- 最终文档/治理验证通过：`python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main`、`check_plugin_versions.py`；Windows console 中部分中文输出显示为乱码，但退出码为 0。
- 受控浏览器 smoke（headless Edge CDP、独立/fake SQLite、假 Fernet key、假账号/假 transcript、无真实米哈游流量）21/21 通过：管理员登录、checkbox/高风险警示、全部常规类型不误选 debug、真实创建 debug token、token 列表、run_id 精确查询、write_confirmed/high、operational 原值/账号标识不泄漏但存在性事实可见、debug 原始协议字段/秘密占位符保留、authorization 不泄漏、limit>20 为 422、公开 agent 文档、未授权 403、页面无 console.error。该 smoke 后静态 UI 未再变化；后续 Go 分类/redaction refinement 由上述最终 `go test ./...` 覆盖。
- 未连接真实米哈游服务器，未做真实签到，也未用生产历史 transcript 校准投影；部署后如需复核，应由管理员显式签发窄范围 debug token 抽查。输出层 redaction 依赖凭据 key 名单、形状规则和 transcript 构造/落库脱敏的复合边界，不能数学证明未来上游或插件不会出现未知秘密字段。

分支 `feat/admin-ui-polish` 验证观察（2026-12-11 23:20 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现 D-0030：管理端审计/通知查询 API 的服务端筛选、分页和总数响应头；通知记录账号展示名填充；测试邮件/手动日报成功或失败尝试写入 `notification_events`；README 项目定位重写；管理页用户操作菜单、归档用户折叠只读入口、锚点导航、审计/通知默认当天与全部历史分页 UI；`--line` 与静态资源 cache-buster 修正。无数据库 schema 变化。
- `go test ./...`、`go vet ./...`、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`、`node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 受控浏览器 smoke（headless Edge CDP、假 Fernet key、独立 SQLite、假账号/假邮箱、无真实米哈游流量）35/35 通过：审计和通知默认当天、筛选、三/两页分页、全部历史、日期禁用；测试邮件和手动日报失败尝试出现在当天通知记录且可按事件类型筛选；通知管理 API 不输出 subject/body；创建登录用户、单行操作菜单展开四个动作、归档后日常列表隐藏、折叠面板只读可见；锚点导航、`--line`、无未捕获 JS 异常/console.error。
- 补充端到端 smoke 25/25 通过：无查询参数的审计/通知管理 API 在浏览器中仍返回数组并带分页头；用户操作菜单逐项真实执行停用、启用、设为管理员、降为用户、重置密码和归档删除，重置后新密码可登录/旧密码不可登录，归档后用户隐藏、计数和只读面板正确且不能登录；本地假 SMTP 服务真实接收测试邮件和手动日报两封邮件，UI/API 均显示 `sent`，可按事件类型/状态筛选，管理 API 仍不输出邮件 subject/body，无未捕获 JS 异常/console.error。
- 未连接真实米哈游服务器，未做真实扫码/签到；SMTP 验证使用本机 fake SMTP server 验证发送和入册链路，不代表真实外部邮箱投递成功。

分支 `chore/release-v0.8.0` release 准备观察（2026-12-11 14:29 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：按用户当次明确授权执行 v0.8.0 full 里程碑发布流程。修复分支 PR #41 已 squash 合并进 main（e2bfe6d，两个 validate 均 success）。本分支将 `VERSION` 与 `internal/buildinfo.Version` 同步提升为 0.8.0，CHANGELOG Unreleased 收敛为 v0.8.0（Breaking/Fixed/Known limitations），明确本次同时发布宿主-only 与 full 包、full 携带 `bbs-mainline` 1.0.2 与 `game-cn-mainline` 1.0.1、不发布插件独立包。合并后计划：同步 main → annotated tag v0.8.0 → 从 tag commit `python scripts/package_release.py --mode all` 构建 → artifact checker → 创建标记为 prerelease 的 GitHub Release 并上传 host-only tar、full tar 与校验材料 → 下载复核 SHA256。

分支 `fix/bbs-plugin-runtime` v2 协议纠错验证观察（2026-12-11 12:34 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：按用户指示废弃前一版“省略/截断适配帧”的止血方向，在初始采用期清除协议技术债。当前实现提升插件契约 v2：移除重复传输的 `body_json`；`MHY_PLUGIN_MAX_MESSAGE_BYTES`、`MHY_PLUGIN_STDOUT_BYTES`、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`、`MHY_PLUGIN_MAX_LOG_BYTES`、`MHY_PLUGIN_RUN_SECONDS_CAP` 由宿主部署配置生成并通过显式最小环境与 `run.limits` 下发；启动校验 `max_message_bytes >= 2 * max_http_response_bytes + 256 KiB`，配置内上游响应必须完整穿过内部协议，只有超过显式上游响应边界才截断。v1 artifact 明确 fail closed；reference 插件提升为 `bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1。900 KiB 帖子列表外部进程回归测试证明插件能完整解析大响应并继续请求帖子详情；`go test ./...`、`go vet ./...`、文档治理/secret/链接/权威/状态/生命周期/Git policy/AGENTS mutation、静态检查、插件版本检查、无效配置拒绝启动 smoke、本地 `--mode all` 打包/artifact checker 与 handoff 目录 `sha256sum -c` 通过。测试 artifact 位于 `E:\github\mhy-signin-artifacts\plugin-api2-runtime-fix`；宿主文件名为 `mhy-signin-v0.7.0-pluginapi2-test-linux-amd64.tar.gz`，明确标识为 v0.7.0 后未发布测试构建。未连接真实米哈游签到；本修复不声称改变风控/验证码结果。

分支 `fix/bbs-plugin-runtime` 验证观察（2026-12-10 23:00 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：线上 agent 日志显示 builtin 社区签到成功而 `bbs-mainline` 1.0.0 canary 为 `plugin_runtime`；本地外部进程回归测试稳定复现 `write capability response: message too large`。原因是较大上游 JSON 响应同时携带 `body_text` 与冗余 `body_json` 后超过单条 NDJSON 256 KiB 上限。已修复宿主按帧上限自适应省略 `body_json`/截断响应体，并把 `bbs-mainline` 帖子列表 page_size 从固定 20 降为实际所需 5，插件版本提升为 1.0.1。`go test ./...`、`go vet ./...`、`gofmt`、`node --check static/app.js`、`git diff --check`、本地 `--mode all` 打包与 artifact checker 通过；生成并复核 4 个 tar artifact，其中修复测试所需为 `bbs-mainline-1.0.1-linux-amd64.tar.gz` 与宿主-only `mhy-signin-v0.7.0-linux-amd64.tar.gz`。未连接真实米哈游签到；本修复不声称改变风控/验证码结果。

分支 `chore/release-v0.7.0` 验证观察（2026-12-10 21:45 Asia/Shanghai，尚未合并）：release 准备将 VERSION/buildinfo 同步到 0.7.0 并记录 Web 用户归档、impl 可见性和账号列表布局修复；本发布按 D-0026 为普通宿主-only release，不重新发布插件或 full 包。验证结果以本分支最终检查和 CI 为准。

分支 `feat/web-user-archive` 验证观察（2026-12-10 21:05 Asia/Shanghai，尚未合并）：实现 D-0027 Web 用户归档软删除；schema v6 增加 `web_users.archived_at`，归档会改名释放原用户名，session 绑定用户 id 防止同名新用户继承旧会话。后端回归测试覆盖归档、用户名复用、禁止 Web 恢复、归档 session 失效和审计行保留；`go test ./...`、`go vet ./...`、`node --check`、文档治理检查通过。受控浏览器 smoke（独立 SQLite、假密钥、无真实米哈游流量）通过：管理员创建用户、确认归档删除、归档用户名带用户 id/唯一后缀、原用户名可立即复建、归档行展示为审计保留且不提供修改按钮。

分支 `fix/account-result-layout` 验证观察（2026-12-10 20:05 Asia/Shanghai，尚未合并）：普通用户运行详情不再接收/展示 `impl`；管理员 `/api/accounts` 与 `/api/runs/:id` 可核验本次实际执行实现；账号列表增加最小列宽、badge 不换行溢出和操作按钮 flex 布局以修复错位。`go test ./internal/web -run TestPluginDebugOnlyAdminInRunDetail` 通过。

分支 `chore/release-v0.6.0` 验证观察（2026-12-10 19:32 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- release 准备将 `VERSION` 与 `internal/buildinfo.Version` 同步到 0.6.0，并记录插件分层发布/full bundle 的用户可见变化；插件源码和宿主签到行为本分支未再变化。
- `go test ./...`、`go vet ./...`、宿主和两个 reference 插件 Linux/amd64 静态构建、`gofmt`、`node --check static/app.js`、`git diff --check` 通过；`python -m py_compile scripts/*.py`、秘密/链接/权威/状态/生命周期/Git 政策/AGENTS mutation/插件版本检查通过。
- 本地 `python scripts/package_release.py --mode all` 与 `python scripts/check_release_artifacts.py` 通过，生成并复核 host-only、full、`bbs-mainline`、`game-cn-mainline` 共 4 个 tar artifact；未连接真实米哈游服务器，未重复浏览器 smoke（本分支无 UI/运行逻辑变化）。

分支 `feat/plugin-release-packaging` 验证观察（2026-12-10 19:15 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现 `scripts/package_release.py` 与 `scripts/check_release_artifacts.py`：自动发现全部 reference 插件；构建 Linux/amd64 宿主与插件；生成 host-only、full、两个插件独立 tar；插件 artifact 内 `plugin.json` 写入真实 SHA-256；host-only 不含 `plus/`，full 含全部 `plus/` 树和 `plus/REFERENCE_PLUGINS.json`；复核文件 hash、companion `.sha256`、执行位、artifact 数量和 `release-manifest.json` 分类。
- 已实现 `scripts/check_plugin_versions.py`：插件目录变化或共享 `pluginapi/` 变化而插件 `version` 未按语义化版本提升时失败；隔离临时 git 仓库负/正例验证失败/通过行为符合预期。
- CI policy 已更新为在 Linux runner 上执行插件 version 提升检查，并实际执行 `--mode all` 打包与 artifact 复核；文档已记录 host-only/full/插件独立 release 分层、插件独立 tag 格式、full 最新插件规则和“CI 不自动发布”的边界。
- `go test ./...`、`go vet ./...`、宿主和两个插件 Linux/amd64 静态构建、`gofmt`、`node --check static/app.js`、`git diff --check` 通过；`python -m py_compile scripts/*.py`、秘密/链接/权威/状态/生命周期/Git 政策/AGENTS mutation/插件版本检查通过；本地 `--mode all` 打包与 artifact checker 通过（4 个 tar artifact）。本轮未改 UI，未重复浏览器 smoke；未连接真实米哈游服务器。

分支 `feat/plugin-phase1` Phase 4 验证观察（2026-12-10 18:05 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现契约 v1 加法 `tasks` 元数据、reference `plugins/game-cn-mainline`、runner 按 `game.cn` 选择执行插件、按 kind 调试落库、`MHY_PLUGIN_GAME_CN` bootstrap、CI 同时构建两个 reference 插件。
- 账号任务配置 UI 已改为按生效实现的 `tasks` 元数据渲染社区板块与国服游戏子项；保存时合并既有 `task_config_json` 并保留未知/未管理键。新增 `/api/task-schema`，账号响应携带按账号覆盖解析后的 `task_schema`。
- 新增测试覆盖：manifest tasks 校验、动态 profile 新增游戏执行、`-100`/captcha/`-5003`/HTTP 429/网络错误/未绑定角色语义、多角色、外部 game.cn 插件端到端执行与 debug transcript 秘密引用不落明文、任务 schema 使用全局插件元数据。
- 受控浏览器 smoke（假密钥、独立 SQLite、伪 game.cn artifact、headless Edge、无真实米哈游流量）11 项通过：game.cn 插件列表/预览/全局选择、测试游戏只由插件 metadata 出现在表单、编辑既有账号回显、保存不丢未来顶层键/社区 legacy 键/国服 legacy 键/游戏子项 legacy 键/未知游戏/国际服/云游戏/网页活动 legacy 键、勾选新增测试游戏可持久化、game.cn 回退 builtin。
- 未连接真实米哈游服务器，未做真实扫码或真实 SMTP 投递；伪 artifact 仅验证选择/UI/元数据链路，不代表真实签到协议可用。

分支 `feat/plugin-phase1` Phase 3 验证观察（2026-12-10 16:45 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现 schema v5 账号 `credential_schema`/`reauth_required` 与账号级插件覆盖；运行时解析顺序为账号覆盖 > 全局选择 > builtin，覆盖同样按 hash 钉住并执行前复验。
- 已实现三档凭据兼容预检、选择/撤销后的重新预检、扫码重授权满足后清除、管理员手动清除+审计、reauth 通知复用凭据失效族队列；reauth 账号执行前直接结束模块且不产生签到流量/不自动重试。
- 管理端插件页支持扫描列表/错误与 degraded 提示、全局选择、账号 canary、三档预览、确认、撤销覆盖/回退 builtin；管理员运行详情显示插件 id/version/hash、capability transcript 与 stderr，普通用户 API 不接收 `plugin_debug`。
- `go test ./...` 通过；受控浏览器 smoke（假密钥、独立 SQLite、临时插件包、headless Chrome、无真实米哈游流量）8/8 通过：管理员登录、无秘密假账号、插件列表、canary 三档预览、覆盖确认、管理员调试时间线、撤销覆盖回退 builtin、DOM 无秘密形状值。
- 未连接真实米哈游服务器，未做真实扫码或真实 SMTP 投递；插件二进制 smoke 包是本地伪 artifact，仅用于 UI/选择链路，不代表真实签到协议可用。

分支 `feat/plugin-phase1` Phase 2 验证观察（2026-12-10 14:56 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 已实现 `pluginapi` v1、宿主插件扫描/hash 校验、隔离进程 NDJSON runtime、`http_json` capability 代理、reference `bbs-mainline` 插件、schema v4 三表、启动 bootstrap、run debug 落库和 summary 按模块 `impl` 记录。
- 新增关键测试覆盖：插件包构建后端到端执行成功并持久化插件 id/version/sha256；transcript 保留秘密标记但不泄露实际 Cookie；hash 钉住失败归类为 `plugin_runtime` 且不误判凭据/验证码；capability policy 违规不产生网络流量，秘密只在宿主发请求前注入，`set-cookie` 对插件脱敏。
- `go test ./...`、`go vet ./...` 通过；宿主与 reference 插件 Linux/amd64 构建通过；`gofmt -l .` 为空；`node --check static/app.js`、`git diff --check` 与全部 Python 文档/秘密/链接/权威/状态/生命周期/Git 政策/AGENTS mutation 检查通过。未连接真实米哈游服务器，未做浏览器 smoke（本期无 UI）；管理员调试 UI 与游戏插件仍属后续阶段。

分支 `feat/plugin-phase1` 验证观察（2026-12-10 14:02 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 新增/调整后端测试通过：既有 fake transport 的社区 captcha + 原神成功行为等价且请求顺序不变；run summary 固定 `impl=builtin` 且任务结果含 `reason_code`；模块只接收 `mihoyobbs`/`games.cn` 子树；自定义 profile 驱动 BBS endpoint/App 版本与 QR createQRLogin endpoint/版本/AppID；`ExecutePrepared` 不再隐式做 CompleteCookies，会话准备只在显式 `PrepareSession` 中发生。
- runner 测试通过：summary/task_results、用户安全明细与通知在落库/入队前统一脱敏；派生 cookie token、`device.id`/`device.fp` 不进入持久化运行记录或邮件正文；异常 issue 分类仍基于脱敏前任务结果，并以 `task_issue_keys` 安全元数据供 scheduler/Web 后续使用。
- 本次未新增外部依赖、外部配置读取、文件系统扫描、插件进程/spawn、`pluginapi/`、`plus/` 或 SQLite 表；未改 UI，因此未重复浏览器 smoke；未连接真实米哈游服务器、未发送真实 SMTP 邮件。

分支 `chore/inbox-ignore` 验证观察（2026-12-10 10:57 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 本分支只新增 `/inbox/` 与 `/.workbuddy` 忽略规则，并在 DEVELOPMENT 记录本地临时材料边界；未改代码、UI、签到运行逻辑或安全模型。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- `git diff --check` 通过；`git check-ignore -v inbox/example.md .workbuddy` 确认两条新增忽略规则命中。未运行 Go 测试或浏览器 smoke，因为本次不改 Go 代码和 UI。

分支 `docs/release-status-v040` 验证观察（2026-12-09 18:15 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- 本分支只把 release 后状态表述从“v0.4.0 release 准备中”修正为“`main` 已包含 v0.4.0 版本元数据”，并把下一步改为部署后观察；未改代码、UI、签到运行逻辑或 release artifact。
- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。

分支 `chore/release-v0.4.0` 验证观察（2026-12-09 17:47 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- release 准备把 `VERSION` 与 `internal/buildinfo.Version` 同步到 0.4.0 后，`go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 本分支只整理 release 元数据、CHANGELOG 与线上试运行状态文档，未改 UI 或签到运行逻辑，未重复浏览器 smoke；未做真实服务器/生产 HTTPS 代理验证。

分支 `feat/bbs-captcha-guidance` 全异常指引验证观察（2026-12-09 17:00 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 新增后端测试通过：`internal/guidance` registry 结构、fallback、社区/游戏验证码、凭据失效、网络、任务列表、社区签到接口、游戏签到信息/频率/接口、帖子任务、角色列表分类；Web 侧按 run trigger 与 schedule job 渲染 retry_pending/retry_running/manual/retry_final/schedule_terminal 指引且不向用户展示“过程态/终态”术语；邮件侧复用同一 registry，混合异常只输出一次重试场景句。
- 受控浏览器 mock（假密钥、独立 SQLite、无真实凭据，端口 8031）复核：社区验证码、Cookie 失效、任务列表异常、首轮网络失败待自动重试、自动重试执行中、重试后网络终态、社区接口终态、混合帖子任务/角色列表异常、游戏验证码均能展示对应指引；混合异常中重试场景句只出现一次。mock 调度 job 已改为非执行 `mock_pending`，避免静态预览继续用假凭据访问真实接口；曾有一次 mock retry 被真实调度器执行，已删除该 mock 运行并恢复场景。
- 未做真实米游社扫码、真实签到或真实 SMTP 投递；本轮验证对象为本地结构化 mock 与 Go/fake 测试。

分支 `chore/release-v0.3.0` 验证观察（2026-12-09 12:34 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- release 准备把 `VERSION` 与 `internal/buildinfo.Version` 同步到 0.3.0 后，`go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 首轮 `go test ./...` 按机器检查及时发现 `VERSION` 与 `internal/buildinfo.Version` 不一致；修正后上述最终复验通过。本分支只整理 release 元数据、CHANGELOG 与版本号，未改 UI 或签到运行逻辑，未重复浏览器 smoke。

分支 `feat/bbs-captcha-guidance` 验证观察（2026-12-09 15:55 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 新增后端测试通过：默认社区签到板块仅大别野；账号列表返回最近一次运行的 `task_results`，可区分“米游社社区签到 captcha、原神游戏签到 success”。通知测试向量与生成脚本同步，captcha 用户/管理员邮件均明确引导官方米游社 App 手动打卡/验证、不要连续重试、重新扫码通常不能解除风控。
- 受控浏览器 smoke（假密钥、临时 SQLite、无真实凭据，端口 8029）：管理员登录成功；新增账号表单默认仅大别野勾选；勾选“大别野 + 星布谷地”保存后 API 持久化为 `[5,10]`，重新编辑正确回显且原神未勾选；启用社区签到但不选板块被前端阻止；注入结构化运行明细后点击“查看明细”可展开，显示社区 captcha、原神成功和官方 App/不要重试/重新扫码无效指引；模拟扫码确认后，扫码前勾选的板块和通知设置通过 PATCH 保留并进入编辑模式。DOM 未出现测试凭据明文。
- 未做真实米游社扫码或真实签到；本轮实现依据 2026-12-09 已完成的真实对照结论，不重新声称协议/profile 能解除风控。

分支 `feat/agent-discovery` 验证观察（2026-12-09 12:20 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`gofmt -l .` 为空。
- `node --check static/app.js` 通过；`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 新增后端测试通过：发现文档公开访问/405/no-store/能力齐全/`<token>` 占位符无真实形状 token、Markdown 与 JSON 能力一致、能力登记质量与路由覆盖机器强制、`types` 省略默认恰为授权子集且不放大、公告 CRUD/CSRF/输入校验/秘密形状拒绝/20 条上限/公开输出不含 `created_by`/删除后消失/schema v3 建表、`buildinfo.Version` 与 `VERSION` 文件同步。
- 受控浏览器 smoke（headless Chrome CDP、假密钥、临时 SQLite、无真实凭据，19/19 通过）：管理员登录；公告表单创建/行渲染/公开发现 JSON 与 Markdown 匿名可见/编辑回填与更新传播/秘密形状拒绝提示/删除后公开消失；令牌创建后一次性盒子展示，使用说明块含 token、发现文档 URL、curl 示例与授权范围摘要；省略 `types` 查询返回 200 且覆盖全部 5 类授权类型。
- 未做真实服务器/生产 HTTPS 代理验证；公告秘密形状校验只覆盖高置信度模式，不替代管理员自律。
- 合并后复验（2026-12-09 12:10 Asia/Shanghai）：PR #17 并入后以 merge 方式同步 `origin/main`（`5dc837c`），`docs/PROJECT_STATUS.md` 验证快照并列冲突已按时间倒序保留双方条目解决；`go test ./...`、`go vet ./...`、Linux/amd64 构建、`gofmt`、`node --check`、`git diff --check`、全部 python 治理检查和 `check_commit_messages` 复验通过。

分支 `fix/signin-action-clarity` 验证观察（2026-12-09 12:18 Asia/Shanghai，notebook 本机 linked worktree，rebase 到 `origin/main` `2a150e8` 后，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`test -z "$(gofmt -l .)"` 通过。
- `node --check static/app.js`、`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- `python scripts/worktree.py check --no-fetch` 通过，确认 `origin/main` 是 HEAD ancestor、工作区干净且分支未跟踪 main。
- 受控浏览器 smoke（假密钥、临时 SQLite、headless Chrome CDP，无真实凭据，未点击真实签到）：管理员登录成功；使用假凭据创建账号成功；账号列表不再渲染“校验”按钮，操作包含“立即签到/编辑/删除”；表头显示“已保存凭据/最近签到结果”；说明文案明确已保存不代表有效且“立即签到”才真实执行；凭据 badge 为中性“已存/未填”且无绿色对勾；保存成功横幅引导点击“立即签到”；保留的 `/validate-credentials` API 对假完整字段返回 200 且 `ok=true`；账号 DOM 与 `/api/accounts` 响应不含假 Cookie/SToken 明文。
- 未验证真实签到执行；本变更只调整前端语义与反馈，不改 runner 或 `/validate-credentials` API 行为。

分支 `fix/signin-failure-detail` 验证观察（2026-12-09 11:34 Asia/Shanghai，notebook 本机 linked worktree，rebase 到 `origin/main` `ff14634` 后，尚未合并）：

- `gofmt` 全仓库无未格式化 Go 文件；rebase 后 `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除。
- 新增 fake 协议测试覆盖“米游社社区签到触发验证码、原神游戏签到成功”：run summary 持久化 `task_results`，手动与自动调度通知的主题/正文均包含“米游社社区签到需要验证码、原神游戏签到成功”的用户安全明细；通知正文不包含测试 Cookie/Token。
- `internal/notifier` 通知向量测试覆盖原 credential_expired 兼容文案和新增 captcha 任务明细文案；`scripts/generate_test_vectors.py` 中 `notification_vector()` 单独重生成 `testvectors/notification.json` 后 SHA256 不变。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity`、`check_agents_mutation.py --base main` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- `python scripts/check_commit_messages.py --git-range origin/main..HEAD --repo . --allow-ai-attribution` 通过；`python scripts/worktree.py check` 通过，确认 `origin/main` 是 HEAD ancestor、工作区干净且分支未跟踪 main。
- 本分支未连接真实米哈游服务器、未发送真实 SMTP 邮件；验证码/游戏成功场景均由本地 fake HTTP transport 验证。

分支 `feat/log-access-tokens` 验证观察（2026-12-09 11:06 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 通过，构建产物已删除；`test -z "$(gofmt -l .)"` 通过。
- `node --check static/app.js` 通过；`git diff --check` 通过。
- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- 新增后端测试通过：token 创建/一次性消耗/撤销/过期拒绝、schema v2 表创建、SQLite 日期边界过滤、管理员列表不泄露完整 token/hash、超类型/超日期范围不消耗次数、Asia/Shanghai 日期边界过滤、撤销后 401、CSRF/输入校验、agent 响应不泄露测试用 ticket/QR/设备/凭据/邮件正文/token 明文。
- 受控浏览器 smoke（假密钥、临时 SQLite、headless Chrome CDP，无真实凭据）：管理员登录成功；令牌卡片渲染；初始未默认勾选日志类型且自定义控件禁用；未选类型时前端阻止提交；自定义有效期/日期控件启停正常；勾选全部类型后一次性令牌生成并显示一次；`GET /api/agent/logs?types=all&limit=1` 首次返回 200 且 `Cache-Control: no-store`、五类结果键齐全、`use_count=1`；第二次返回 401；管理列表显示“已用完”。
- 未做真实服务器/生产 HTTPS 代理验证；本功能不覆盖 stdout/systemd journal。

分支 `docs/worktree-governance` 验证观察（2026-12-09 10:28 Asia/Shanghai，notebook 本机 linked worktree，尚未合并）：

- `python -m py_compile scripts/*.py`、`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py`、`check_git_policy.py --require-local-identity` 均通过；console 中部分中文输出受 Windows 编码影响显示为乱码，但退出码为 0。
- `scripts/worktree.py` helper 冒烟通过：在临时克隆中验证 `root`、创建 `docs/smoke-test` worktree、`check --no-fetch`、`list` 和非法分支名拒绝；在另一组临时仓库中模拟 `main` 前进，`sync` 以 rebase 合并最新 `origin/main` 后 `check` 通过。
- 当前真实仓库中 `python scripts/worktree.py root` 显示 canonical 根目录为 `E:\github\mhy-signin-worktrees`；`python scripts/worktree.py list` 显示 `docs/worktree-governance` 为 `linked-managed`。
- `gofmt -l .` 初期在 Windows autocrlf 工作区把所有 Go 文件误报为未格式化；已新增 `.gitattributes` 固定 `*.go` LF，并在本 worktree 执行 `gofmt -w .` 后 `test -z "$(gofmt -l .)"` 通过。`go test ./...`、`go vet ./...`、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin` 均通过；构建产物已删除。

分支 `fix/edit-ux-qr-reauth` 验证观察（2026-12-06 18:50 Asia/Shanghai，本机 Windows 工作区，尚未合并）：

- `go test ./...`、`go vet ./...` 通过；Linux/amd64 可构建；改动文件 gofmt 干净。
- 新增后端测试通过：`bind_account_id` 创建/更新 roundtrip、既有旧表 ALTER 迁移后列存在且旧行可读、QR 创建绑定不存在账号返回 404、缺展示名且未绑定返回 422、`bindQRAccount` 只更新目标账号凭据且不新建账号、密文不含明文。
- 仓库外临时目录受控冒烟（假凭据、专用测试 key 与数据库）：登录后右上角显示“欢迎管理员 admin”；编辑模式出现“扫码重新授权”面板与“退出编辑”按钮；退出有未保存更改时弹窗提供“确认退出/留在本页继续”，无更改时不弹窗；保存后停留编辑模式、勾选状态保留、持久横幅提示“对「冒烟测试账号」的修改已保存成功”、服务端持久化与重新进入编辑加载结果一致；编辑模式生成二维码请求体含 `account_id`，真实米哈游 createQRLogin 成功进入 pending，`login_sessions.bind_account_id` 正确入库；DOM 与 API 响应均不含假凭据明文。
- 扫码确认后的真实凭据回写链路未做真实米游社账号端到端验证（需用户真实扫码），单元级已覆盖绑库逻辑。

时间：2026-12-06 17:40（Asia/Shanghai），本机 Windows 工作区。

- 本仓库：`go test ./...` 与 `go vet ./...` 通过；Windows 与 Linux/amd64 binary 均可构建。
- 调度修复验证：`internal/sched` 新增注入时间测试，覆盖下午新增账号自动规划到次日、窗口前增量新增账号、成功 job 归档为 `succeeded`、可重试失败生成 `retry` pending job；`go test ./internal/sched` 通过。
- post-merge CI 范围缺陷复验：原命令 `python scripts/check_commit_messages.py --git-range origin/main..HEAD --repo . --allow-ai-attribution` 在 main HEAD 因 range 为空退出 2；模拟使用 merge 前基点 `4f914a7..HEAD` 后检查通过。
- 受控真实冒烟：使用复制到仓库外的真实 `.env`/SQLite 设置启动服务；登录、账号列表、凭据校验、App-BBS QR 创建与 PNG 接口成功；触发一个真实账号手动签到，运行记录为 `success`，约 52 秒，输出不含 Cookie/SToken 明文标记。完整联调尚未执行。
- 本机 Go 工具链检查：`go version go1.25.10 windows/amd64`。
- Python 参照 fork 复验：`uv run pytest` 结果为 77 passed，2 warnings，耗时约 15.5 秒。
- Python 参照 fork 工作区观察：`master` 与 `origin/master` 同步，HEAD 短 SHA `d265ab8`；本地工作区干净。
- 远端核验观察（2026-12-06）：仓库 `stride-ground/mhy-signin` 存在且为 public；branch protection 回读显示 `validate` required、enforce admins=true、allow force pushes=false、allow deletions=false；PR #1 最终 head 的两组 `validate` check-run 均为 success，PR 已合并。该观察只代表核验时点；后续合并前必须重新查询。
- 阶段 0 本地验证（2026-12-06）：`python scripts/generate_test_vectors.py` 成功生成 7 个 JSON 向量；`python -m json.tool testvectors/ds.json` 通过。
- 本仓库文档治理检查（2026-12-06 14:20 左右）：`python -m py_compile scripts/*.py` 通过；`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py` 均通过；`check_git_policy.py --require-local-identity` 通过（当时尚无 git remote）。

## 未完成/风险

- Go 服务已在线上试运行，但完整真实联调和生产切换验收仍未完成：HTTP API 细节、调度状态映射、通知 digest/rate-limit 语义和错误 shape 需要继续对齐；稳定性、兼容性和完整替换 Python 服务均不做保障。
- 真实每日自动调度窗口、真实凭据刷新回写和真实事件邮件投递仍需继续观察；线上试运行观察不能替代这些验收。
- 自动调度容量仍是 04:30-06:00 半开窗口最多 90 个分钟格；更大账号规模需要另行决策。

## 待决定

1. 当前无阻塞决策；merge/squash、已合并分支清理、延期模块语义、release 文档和远端凭据权威已分别由 D-0013 至 D-0016 记录。

## 下一步

1. 部署 v0.4.0 并继续观察线上试运行；随后补齐接口级测试、修正联调差异，并完成完整真实联调、至少一个自动调度窗口和 SMTP 验收。
