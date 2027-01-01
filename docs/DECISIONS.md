# 决策记录

本文件记录已批准决策、批准证据、替代方案和影响。状态枚举使用机器可读英文：`proposed` / `approved` / `rejected` / `superseded`。

### D-0001：使用 `main` 作为主干并禁止直接修改

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确要求“使用 main 为主分支，main 需要保护，禁止直接 main 修改，需要开分支，CI PR CI 绿再合并进 main”。
- 决策：`main` 是唯一主干分支；功能开发使用短期分支，经 PR 且 required CI 绿后合入；政策上禁止直接 push/直接修改 `main`。
- 影响：仓库初始化后需要把本地 `master` 改名为 `main`；远端 branch protection 按该政策配置。
- 待补充：具体 PR 合并方式和合并后分支清理策略仍待用户确认。

### D-0002：本地 Git 作者身份

- 状态：approved
- 日期：2026-12-06
- 批准证据：本仓库初始提交已按用户既有项目约定使用 `desktop <yjpcrseukw@outlook.com>`，用户本轮要求沿用该治理体系。
- 决策：本仓库本地提交使用 `desktop <yjpcrseukw@outlook.com>`；发现其他作者身份时暂停并询问，不静默改写历史。
- 影响：提交前检查 author/committer；如未来需要 GitHub merge commit 自动身份，必须单独记录。

### D-0003：允许保留 AI 署名

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确说明“保留 ai 署名”。
- 决策：本仓库 commit 可以保留 `Generated with` / `Co-Authored-By` 等 AI 署名；push 前仍检查是否存在敏感信息或非预期作者。
- 影响：commit message checker 使用 `--allow-ai-attribution`；AI 署名不替代作者身份检查。

### D-0004：远端传输与 GitHub API 凭据边界

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户要求创建与本地同步的远端仓库，并沿用与 Python fork 相同的 SSH/分支保护治理方向。
- 决策：Git clone/fetch/pull/push 使用 SSH，优先使用 OpenSSH alias `github-yjp`；PR/API/分支保护等非 Git transport 操作如获授权，可使用 token + HTTPS；不得把 token 写入 remote URL、仓库、日志或文档。
- 影响：设置 remote 前检查 SSH alias；发现 active GitHub CLI 账号与目标账号不一致时，不得错用账号创建远端。

### D-0005：Go 版目标是完整替代并独立演进

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户对目标问题选择“A”，并明确“go 独立演进，只做功能参考与对齐”。
- 决策：Go 版目标是完整替代 Python 社区版 fork 的 Web 服务能力；Python fork 和上游只作为功能参考与对齐来源，不建立逐行同步义务。
- 替代方案：核心功能先行或暂停重写；用户已选择完整替代。
- 影响：第一版范围按 PRD 执行；上游协议变化只在需要时人工评估对齐。

### D-0006：第一版功能范围与延期范围

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确选择“完整 web 导入”；明确“国际服，云游戏，网页端暂时不上，延后移植”；明确“只保留 app_bbs”；按上下文确认验证码 provider/云游戏 Token 捕获器不进第一版。
- 决策：第一版包含完整 Web YAML 批量导入、App-BBS 扫码、米游社社区签到、国服游戏签到、手动/自动执行、通知、审计和管理端能力；国际服、云游戏执行、网页活动、验证码 provider、云游戏 Token 捕获器、旧 `flow=app` 和 Web 扫码 flow 延后或放弃。
- 影响：legacy YAML 中延期模块的配置可能仍被读取或保留，但第一版不得表现为已支持执行；精确 UI/API 提示语义需在 API/data contract 审核门确认。
- 边界：不放弃账号中云游戏 Token 的加密存储/导入能力，但不执行云游戏签到。

### D-0007：部署形态

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确选择“外部”并指定“linux/amd64 systemd nginx 反代”。
- 决策：部署形态为 Linux/amd64 静态 Go 二进制 + 同目录外部 `static/` 前端 + SQLite 数据库；systemd 管理进程；nginx 反向代理 HTTPS。
- 替代方案：`go:embed` 单文件内嵌前端；用户选择外部静态目录。
- 影响：前端更新不需要重新编译二进制，但部署包必须同时包含二进制和 `static/`。

### D-0008：兼容策略为语义兼容

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确选择“语义兼容”。
- 决策：API 路由、方法、JSON 字段、权限、状态码和前端依赖行为保持语义兼容；不要求 FastAPI/Pydantic 错误 body 字节级一致。SQLite 数据、Fernet 加密和 PBKDF2 密码哈希必须兼容；session cookie 是瞬态状态，不要求跨实现兼容。
- 影响：迁移时用户可能需要重新登录，但不能要求重新录入凭据或重置密码。

### D-0009：接受推荐 Go 依赖策略

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户对依赖问题回答“接受推荐”。
- 决策：允许少量静态编译进二进制的 Go module：优先 `modernc.org/sqlite`、`skip2/go-qrcode`、`golang.org/x/crypto`；因完整 Web YAML 导入获批，实施时可增加稳定 YAML parser。避免 CGO。
- 影响：“无依赖”指部署产物无外部运行时依赖，不是禁止 Go module。

### D-0010：放弃 Python Docker buildx 发布路径

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户在 Go 版决策中对 Python Docker 发布配置问题明确选择“放弃”。
- 决策：Go 项目不继承 Python fork 的 Docker buildx 发布路径；部署 artifact 以 Go 二进制和 `static/` 为核心。
- 影响：是否需要 GitHub Release、压缩包或校验和发布流程另行决策；本决策不等于已批准 release/tag。

### D-0011：建立文档治理与 AGENTS 约束区基线

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确同意“先更新文档，做好文档治理”，并在同一轮指定 AI 署名、作者身份、远端传输、主分支保护和 PR/CI 门禁要求。
- 决策：建立根 `AGENTS.md`、状态/决策/Git/commit/CI/安全/部署/信息权威文档；`AGENTS.md` 使用 `CONSTRAINTS` 约束区。约束区未来变更必须被用户明确点名或对应 D/CR 记录覆盖，并在 commit message 中引用相应决策编号。
- 影响：本次创建 `AGENTS.md` 约束区本身就是按 D-0011 批准的初始基线；后续修改不得把模糊指令当作授权。

### D-0012：公开仓库并采用 MIT License

- 状态：approved
- 日期：2026-12-06
- 批准证据：GitHub 私有仓库 branch protection 受套餐限制不可配置后，用户明确选择“改为 public”；随后用户明确选择“MIT”。
- 决策：`stride-ground/mhy-signin` 使用公开可见性；项目许可证采用 MIT License，权威文件为根目录 `LICENSE`。
- 影响：公开仓库使 GitHub Free 可配置 `main` branch protection；后续所有提交、文档、CI 日志和 PR 内容都必须按公开可审计标准处理，严禁提交真实凭据或服务器秘密。
- 边界：该决策只解决仓库可见性和许可证，不改变项目面向熟人社群内部部署的产品定位。

### D-0013：PR 合并方式与已合并分支清理

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确指示“具体是 merge 和 squash 由 agent 自行决定”“已经合并的分支可以被删除”。
- 决策：agent 可按提交历史价值在 merge commit 与 squash 之间自行选择；确认 PR 已合并后，可删除对应本地和远端短期分支。
- 边界：不得删除未合并分支、保护分支或长期分支；删除前必须确认 PR merged 且 `main` 已包含对应结果。

### D-0014：延期模块的数据保留与提示语义

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户对延期模块语义选择“按你建议执行”。
- 决策：国际服、云游戏执行和网页活动相关配置在 YAML 导入/账号数据中应尽量保留；UI/API 必须明确标识“已保存，但当前版本不支持执行”；手动和自动执行只运行第一版支持任务，延期模块不得计入成功、失败或重试；YAML importer 的 warning 可列出延期模块类型，但不得回显秘密或 YAML 原文。

### D-0015：建立 release 流程文档

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确要求“需要 release 流程文档”。
- 决策：建立 `docs/RELEASE.md` 作为 release 流程权威；版本号/tag/release 仍需当次明确授权，文档存在不代表允许自动发布。

### D-0016：issue/PR/CI/merge 流程与远端凭据权威

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确要求把 issue/PR/CI/merge 写入约束，并写清密钥位置以避免远端操作权限/凭据混乱。
- 决策：Git transport 使用 OpenSSH alias `github-yjp`（`github.com`、user `git`、identity file `~/.ssh/id_ed25519_yjp`）；GitHub API/PR/branch protection 使用 Windows Credential Manager 目标 `github-yjp` 中属于 `stride-ground` 的 token；`gh` CLI 当前登录账号不是凭据权威，不得静默使用其他账号或 token。
- 约束区影响：本决策明确授权修改 `AGENTS.md` 约束区，把 issue/PR/CI/merge 流程和远端凭据权威写入核心不变量。
- 影响：远端操作前必须确认凭据；凭据缺失、认证到错误账号或需要切换账号时停止并询问。token、私钥内容不得输出、复制或入库。


### D-0017：GitHub API/PR 操作禁止使用 `gh` CLI

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确指出“gh 登录不是这个账号”，要求“文档写清楚 PR 等不要使用 gh 用 https”。
- 决策：GitHub PR、issue、CI 查询、merge、branch protection、release 等非 Git transport 操作必须使用 Windows Credential Manager 目标 `github-yjp` 中属于 `stride-ground` 的 token + HTTPS REST API；禁止使用 `gh` CLI 执行这些操作。
- 约束区影响：本决策明确授权修改 `AGENTS.md` 约束区中的远端传输约定和远端凭据权威表述。
- 影响：执行 API 操作前可先调用 `/user` 验证 login；若不是 `stride-ground`，停止并询问。token 只能短时存在于内存，不得打印、复制入库、写入 remote URL、issue/PR/log。

### D-0018：编辑既有账号时允许扫码重新授权并直接绑定该账号

- 状态：approved
- 日期：2026-12-06
- 批准证据：用户明确指出“编辑配置时缺少二维码登录，如果原配置登录失效的，无法通过二维码重新授权”，要求在编辑配置中提供二维码重新授权能力。
- 决策：扫码登录会话创建时允许携带 `account_id`，`login_sessions` 新增 `bind_account_id` 列记录绑定意图；扫码确认后若存在绑定意图，凭据（国服 Cookie、SToken、uid/stuid/mid）直接加密写入该既有账号，不再按展示名 upsert，也不创建新账号；未携带 `account_id` 时保持原有按展示名创建/覆盖语义。绑定目标账号不存在时创建会话返回 404；确认时目标已被删除则不写入并给出安全错误提示。
- 边界：扫码绑定在确认时立即生效，不经过编辑表单的“保存修改”与“确认更改凭据”勾选；UI 必须明示该覆盖语义并回显扫码 UID 供用户核对是否扫错账号。本决策只覆盖国服扫码凭据重授权，不改变凭据显式确认、串行签到和 App-BBS 唯一通道等既有约束。
- 影响：数据库 migration 为既有 `login_sessions` 表追加 `bind_account_id` 列（`ALTER TABLE`，可重复执行）；前端编辑模式重新展示扫码面板并切换为重新授权语义。


### D-0019：作者身份与 Git SSH alias 按机器区分

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户在 notebook 机器配置 git 时明确指示“user.name要从desktop改为notebook”，随后明确指示“开分支修正 治理文档错误”。
- 决策：本地提交作者身份按机器区分，邮箱均为 `yjpcrseukw@outlook.com`：desktop 机器使用 `desktop`、notebook 机器使用 `notebook`；Git SSH 使用的 OpenSSH alias 同样按机器区分：desktop 为 `github-yjp`（identity file `~/.ssh/id_ed25519_yjp`）、notebook 为 `github-sig-yjp`（identity file `~/.ssh/id_ed25519_sig_yjp`）；所有 alias 必须认证到 `stride-ground`。新增机器的身份与 alias 取值必须先在 GIT_GOVERNANCE 登记再使用；发现名单外作者身份时仍然暂停并询问。
- 约束区影响：本决策明确授权修改 `AGENTS.md` 约束区中贡献者身份约定、远端传输约定、核心不变量第 12 条和“Git 与提交约束”的机器相关表述（agents 约束区 mutation 覆盖证据）。
- 影响：细化 D-0002 与 D-0016 中机器相关取值；两决策其余部分（邮箱、暂停并询问、token 凭据权威、禁止 `gh`）继续有效。Windows Credential Manager 目标 `github-yjp` 是机器无关的 token 凭据权威，保持不变。

### D-0020：采用主工作区 + 专用根目录 linked worktrees 的并行开发模式

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户明确要求“将本项目变成worktree模式，方便agent并行开发”，要求 worktree 都放在一个新建的、能一眼识别为本项目 worktree 工作文件夹的特定根目录下，并要求检查/补充 worktree 开发规范，至少满足各 worktree 在 push 前拉取最新 `main`、解决冲突后再 push。
- 决策：本项目采用“原主工作区作为 `main` 基准 + 同级专用根目录 `mhy-signin-worktrees` 存放全部 linked worktrees”的布局；并行开发单位是一个任务、一个短期分支、一个 linked worktree、一个主要负责 agent/会话。分支目录命名采用 `<type>--<scope>`；helper 创建的 `<scope>` 不嵌套 `/`。每次 push 前必须 fetch 并同步最新 `origin/main`，解决冲突、重新验证并通过 `scripts/worktree.py check` 后才可 push；未推送分支优先 rebase 保持线性，已推送分支使用 merge 避免改写历史。实现可以并行，集成进 `main` 串行。
- 替代方案：把仓库迁移为 bare repository 并让 `main` 也成为根目录下的普通 worktree；该方案布局更纯粹，但会破坏现有主工作区路径、IDE/信任目录和使用习惯，本次不采用。
- 影响：新增 `docs/WORKTREE.md` 作为 worktree 布局、同步、并行边界和清理规则的权威；新增 `scripts/worktree.py` 提供创建、同步和 push 前检查；新增 `.gitattributes` 固定 Go 源码 LF，避免 Windows autocrlf worktree 中 gofmt 误报；`multi_branch_parallel` 治理谓词由 false 变为 true，`STAGE_GATES` 与治理覆盖 artifact 同步更新。该决策不改变 push、PR、merge、release/tag、远端设置或分支删除需要当次明确授权的边界。
- 约束区影响：无；本次只向 `AGENTS.md` 信息区新增必读入口和文档地图行，不修改 CONSTRAINTS 约束区内容。

### D-0021：管理员可签发限时、限范围的只读日志访问令牌

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户明确要求“管理员可以在webui生成一次性或者不限次数，而是有效期效的token,(1,2,12,24h 四种默认，可以自定义，最短1小时). 授权agent查那些日志或者全部类型日志。以及可查的日期范围或者全部日期日志。agent可以通过这个token 向接口只读的申请需要的日志。用来分析问题，进行运维和debug而无需获得服务器权限”。
- 决策：管理员 WebUI 新增日志访问令牌管理。令牌有效期按整小时配置，默认提供 1/2/12/24 小时并允许自定义，最短 1 小时；UI 提供“一次性”和“有效期内不限次数”两种模式，后端以 `usage_limit` 记录（0 表示不限次数，正整数表示最大成功查询次数）；管理员必须显式选择可查询日志类型，可选择全部类型或子集，并可限制为指定日期范围（起止日期均为闭区间，按服务调度时区解释，默认 Asia/Shanghai）或全部日期。可委托类型为 `run_records`、`audit_logs`、`notification_events`、`schedule_jobs`、`login_sessions`；`login_sessions` 只暴露脱敏状态。agent 使用 `Authorization: Bearer <token>` 调用 `GET /api/agent/logs`，可用 `types` 查询一个/多个已授权类型或 `all`（表示该 token 已授权的全部类型），每次每类最多返回 500 条。该接口不向 agent 提供任何写操作。
- 安全边界：token 明文只在创建响应和创建后的 WebUI 中出现一次，数据库只保存 SHA-256 token 哈希和短前缀；列表、审计、文档和测试不得记录完整 token。管理员可撤销 token；过期、撤销或次数用尽后拒绝访问。agent 查询会消耗次数并写入审计日志。通知邮件 subject/body、扫码 ticket、二维码 URL、设备 ID、凭据密文/明文不得进入 agent 响应。日志访问令牌本身按秘密信息处理，不得放入 URL、issue/PR、截图或公开日志；生产使用必须经 HTTPS。
- 替代方案：让运维 agent 直接登录服务器读取数据库或 systemd journal；该方案扩大服务器权限且难以按类型/日期/次数收束，本次不采用。应用当前没有把 stdout/systemd journal 持久化为应用内日志，因此本功能只委托 SQLite 中已有的结构化运营记录，不声称覆盖服务器进程 stdout。
- 影响：SQLite schema version 提升为 2，新增 `log_access_tokens` 表；管理员 UI 新增令牌生成/列表/撤销；新增只读 agent 查询端点。该决策不放宽 Cookie/SToken/Token/SMTP 密码保护，不改变扫码、签到串行、session/CSRF 或管理员 Web API 边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。


### D-0022：agent 公开服务发现与使用说明能力；`types` 省略默认按授权全部类型处理

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户明确要求“需要一个agent可以访问的公开接口，告诉agent如何使用本项目提供服务的接口。每个对agent提供服务的接口，需要复用本能力，对外提供使用说明。刚合并的日志功能就需要本服务”，并转发日志分支遗留提醒“agent 公开说明页（跨功能公共能力）等你单独立项——立项时可以顺带决定之前提到的设计点：`types` 参数省略时是否默认按授权全部类型处理”，指示实现时注意该提醒；随后用户针对“修改公开页是否需要重新发版”的讨论明确补充“加一个小的运行时公告位，允许用户在webui增删改查”，覆盖编译进二进制的文档无法表达的临时公告/应急提示场景。
- 决策：
  1. 新增无需认证的公开发现端点 `GET /api/agent`（JSON）与 `GET /api/agent/guide.md`（Markdown），内容同源：说明服务身份、版本、认证获取方式、通用约定和每个 agent 能力的完整用法。
  2. 建立“能力注册表”作为跨功能公共能力：`/api/agent` 下的全部接口（含发现端点自身）统一在能力表中登记 method/path/auth/参数/成功响应/错误/示例/边界，HTTP 路由注册和文档渲染都由同一张表驱动；新增 agent 接口只有在表中登记能力才会被路由，从结构上保证“每个对 agent 提供服务的接口都复用本能力对外提供使用说明”。
  3. 首个消费者是 `logs.query`（`GET /api/agent/logs`），其完整使用说明迁入能力表并随发现端点公开。
  4. `GET /api/agent/logs` 的 `types` 参数省略时默认按该 token 授权的全部类型处理，与显式 `types=all` 等价；`types=all` 保留。这是对 D-0021 接口契约细节的修订，`types` 空缺的 403 语义随之取消；其余授权范围、日期、次数语义不变。
  5. 管理员 WebUI 令牌创建成功后，除单独 token 复制外，展示可整体复制的“agent 使用说明”文本块（含该次真实 token、发现文档 URL、curl 示例、授权范围摘要和安全规则），方便管理员一次性转交给运维 agent。
  6. 新增运行时公告位：管理员在 WebUI 对公告增删改查（管理员专属，普通用户不可见不可写；公告是面向公众的服务级内容，不是个人配置），公告实时出现在 `GET /api/agent` JSON 的 `announcements` 数组和 `/api/agent/guide.md` 的公告章节中，不需要发版。公告只覆盖“临时通知/应急提示”场景；接口契约、参数语义等随实现变化的内容仍必须编译在能力注册表中，不得用公告替代文档同步。SQLite schema version 提升为 3，新增 `agent_announcements` 表。
- 安全边界：发现端点只输出静态使用说明与非秘密配置事实（服务版本、调度时区）；不输出运营记录、token 元数据、任何秘密，也不做“携带 token 时返回该 token 授权范围”的内省（保持端点纯静态、避免次数消耗语义模糊）；响应使用 `Cache-Control: no-store`。能力文档中的 curl 示例一律使用 `<token>` 占位符；只有管理员创建令牌后页面中一次性显示的说明块包含真实 token，该说明块整体按秘密信息处理。发现端点公开的是接口文档而非数据，不改变“token 只在 HTTPS + Authorization 头使用”的边界。公告位是发现端点中唯一的运行时内容：创建/更新时服务端校验并拒绝高置信度秘密形状（日志 token 明文形状、`enc:v1:` 密文信封、cookie/token 赋值形状、私钥块等），公开输出不包含发布者用户名（避免暴露登录账号名），公告 CRUD 要求管理员 session + CSRF 并写审计；WebUI 必须以纯文本转义展示公告，公告输入面板必须明示“内容公开、禁止写入秘密”。公告校验只是纵深防御，不替代管理员自律。
- 替代方案：OpenAPI/Swagger 文档——对 LLM 运维 agent 过重且引入额外依赖与维护面；每个端点用 OPTIONS 或响应头自描述——发现性差、不利于 agent 一次性集中阅读。均不采用。
- 影响：新增两个公开无认证端点（仅静态文档）；`GET /api/agent/logs` 行为微调（`types` 省略不再 403）；admin UI 增加令牌使用说明块；新增 `internal/buildinfo` 保存与 `VERSION` 文件同步校验的服务版本常量；SQLite schema version 2→3，新增 `agent_announcements` 表与管理员公告 CRUD API。不放宽任何凭据/token 保护边界，不改变管理员 API、扫码、签到串行或调度边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0023：社区签到 captcha 按风控状态引导，板块选择可见且默认仅大别野

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户在真实对照后明确结论“说明与配置无关，单纯是风控因素”，随后明确要求废弃实验分支，从最新 `main` 开新分支实现：WebUI 可勾选社区签到板块且默认只勾选大别野；签到结果显性展示模块明细；修复扫码后签到选项被重置；captcha 在 WebUI 和邮件中明确提示去官方 App 手动验证；整理本次排查经验。
- 决策：2026-12-09 社区签到 captcha 定性为米游社风控/人机验证状态，不采纳旧实验分支中的扫码 profile、稳定设备 ID、`device_fp` 或社区版本号改动作为修复。产品响应改为：社区签到板块在 WebUI 可见、可选择、可保存、可回显，默认仅大别野；最近签到结果可点击展开模块明细；扫码添加账号时保留用户已选择的非凭据配置；社区 captcha 的 WebUI 与邮件明确引导用户到官方米游社 App 手动完成打卡/签到和人机验证，并说明重新扫码通常不能解除风控、不要连续重试。
- 替代方案：继续对齐设备指纹/扫码 profile 或接入验证码 provider；前者未被真实对照证明有效，后者仍属于明确延期范围且需要单独产品、安全和合规评审，本次均不采用。
- 影响：`RESEARCH.md` 新增本次风控调查经验；旧实验分支 `docs/captcha-risk-research` 的本地改动废弃，不作为修复依据。本决策不改变签到串行、不接入打码、不放宽凭据保护边界，也不授权 push/merge。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0024：异常操作指引使用单一权威对照表，内部重试状态不直接展示给普通用户

- 状态：approved
- 日期：2026-12-09
- 批准证据：用户在审阅异常指引缺口时明确要求“针对各异常配置合适的提示”，涉及重试机制时要区分等待自动重试和最终需要人工处理；随后明确指出前端提示不应写死，而应“由一个权威对照表来维护”，并进一步要求“终态和过程态不应该对普通用户展示”，用户只需要知道当前情况和接下来怎么做。
- 决策：建立 `internal/guidance/registry.json` 作为异常分类、匹配条件、可重试性和操作文案的唯一权威对照表。后端用同一份 registry 渲染 WebUI `latest_run.guidance` 与用户/管理员邮件建议；前端只渲染后端返回的 title/tone/text，不在 JavaScript 中另写异常处理文案。`manual`、`retry_pending`、`retry_final` 等内部状态只用于选择文案，不以“过程态/终态”等术语直接展示给普通用户。
- 替代方案：前端硬编码提示——已证明容易漏掉异常类型并造成前后端不一致，不采用；前端拉取 registry 后自行分类/拼接——虽同源但仍会在 JS 与 Go 中复制组合逻辑，长期可能漂移，不采用。
- 影响：账号列表 API 的 `latest_run.task_results` 增加 `issue_key`，`latest_run` 增加已渲染 `guidance`；runner/scheduler 在通知事件中传递结构化 issue keys；通知测试向量生成脚本从 registry 提取文案。本决策不改变自动重试次数、captcha/credential_expired 不重试、签到串行或凭据保护边界，也不授权 push/merge。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0025：签到实现插件化架构（外部 Go 可执行插件 + 宿主能力契约）

- 状态：approved
- 日期：2026-12-10
- 批准证据：用户调研结论后指示"按推荐形成一份迭代计划文档和契约文件"；第一轮审计中逐项确认八个开放问题处置并明确"问题2和7同意推荐""确认"；外部审计四轮后指示"阅读审计意见，批准进治理"。完整决策点、裁决与处置留痕见 `docs/PLUGIN_PLAN.md` §2/§11/§12。
- 决策：签到协议实现改为插件化——可信外部 Go 可执行插件 + 版本化 manifest + 宿主能力契约（`plugin_api=1`，权威 `docs/PLUGIN_CONTRACT.md`；迭代路线权威 `docs/PLUGIN_PLAN.md`）。七个关键决策点：P-1 外部 Go 可执行插件（排除 Go 原生 plugin/Starlark/WASM）；P-2 CI 构建 + 管理员受信拷贝分发，禁止 Web 上传/自动更新；P-3 秘密不出宿主进程，插件经 `{{$secret:name}}` 标记引用、宿主发请求前注入；P-4 首阶段 BBS 先行、游戏第二阶段复用；P-5 执行插件可替换、认证 custody 留宿主；P-6 插件包不可变、版本并存可回滚；P-7 `reauth_required` 独立语义。四项审计裁决：A1 串内插值（组合模板归插件）；C3 reauth 通知复用凭据失效族（邮件标题沿用、专属措辞在正文/Web）；D5 失效 fail closed 不自动回退 + 每日一次管理员告警；B3 脱敏修复随 Phase 1。两项用户可见确认：reauth 邮件标题沿用凭据失效族文案；Phase 4 新增游戏初期仅通用指引兜底。
- 替代方案：Go `-buildmode=plugin`（与 CGO_ENABLED=0 静态部署冲突、工具链耦合严格）；Starlark 脚本（更安全但表达力不足、宿主能力 API 成本不显著更低）；WASM（隔离强但宿主桥接与编译链成本最高）；仅外置 profile（覆盖不了流程级协议漂移）。均不采用，理由见 PLUGIN_PLAN §2。
- 残余风险（显式接受）：①插件是可信代码而非沙箱内代码，与服务同用户运行，恶意插件理论上可读同用户文件——缓解为受信分发 + 选择时 hash 入库 + 执行前复验 + 最小环境 + 输出脱敏；②R1：秘密可被插件放进任意 header 发往任意白名单主机，`network_hosts` 是唯一出站约束；③R2：`reason_code` 推荐词表外自定义 code 仅获通用指引兜底。
- 影响：部署形态在 D-0007 基础上演进（新增 `plus/` 插件目录，纳入备份/回滚）；凭据进程边界表述演进（秘密明文仍只在宿主进程，插件进程不含明文）；不放宽串行签到、captcha/凭据失效不重试、不打码、不代理密码登录等既有不变量；打码 provider 与新认证 flow 仍属单独评审范围。实施按 PLUGIN_PLAN Phase 0~5 推进，验收节点见 CR-0001。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0026：reference 插件独立 release 与宿主 full bundle 分层发布

- 状态：approved
- 日期：2026-12-10
- 批准证据：用户明确要求“1.插件独立tag/release 2.需要将只发布宿主 和发布完整携带全部插件的包区分开。 一般情况下只更新宿主 但是某些大版本是可以发布一个完整携带全部插件的版本。携带插件发布版本携带的插件必然是最新的。需要完善ci 本次需要发布一个携带全部插件的版本”。
- 决策：
  1. reference 签到插件采用独立于宿主的版本与 release 生命周期：插件版本权威为 `plugins/<plugin-id>/plugin.json` 的 `version`，插件 tag 固定为 `plugin/<plugin-id>/v<version>`；插件修复或协议适配不要求发布宿主 tag。
  2. 宿主 release 产物分为默认 host-only 包与非默认 full 包。host-only 文件名保持 `mhy-signin-vX.Y.Z-linux-amd64.tar.gz` 且不得包含 `plus/`；full 文件名固定带 `-full` 后缀，只有在用户明确指定的里程碑/大版本发布。
  3. full 包必须从目标 release commit 重新构建宿主与当前仓库全部 reference 插件，不复用陈旧 artifact；不得手工挑选导致漏包。`plus/REFERENCE_PLUGINS.json` 与 `release-manifest.json` 记录携带插件版本，作为“携带插件必然最新”的机器可审计证据。
  4. 插件 artifact 不可变：`plugins/<plugin-id>/` 或共享 `pluginapi/` 变化必须提升受影响插件 version；同一 `(plugin-id, version)` 只允许发布一次，错误通过新版本修正。源码 manifest 中的 artifact hash 只保留零占位符，真实 hash 在打包时写入。
  5. CI 只批准构建与复核 artifact，不批准自动 release/tag/CD。release/tag 仍需当次明确授权，并继续使用既定 Git/API 凭据边界。
- 替代方案：宿主与插件永远绑定同一版本——会违背插件化“协议漂移不重发宿主”的目标，不采用；插件完全随宿主 full 包分发、不提供独立 release——无法支撑高频协议漂移，不采用；自动 tag 触发发布——当前缺少额外评审，不采用。
- 影响：更新 RELEASE/VERSIONING/DEPLOYMENT/CI_CD；新增 `scripts/package_release.py`、`scripts/check_release_artifacts.py`、`scripts/check_plugin_versions.py`；CI 增加 artifact 构建复核和插件 version 提升检查。不改变 Web 上传/自动更新禁令、插件选择 hash 钉住、fail closed、签到串行或凭据保护边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0027：Web 登录用户删除采用用户名释放的归档软删除

- 状态：approved
- 日期：2026-12-10
- 批准证据：用户明确要求“用户创建之后不能删除……需要能在webui上删除已创建的用户。数据库你可以通过归档来实现软删除。但是不要真删掉。如果真要删除，不允许通过webui操作。而应该由dba去数据库操作”，并进一步明确“用户名删除以后就可以释放了，但是归档的时候用户名要加上uid之类的。防止多个相同用户名不能归档”。
- 决策：管理员 WebUI 提供“归档删除”，语义为软删除：保留 `web_users` 行作为审计记录、写入 `archived_at`、把用户名改名为带用户 id 与唯一后缀的归档名，从而释放原用户名供后续重新创建；归档用户不能登录、不能通过 WebUI 修改或恢复，WebUI 不提供物理删除。物理删除只允许 DBA 直接操作数据库。禁止归档操作者本人或最后一个启用管理员。session 绑定用户 id，避免原用户名被重新创建后旧 session 继承新用户身份。
- 替代方案：保留原用户名并永久占用——不能满足用户名释放要求，不采用；物理 DELETE——丢失审计且用户明确禁止，不采用；WebUI 恢复归档用户——当前不作为已批准能力，确需恢复时创建新用户或由 DBA 处理。
- 影响：SQLite schema v6 为 `web_users` 增加 `archived_at`；登录/session 校验同时检查用户 id、enabled 与归档状态；管理员用户列表展示归档状态；归档操作写 `user.archive` 审计，detail 包含原用户名与归档用户名。不影响签到账号、插件、凭据加密或 release 边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0028：插件传输纠错提升为 plugin_api=2，不保留 v1 兼容包袱

- 状态：approved
- 日期：2026-12-11
- 批准证据：用户指出“上游给出的大小都可以，我们自己内部系统不支持”是削足适履，要求“应该修正协议”，并明确“现在才是第一个版本，如果有技术债，即使解决掉，没什么成本，不要越积越高”。
- 决策：
  1. 插件契约从 `plugin_api=1` 提升为 `plugin_api=2`。当前宿主只执行 v2 artifact；v1 artifact 因保留 hardcoded 256 KiB 传输假设而明确 fail closed，不做静默兼容。
  2. v2 移除 `body_json`。`body_text` 是响应体唯一权威表示；`body_json` 只是同一份 JSON 的重复编码，会增加帧体积且不增加信息。
  3. 单条 NDJSON、插件 stdout 总量、单个上游响应体、capability 调用次数、日志字节数和执行秒数上限改为宿主部署配置：`MHY_PLUGIN_MAX_MESSAGE_BYTES`、`MHY_PLUGIN_STDOUT_BYTES`、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`、`MHY_PLUGIN_MAX_LOG_BYTES`、`MHY_PLUGIN_RUN_SECONDS_CAP`；宿主把这些非秘密生效值放入插件进程显式最小环境，并在 `run.limits` 中告知插件执行期所需值。它们不再是随 `plugin_api` 写死的协议常量。
  4. 宿主启动时必须校验这些配置为正整数、`max_capability_calls <= 200`、`run_seconds_cap <= 900`，且 `max_message_bytes >= 2 * max_http_response_bytes + 256 KiB`，为外层 JSON 字符串转义、响应头和信封开销预留空间。配置无效时拒绝启动，不静默降级。
  5. 在通过校验的配置范围内，上游响应必须完整穿过宿主/插件传输层；宿主不得为了适配内部帧截断响应体。只有上游响应本身超过显式 `max_http_response_bytes` 边界时才允许截断并标记 `truncated`。若实现错误或异常内容仍导致无法编码，宿主返回 `error.kind=limit` 并记录管理员诊断，不得归类为插件崩溃。
  6. reference 插件因共享 ABI 变化同步提升版本：`bbs-mainline` 1.0.2、`game-cn-mainline` 1.0.1。
- 替代方案：保留 v1 兼容模式——会永久携带双上限/双表示的技术债，且用户明确不要求兼容，未采用；响应分片/流式 capability——适合未来多 MiB 或二进制大 payload，但当前 `http_json` 边界为可配置 1 MiB 级 JSON 元数据，单帧配置校验更简单，本次不引入额外状态机；简单调大固定常量——仍未解决配置化和上限不一致根因，未采用。
- 影响：更新 PLUGIN_CONTRACT/ARCHITECTURE/.env.example/CHANGELOG；`scripts/package_release.py` 只接受 `plugin_api=2` 插件包。部署宿主与 v2 插件后，旧 v1 插件选择会 fail closed，管理员必须扫描并显式选择/灰度 v2 插件版本。该决策不改变签到串行、凭据 custody、captcha 语义或不打码边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0029：插件诊断链结构化修复——runtime_error 持久化、stdout 桥接、agent 通道诊断类型

- 状态：approved
- 日期：2026-12-11
- 批准证据：v0.8.0 生产故障排查中用户指出“为什么不从日志里读取必要的错误报告？是日志还不够完善吗？”，并在助手核实诊断链缺陷后明确选择“结构性修复”；v0.8.1 修复验证后用户再次确认“继续推进结构性修复”。
- 背景：v0.8.0 部署后插件毫秒级失败，但宿主计算的 `RuntimeError` 详情（能区分 `start plugin: fork/exec`、`plugin exited without result`、`write capability response` 等完全不同根因）只用于标记状态后被丢弃，`run_plugin_debug` 无列持久化；错误从不写 stdout，journalctl 天然为空；`InsertRunPluginDebug` 写入错误被 `_ =` 静默吞掉；agent 日志接口五类日志完全不暴露诊断层。生产根因（相对插件根 spawn 必败）最终只能靠手动服务器实测定案。
- 决策：
  1. `run_plugin_debug` 增加 `runtime_error` 列（schema v7），执行前失败（包缺失/hash 不匹配）与执行中失败（启动/协议/超时）的宿主侧失败详情统一持久化；写入前与 stderr 一样按账号秘密值脱敏。
  2. 插件运行失败同时写一行脱敏日志到服务 stdout（`插件运行失败 run=<id> kind=<kind> plugin=<id>@<version> runtime_error=<原因>`），使 journalctl 等进程日志层第一现场可见；诊断写入失败时同样写 stdout 而不是静默吞掉。
  3. agent 日志接口新增可选类型 `plugin_diagnostics`：按时间范围暴露诊断子集（run_id/kind/plugin 身份/status/runtime_error/stderr_safe 摘录），**不含 transcript**——上游响应 body 仍仅限管理员 WebUI。该类型与其他类型一样需要管理员在 token 上显式授权，无授权请求返回 403。
  4. 管理员 WebUI 运行详情的插件调试区域把 `runtime_error` 提升为醒目展示（此前即使渲染也只有空 transcript/stderr，无有效信息）。
- 替代方案：把诊断并入 `run_records` 输出——无法做到显式 scope 授权分离，且会放大所有既有 token 的暴露面，不采用；暴露完整 transcript 给 agent——上游 body 含账号内容，超出必要范围，不采用。
- 影响：SQLite schema v7；agent 服务发现文档类型列表与说明更新；不改变凭据 custody、插件契约或传输边界。后续插件失败排查闭环：run_records 定位失败 run → plugin_diagnostics 取 runtime_error/stderr → 必要时管理员 WebUI 看 transcript。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0030：管理端日志浏览采用兼容式服务端筛选/分页，直接测试邮件与手动日报计入通知记录

- 状态：approved
- 日期：2026-12-11
- 批准证据：用户要求 README 诚实重写、用户管理操作区美化、归档用户默认不混入日常列表、用户行为审计和通知发送记录支持筛选/分页且默认只看当天；随后明确“如果需要修改api更好，你提出来，我来审批”。助手提出兼容式加法 API、单行“操作”菜单、归档折叠入口、额外样式/cache-buster 修正、锚点导航以及把测试邮件/手动日报计入通知记录后，用户逐项批准：“1.A 2.A 3.A 4.A 5.做锚点导航 6.将测试日志和手动日报也计入发生记录”（其中“测试日志”按上下文指管理员手动发送的测试邮件）。
- 决策：
  1. `GET /api/admin/audit-logs` 保持数组响应主体兼容，新增可选 `date_from/date_to/actor/action/include_read/limit/offset` 参数；`GET /api/admin/notification-events` 保持数组响应主体兼容，新增可选 `date_from/date_to/account_id/event_type/status/limit/offset` 参数。分页元数据通过 `X-Total-Count`、`X-Limit`、`X-Offset` 响应头返回，`limit` 最大 500；日期必须成对提供并按服务调度时区解释为闭区间日期。
  2. 管理端通知记录由后端统一填充 `account_display_name`；无关联账号的系统/管理员通知按空账号语义筛选和展示。邮件 `subject/body` 仍不进入管理 API JSON。
  3. 管理员手动发送测试邮件和手动日报时，无论 SMTP 投递成功或失败，都同步写入 `notification_events`，事件类型分别为 `test`/`digest`，记录最终 `sent/failed`、投递时间和安全错误摘要；这不是队列语义变化，也不改变既有失败/验证码/凭据失效/成功通知的调度投递规则。
  4. 管理 WebUI：登录用户操作收纳为单行“操作”菜单；归档用户默认不出现在日常用户表，只保留默认折叠的只读查看入口；审计和通知默认按当天查询，用户显式切换“全部历史”后才取消日期限制并继续分页；管理页增加锚点导航。
  5. README 从“上游 Python 项目的 Go 重写版”修订为“起初参考上游、现在独立演进的熟人社群签到管理平台”，必须同时诚实列出继承/参考语义与独立演进能力，不声称上游背书或持续逐行同步。
- 替代方案：前端-only 拉取最近 N 条后本地筛选/分页——不是真正完整历史分页且浪费传输，未采用；归档用户继续混在日常表——违背用户日常管理目标，未采用；隐藏归档用户且不留入口——会削弱审计可见性，未采用；新增 schema 或改认证/权限模型——本需求不需要，未采用。
- 影响：无数据库 schema 变化；不改变认证、CSRF、权限、签到执行、调度、插件、凭据或通知投递安全边界。实现中顺带修复静态 CSS 变量 `--line` 缺失、静态资源 cache-buster 过期以及手动日报按钮未提交 recipient 导致无法触发后端记录的问题。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0031：agent 插件观测与显式高风险调试 transcript 双层授权

- 状态：approved
- 日期：2026-12-14
- 批准证据：用户复盘上一轮 agent 只能要求管理员手工复制 WebUI transcript 的问题后，明确指出日常运维与开发 debug 是两种需求：风控/协议排查需要 agent 看到除凭据秘密外的原始回执，管理员应能显式配置 debug 权限 token；随后用户审核并“方案整体通过”，同时修正不得新增加 24 小时有效期硬门禁，token 有效期继续交由管理员按任务决定。
- 关联变更：[CR-0002](changes/CR-0002.md)
- 决策：
  1. agent 日志接口新增 `plugin_observations` 类型，作为日常运维/实验归因投影：服务端从既有插件 transcript 派生插件日志摘要、capability 调用摘要、设备/fp 存在性、挑战/任务白名单事实和 `signin_evidence` 机器分类；不输出上游 body 原文、请求/响应头原文、设备 ID/fp 原值或 gt/challenge 原值。
  2. agent 日志接口新增 `plugin_debug_transcripts` 类型，作为显式高风险开发调试授权：返回已存储 transcript 的原始 entries，可能包含上游原始 `body_text`、完整请求 path/query、设备 ID/fp、gt/challenge、挑战材料和账号相关内容/标识。Cookie、SToken、LToken、ticket、云游戏 token、SMTP 密码、加密密钥、日志 token 等凭据秘密仍不得输出；输出前继续做凭据形状/秘密材料 redaction。
  3. `plugin_debug_transcripts` 必须作为独立类型由管理员单独勾选授权；管理端“全部常规类型”不得隐式包含该高风险类型。已显式包含该类型的 token 使用 `types=all` 时可以查询它。包含该类型时单次 `limit` 最大 20，未显式指定 `limit` 时默认降为 20，并支持 `run_id` 精确复查。
  4. `GET /api/agent/logs` 新增可选 `run_id` 参数，适用于 `run_records`、`plugin_diagnostics`、`plugin_observations`、`plugin_debug_transcripts`，用于精确复查某个 run，避免拉取大量无关记录。
  5. `signin_evidence` 用于区分真实写通过和已签假绿：`write_confirmed` 只授予“预查未签 → signIn retcode 0 → 回读已签”；`write_accepted` 表示写提交被接受但无完整回读；`already_signed`/`already_signed_inferred` 不得当作写通过；证据不足必须保守输出 `unknown`。该投影只读解析既有 transcript，不修改签到行为、插件契约、插件 artifact 或实验流量。
  6. token 有效期规则维持 D-0021：1/2/12/24 小时只是默认选项，管理员仍可自定义更长的整小时数；本次不新增 24 小时硬上限。高风险 debug token 的有效期、次数、日期范围和类型组合由管理员按排查任务显式把控，泄露后应立即撤销。
- 替代方案：只开放最小化投影——无法满足协议漂移/风控 debug 对原始回执的需要，未采用；直接把所有 transcript 无差别纳入既有 `plugin_diagnostics`——会 retroactively 扩大旧 token 权限且混淆日常/调试边界，未采用；只调大 `output_tail_safe`——仍无结构化证据且会扩大普通用户可见面，未采用；强制 24 小时上限——用户明确否决，未采用。
- 影响：修订 D-0021 的泛化设备/原文边界、D-0029 与 PLUGIN_PLAN 中“transcript 不纳入 agent 日志令牌 API”的 v1 边界；raw transcript 仍不进邮件、不向普通用户展示，也不进入 `plugin_diagnostics`/`plugin_observations`，只能经管理员显式授权的 `plugin_debug_transcripts` token 读取。无数据库 schema 变化；既有短 token 不自动获得新增类型。公开 `/api/agent` 能力文档必须与实现同源更新。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0032：BBS 社区签到 1034 采用人机协作恢复路线——一次性邮件链接 + 专用恢复会话 + 官方 Geetest 验证中继

- 状态：approved
- 日期：2026-12-18
- 批准证据：用户在研读验证码调研结论后主动提出方向：“能否实现给用户发失败提醒时带一个跳转链接……本服务等价于一个中转……是否可行？”；随后细化要求“不要让用户手动输入密码……原url带验证信息……用户只需要点击登录即可……中继页面确认登录后跳转到专属的页面，不要进入正常的登录webui……当前只处理bbs签到1034的问题”；在助手指出可重复 bearer 链接的重放风险并给出“一次性 bootstrap 密钥 + 2 小时专用 session cookie 接力 + 重发邮件兜底”的修正后，用户确认“可以 写成正式cr。按这个方向来迭代”。
- 关联变更：[CR-0003](changes/CR-0003.md)
- 背景：专题调研（`docs/research/2026-12-15-captcha-solver.md`）确认社区签到硬 `1034` 有公开协议链路，且 AstrBot 米游社插件、GT-Manual 等公开项目已验证“用户浏览器完成官方 Geetest + 服务端中继验证结果并继续原请求”的模式可行。该路线不需要 solver key、按次付费或向第三方打码平台共享挑战材料；真人验证信号比 solver 农场信号更符合风控设计意图。同时必须承认：Geetest 行为采集必然发生在用户浏览器，无法也不应追求“让米哈游以为验证由服务器完成”；服务器端远程浏览器路线工程复杂、headless 指纹可疑且违背单二进制部署形态。
- 决策：
  1. 产品路线：对 BBS 社区签到硬 `1034` 实现人机协作恢复，不引入商业/自托管 solver；solver/打码 provider 仍是 PLUGIN_CONTRACT 非目标。范围仅限 `mihoyobbs` 社区签到；游戏签到内嵌风控、米游币其他写任务、登录/AIGIS 场景不覆盖。`captcha` 不自动重试的调度语义不变，恢复只能由用户显式动作发起；官方 App 手动验证保留为最终兜底。
  2. 邮件 bootstrap：captcha 通知邮件携带 `<public_base_url>/recover/<recovery-id>#k=<一次性随机密钥>` 链接；密钥为 ≥128 bit opaque 随机值、后端只存哈希、置于 URL fragment、GET 无副作用、显式点击 POST 兑换、兑换即消费不可重用、固定小时级 TTL（默认 24 小时自签发起算，不以自然日为准）。新增 `public_base_url` 部署配置，未配置时邮件不含链接并退化为既有指引；管理员通知不携带用户恢复链接。
  3. 专用 recovery session：兑换后签发窄权限会话 cookie（`HttpOnly; Secure; SameSite` 严格、path 限定、`Max-Age` 2 小时），状态落 SQLite 使服务重启不丢；会话只能查看本次恢复脱敏信息、启动恢复、轮询状态、提交验证结果、查看结果，不得访问正常 WebUI 的任何其他能力，也不得与正常 session 转换。中继页先查 session 再看 fragment，同浏览器刷新/误关/重复点击邮件链接均可续入；跨设备/过期由“重新发送恢复邮件”入口兜底（邮件只发往账号登记邮箱）。
  4. 专属恢复页：独立于正常 WebUI，用户显式点击“开始签到恢复”后才创建挑战；官方 Geetest v3/v4 组件在用户浏览器执行；浏览器绝不接触 Cookie/SToken/LToken/ticket/密钥，只接触挑战材料与一次性 validate；validate/seccode 按敏感一次性材料处理，不落日志/邮件/用户可见输出，transcript 按契约脱敏。
  5. 两阶段非阻塞执行：阶段一快速 run 重试 signIn（已成功则直接恢复完成，不再要求过码），`1034` 时创建挑战并落库后插件以交互待续结果退出；等待期间 runner 不被占用；用户提交后阶段二新 run 完成 `verifyVerification` 与带 `x-rpc-challenge` 重试。两阶段都经同一串行 runner 队列，签到不并发不变量保持。PLUGIN_CONTRACT 加法演进结构化 challenge 输出、resolution 输入与敏感材料脱敏规则，契约条文实施阶段评审落定。
  6. 挑战纪律：challenge 只在用户点击开始后创建；一次性语义，失败/过期/中途刷新不重用，每次会话最多刷新 3 次；v3/v4 自动识别，未知形态保守失败；同一账号同一时刻至多一个活跃恢复。
  7. 归因与验证：恢复成功以 `signin_evidence` 的 `write_confirmed` 为准，`already_signed` 不算恢复成功；实施后按试点指标（验证完成率、verifyVerification 通过率、write_confirmed 率、7 日复发情况）观察，不承诺降低后续风控。
- 替代方案：商业/自托管 solver——费用、solver key 秘密模型、第三方共享与契约冲突，且 solver 农场信号在风控眼里更可疑，未采用；服务器端 headless/远程浏览器执行 Geetest——工程复杂度高、自动化指纹可疑、违背单静态二进制部署形态，未采用；可重复使用 2 小时 bearer 链接——重放面大且不必要：session cookie 已覆盖同浏览器误关/刷新/重复点击，跨设备由重发兜底，未采用；自然日 24 点失效——有效期随签发时刻极度不均且受通知投递节流影响，改为固定 TTL，未采用；插件进程同步阻塞等待用户——会占用串行 runner 阻塞后续账号，改为两阶段，未采用；维持只引导官方 App——用户摩擦大，保留为兜底而非主路径。
- 影响：captcha 事件用户路径、通知邮件内容（首次含链接）、认证边界（新增一次性操作授权凭证类别）、执行架构（交互式两阶段恢复）、PLUGIN_CONTRACT 附录 C 指引语义与交互机制、数据库 schema（新增恢复状态表）均发生实质变化，权威范围与不变量以 CR-0003 为准；实施时需同步修订 `SECURITY.md`（magic link 凭证类别）、`docs/ARCHITECTURE.md`（恢复数据流）、`docs/PLUGIN_CONTRACT.md`、`internal/guidance/registry.json` 指引文案。部署形态不变（单二进制 + SQLite），但前端首次引入运行时加载的第三方官方 Geetest JS，需在恢复页以独立 CSP 最小化放行。不改变凭据 custody/加密边界、签到串行不变量、国际服/云游戏延期边界。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。magic link 不是米哈游密码登录主流程的反向代理，不触及核心不变量第 8 条。

### D-0033：通知设置审计拆分为普通布尔层与显式授权的非秘密配置详情层

- 状态：approved
- 日期：2026-12-21
- 批准证据：用户在复盘 `public_base_url` 首次生效时间无法由审计证明后，明确要求“另开一个分支”修复，并指定“普通层记录true和false即可。但是需要一个高权限的审计层，记录这种真实的非机密配置信息。用来排除是否是错配了url导致的一系列故障。也符合现在两层日志的架构。”
- 关联变更：[CR-0004](changes/CR-0004.md)
- 决策：
  1. SQLite schema v9 为 `audit_logs` 增加 `detail_json_privileged`，与既有 `detail_json_safe` 在同一审计行内分离保存；普通审计读取链路继续只使用 `detail_json_safe`，既有行默认 `{}`。
  2. 通知设置成功保存写 `settings.notifications.update` 审计时，普通层只记录布尔状态：`public_base_url_present`（请求是否携带字段）、`public_base_url_configured`（保存后的有效值是否非空）、`public_base_url_changed`（规范化前后值是否变化）。比较使用规范化后的有效值，尾部斜杠和首尾空白不构成逻辑变化。
  3. 高权限层在同一审计行记录白名单非秘密配置原值；当前唯一白名单字段是 `public_base_url` 的规范化 `before`/`after`。即使 PATCH 未携带该字段，也记录保存后仍生效的当前值，以便判断其他通知设置保存是否意外改变它。
  4. agent 日志接口新增 `audit_logs_privileged` 类型：必须管理员单独显式勾选，不随“全部常规类型”自动授权；它返回与普通 `audit_logs` 相同的审计行并额外输出 `detail_privileged`。普通 `audit_logs` 永不输出 `detail_privileged`；既有 token 不自动获得新增类型。
  5. 管理员 WebUI/管理 API 属于全权限操作面，可把普通详情与高权限详情并排展示给管理员；委托给 agent 时仍必须由 token 类型显式授权。该模式沿用插件调试 transcript 的日常/高权限双层思想，但不把非秘密配置原值等同于高风险协议原文。
  6. `detail_json_privileged` 不是秘密通道：SMTP 密码、Cookie/SToken/LToken/ticket/云游戏 token、加密密钥、日志 token 和其他凭据秘密永远不得写入。后续若要扩大非秘密配置白名单，必须先评审该字段的私密性并同步 SECURITY/ARCHITECTURE/TEST_PLAN 与 agent 文档。
  7. 422 校验失败不改变配置，本次仍不写成功审计，也不新增失败尝试审计；是否审计失败尝试是独立语义变化，需另行决策。
- 替代方案：只在普通审计 detail 中记录真实 URL——会把配置原值暴露给所有既有 `audit_logs` token，违背最小授权，未采用；另建独立敏感审计表——理论上隔离更强，但需要额外的关联写入和查询；在本威胁模型下数据库文件本身已是受限资产，同行双列与同事务两行对 agent 输出授权没有实质差别，同行双列迁移和查询更简单，未采用；记录全部通知配置原值——SMTP 用户名、邮箱和 host 超出本次排障必要性且可能暴露更多运营元数据，未采用；审计 422 失败尝试——有助于诊断输入错误但会扩大审计语义并需定义失败动作/限流噪声，本次不单方面扩大。
- 影响：SQLite schema v9；`audit_logs` 普通输出契约保持布尔化，新增显式授权 `audit_logs_privileged` 类型；管理端令牌 UI、创建后使用说明、管理员审计展示、公开 `/api/agent` 同源文档、SECURITY/ARCHITECTURE/PRD/TEST_PLAN/CHANGELOG 均需同步。既有 token 不 retroactively 扩大权限，既有审计行也不 retroactively 补齐配置历史。凭据 custody、加密边界、签到串行、通知投递和恢复链路语义不变。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。
### D-0034：社区签到变体实验收尾——风控与实现方案无关、B 组行为模型移植 mainline、实验素材归档

- 状态：approved
- 日期：2026-12-26
- 批准证据：用户在 2026-12-25 明确“几个不同的米游社签到方案实验 issue 可以收尾了。经过测试与签到方案无关，是否风控似乎与 IP 强相关”，要求查看日志确认后选择一个方案转正、其余方案代码作为实验证据归档、二进制不进 git；2026-12-26 用户对执行计划逐项裁决：转正形态选“B 行为移植进 mainline（保留帖子任务）”、EXPLOG 不进公开仓库、生产设备身份数据保留不回滚、仅清理实验相关分支。
- 决策：
  1. **归因定论**：2026-12-12 至 12-25 生产对照实验（控制 mainline / A 组 MiyoQian 全套 / B 组 BetterGI 极简 / 观测组，9 账号）证明社区签到风控触发与签到实现方案无关——四种实现在 13 个批量日完美同步翻转（全过或全 captcha），插件跨账号轮换不打破同步；真人交互验证后次日仍全组 captcha，否定“手动验证清零风控”假说；fp/设备身份/写足迹/协议指纹均无可测效应。风控开关由全部账号共享的外部因素驱动，用户 infra 侧观察定性为出口 IP 强相关；日志侧证据与该定性一致（日志本身不直接观测 IP）。今后不再以“降风控”为目的调整签到实现的行为/指纹变量；风控的产品响应仍是 CR-0003 人机协作恢复 + 官方 App 兜底指引。
  2. **转正方案**：B 组行为模型移植进 reference 插件 `plugins/bbs-mainline` 演进——逐板块预查布尔状态、已签/不确定不写、写后回读确认、挑战即停；保留帖子任务能力。其价值与风控无关：唯一能产出 `write_confirmed` 证据（根治假绿测量）、写足迹严格最小、不受任务列表接口漂移（日常任务 58-61 经常缺席）影响。mainline 是唯一持续演进的签到实现；exp-a/exp-observe 与未部署的 v1-v4 全部终结，不再演进。
  3. **归档处置**：实验设计/调研/运维文档与全部实验插件源码快照归档至 `docs/archive/bbs-signin-experiments-2026-12/`（`_code` 冻结，不构建不演进）；`docs/captcha-risk-research` 的调查章节原文一并归档后该分支删除。EXPLOG.md（含群友昵称的逐账号归因底稿）**不进公开仓库**，补录最终条目后留存仓库外本地；归档 README 与 issue 结论评论只使用匿名化/聚合证据。实验插件二进制构件不进 git（惯例不变）。
  4. **生产处置**：转正插件发布部署后，全部账号切回新 reference 实现并清除服务器 plus/ 中的实验插件包；exp-a 写入的设备身份数据（服务器签发 fp、机型档案）保留不回滚——实验证明无害，且比原残缺状态更真实。
  5. **分支清理**：归档 PR 合入后删除本地实验分支及 worktree：`feat/bbs-ceiling-exp`、`feat/bbs-signin-variants`、`docs/captcha-impl-compare`、`docs/captcha-risk-research`；这些分支从未推送远端，无远端清理。
- 替代方案：exp-b 原样转正（放弃帖子任务）——米游币积分损失对全体用户不可逆且与签到主收益不成比例，未采用；exp-a（MiyoQian 全套）转正——fp/设备身份实证无收益且复杂度高、依赖已退化的任务列表推断，未采用；直接 push 实验分支做归档——分支历史含误提交的二进制 blob 会永久进入远端对象库，违反二进制不进 git 约束，未采用；EXPLOG 匿名化后归档——用户裁决选择不进公开仓库，本地留存。
- 影响：`plugins/bbs-mainline` 行为模型演进（独立 PR）；`docs/archive/` 新增冻结证据区；RESEARCH.md 新增实验结论章节；issue #39 关闭。不改变凭据 custody、签到串行、恢复链路语义、打码延期边界；不授权任何超出当次明确范围的远端操作。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0035：按账号与签到模块配置代理出口，session_prep 架构拆分但首版跟随首个启用模块

- 状态：approved
- 日期：2026-12-30
- 批准证据：用户提出“新增一个代理ip功能。允许用户设置代理ip，保存代理ip配置，测试代理ip可用性。然后每一个用户的游戏签到和米游社签到可以单独配置代理ip来完成签到”；随后明确“管理员统一管理同意”“三态同意，显式代理失效时，行为默认为退回直连，但是允许用户调整为fail closed”；对会话补齐范围选择“D+A 新增凭据维护/会话补齐代理 把这个拆出来。但是第一版不用开发出去给用户选择，执行方案A的业务逻辑，跟随首个相关模块。后续需要时方便解耦”；最后明确“issue review通过 开始实现”。
- 关联 issue：GitHub issue #63。
- 决策：
  1. 代理池由管理员统一管理；普通用户不能自行新增代理，只能在账号上为米游社社区签到 `bbs` 与国服游戏签到 `game.cn` 分别选择已有代理。代理配置不放入 `task_config_json`，避免随模块任务配置进入插件输入。
  2. SQLite schema v10 新增 `proxies` 与 `account_proxy_assignments`。代理密码按既有 `enc:v1:` 秘密信封加密落库；API 不回显密码。账号与代理绑定保存 `kind`、`mode`、`proxy_id`、`failure_policy`；账号创建/更新与绑定写入在同一数据库事务中提交，避免半配置状态。
  3. 出口语义为三态：`system` 保持进程默认行为并尊重环境变量代理；`direct` 是严格直连并忽略环境变量代理；`proxy` 使用显式代理。支持 `http`、`https`、`socks5`、`socks5h`。
  4. 显式代理失败策略默认 `fallback_direct`，但只能在代理连接建立阶段失败、请求尚未发给上游时回退严格直连；连接建立后的读/写失败不得重放写请求，以避免不可控重复签到和混合出口。用户可按账号/模块改为 `fail_closed`，此时代理网络失败不回退直连并归类为 `proxy_unavailable`。代理缺失、停用或配置不完整时归类为 `proxy_invalid`，不发任何签到网络请求。
  5. `session_prep`（passport exchange 凭据补齐）在 schema 与 runner 网络解析层是独立作用域，但第一版不开放 Web UI/API 单独配置；运行时按方案 A 跟随首个启用模块，通常 `bbs` 优先，只有游戏签到启用时跟随 `game.cn`。数据库中将来若出现显式 `session_prep` 绑定，解析优先级高于派生值，为后续开放独立配置预留架构而不需重做数据模型。
  6. 验证码人机协作恢复的服务端 phase 1/2 BBS 请求使用 `bbs` 网络作用域；恢复前的会话补齐仍按 `session_prep` 解析结果执行。用户在浏览器加载 Geetest 的流量不属于服务端代理范围。
  7. 管理员可保存代理并触发连通性测试；测试使用真实米游社/米哈游只读接口且不携带账号凭据，HTTP 层可达即视为连通，不声称账号凭据有效或风控可通过。测试端点限流、需要管理员 CSRF，错误摘要按代理用户名/密码及 URL userinfo 形态脱敏。
  8. 代理功能是出口 IP 控制手段，不是绕过验证码或规避米游社风控的承诺；D-0034 的风控结论与 CR-0003 恢复路线不变。
- 替代方案：只使用进程环境变量代理——无法控制到账号/模块且当前语义隐式，未采用；账号级单一代理——不能分别控制 BBS 与游戏签到，未采用；把代理放入 `task_config_json`——会扩大插件可见配置面并混淆任务语义，未采用；会话补齐固定走 `system`——会让带凭据材料的准备请求绕过用户选择的出口，未采用；会话补齐按模块重复 exchange——多数情况下不会真正发生第二次 exchange，重复请求还会增加上游噪声，未采用；任何网络失败都静默直连重试——可能在写请求已发出后造成重复写和混合出口，未采用；首版开放第三个 `session_prep` 用户配置——语义最精确但 UI/理解成本高，按用户裁决仅做架构预留。
- 影响：新增 `internal/netproxy`、schema v10、管理员代理池 API/UI、普通用户代理选项 API、账号绑定 API/UI、runner/builtin/插件 capability/恢复链路网络注入、run summary `network` 观测字段和 `proxy_invalid`/`proxy_unavailable` 指引。PRD、ARCHITECTURE、SECURITY、RESEARCH、TEST_PLAN、README、CHANGELOG 需同步。签到串行、凭据 custody、插件秘密引用边界、扫码边界和打码延期边界不变。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0036：同出口长间隔签到调度实验、代理使用保护、批量出口配置与操作菜单浮层修复

- 状态：approved
- 日期：2027-01-01
- 批准证据：2027-01-01 用户在实施会话明确批准（原文：“我现在正式批准 CR-0005（出网间隙实验，v2.4 终审收口版）进入代码实施。本消息即为最终实施批准证据。”），并随后确认“执行完§18 给我一个总汇报 中间不再单独汇报 但是commit不要少 不要push和pr”；此前用户已在设计 review 中逐项确认首个启用模块分组、只重排未开始日期、retry 窗口不变、写入匿名观测元数据、60–90 分钟间隔、每组最多 9 个启用账号、手工出口组标签、使用中的代理禁止停用、批量账号出口配置和操作菜单 UI 修复等设计输入。
- 关联 issue：GitHub issue #66。
- 关联变更：[CR-0005](changes/CR-0005.md)
- 提案摘要：
  1. 新增 admin-only、默认关闭的同出口长间隔调度实验；开启后按 system、direct、代理手工出口组标签或 endpoint fingerprint 分组，组内首节点 04:15–04:30 伪随机并加正微扰，后续同组节点按 60–90 分钟伪随机间隔递增并加正微扰。
  2. 每组最多 9 个启用账号（含执行耗时与人工处理缓冲的保守上限，非跨夜数学上限），最坏情况末签 16:35:51（计划时间精确值），禁止跨夜链；超限时禁止开启实验，并在实验开启期间拒绝会造成超限的配置变更。
  3. 只重排未开始日期；配置变化按 effective egress grouping snapshot diff 只局部重排受影响旧组/新组，未受影响组保持不变。
  4. schema v11 拟新增 `scheduler_settings`、`proxies.egress_group_label` 和 `schedule_jobs` 实验元数据列；agent `schedule_jobs` additive 输出加盐 HMAC pseudonymous group key、组内序号、计划间隔和微扰，`run_records.summary.network` additive 输出执行时刻出口快照，均不输出真实 IP、endpoint、标签原文、代理认证材料或账号秘密。
  5. 修订 D-0035 的代理池操作边界：使用中代理禁止停用且继续禁止删除；历史遗留“已停用但仍被引用”配置不自动改写，只提示管理员修正。
  6. 新增 admin-only 批量账号出口配置 API/UI；批量更新原子提交，任一失败整体回滚，并遵守同一容量与局部重排语义。
  7. 修复管理端用户/代理表格操作菜单在普通文档流中展开导致表格和页面宽度变化的问题，改为不撑开布局的浮层菜单。
- 外部 review 与 v2 裁决（2026-12-31）：外部独立 agent 完成只读设计 review（[review-CR-0005-2026-12-30](changes/review-CR-0005-2026-12-30.md)，verdict BLOCK，3 个 Blocker、9 个 Required、6 个 Optional）。用户随后对 D1–D7 逐项裁决，CR-0005 据此修订为 v2：
  1. **实验定位（最高原则）**：用户明确“所有的选择目标都是，尽可能减少风控，证明是附带的，为了证明而加大风控风险本末倒置”；本实验是治疗优先的可观测性试验，不做同日 `<60m` 对照桶、不做宽范围随机间隔，保持纯 60–90 分钟单一处理区间。
  2. **D1**：不新增独立匿名化投影日志类型，维持对既有 agent 类型的 additive 扩展；与 issue #66 匿名化验收的字面偏差在 CR-0005 §14.5 书面声明；group key 改用 `runtime_state` 持久随机 salt 的加盐 HMAC，禁止无盐 digest。
  3. **D3**：04:15 cutoff 后尚无首波 job 的日期回退 legacy 排程并标记 censored，不跳过整天。
  4. **D4**：retry 窗口不变；调度表对超出窗口的实验 job 显式标注“无自动重试”；不增加尾波重试。
  5. **D5**：`import-legacy` 改为整批原子，任一 item 非法或整批超限则整批拒绝；**此项修订 TEST_PLAN.md:61 的逐项部分成功既有契约**，用户裁决理由：“如果需要批量导入如此超过 ip 承载能力的账号，就不应该启动 ip 分组模式。就应该显式失败。不应该隐式成功一部分。用户应该解决这个矛盾后再导入账号，要么增加代理 IP，要么取消本次导入。”
  6. **D6a**：scope=none（双模块全关）启用账号不进实验链、不占 9 人名额，按 legacy 分钟格排程。**D6b**：遗留显式 `session_prep` 绑定只做只读计数提示 + DBA 清理路径，不新增解绑 API；用户追加要求开发完成后上线前必须检查生产是否存在此类记录，存在则上线前一并清理。v2.1 源码核验进一步把权威检查方式明确为服务器端只读 SQLite 全表查询 `account_proxy_assignments WHERE kind='session_prep'`；agent 日志 token 不能查询该表，只能作为运行历史辅助线索。
  7. **D7**：随本 CR 一并修复三项既有基线缺陷（全行 `UpdateAccount` lost-update、scheduler 抹 lastError、QR 建号吞错），独立 commit 先于主体；`runner.Start` 建序问题登记不捆绑。
  8. 纯工程修订（无独立编号）：消解 §9.4/§10.1 在 04:15–04:30 的矛盾；禁用/删除账号时删除未开始日期 pending row 而非标 skipped 防整天冻结；`planMu` 锁序与 `SetMaxOpenConns(1)` tx 纪律、`launchDueJobs` 条件更新原子抢占；pre-delete snapshot；普通用户 409 最小披露；批量接口去重/上限/显式 failure_policy 防 fail_closed 静默降级；`proxy.update` 增加 endpoint/标签变更布尔与 surrogate key 审计；`run_records.summary.network` 增加执行时刻出口快照；污染向下游传播标记；`socks5`/`socks5h` 指纹合并与规范化闭合；菜单 capture 阶段 scroll 监听/z-index 分层/Escape 焦点回归/cache-buster；9 人口径澄清为保守缓冲而非跨夜数学上限。v2.1 源码核验确认 v2 的"循环轮换+每日相位偏移"不能保证均匀遍历，最终 order 算法已退回 CR-0005 第 24 节待用户裁决，本条不预先锁定。
- v2.1 二次 review 核验（2026-12-31）：二次外部独立 review（[review-CR-0005-2026-12-31](changes/review-CR-0005-2026-12-31.md)，verdict PASS_WITH_REQUIRED_CHANGES）经逐项源码核验后，CR-0005 修订为 v2.1。确定性修订包括非管理员三个 run 展示面的 `summary.network` 白名单裁剪、`queued+run_id IS NULL` 派发状态机与崩溃 fail-closed 清理、上线前 `session_prep` 权威 SQL 检查、组容量算术、retry cutoff、触发矩阵路由勘误、host/标签规范化、Go system 代理环境变量事实、import-legacy 状态码/批内重名/既有代理绑定保留、菜单 focusout 与双侧 cache-buster。
- v2.2 用户裁决（2026-12-31）：用户对 v2.1 第 24 节四项取舍一次性裁毕，CR-0005 据此修订为 v2.2：
  1. **QR 两步流**：采用方案 B——新建账号先以 `enabled=false` 凭据占位落库，前端 PATCH 作为启用与代理绑定的唯一权威校验；用户追加显式提醒要求：新建后未启用账号在用户关闭页面时必须显式提醒（提示不会自动签到，可确认关闭或返回启用），用显式提醒降低静默出错概率。
  2. **日志导出完整性**：采用 additive 分页——`/api/agent/logs` 增加 `before_id` 游标与 `truncated`/`next_before_id`。
  3. **组内 order 算法**：不采用 v2.1 三个候选（固定基相位/每 k 天洗牌/逐日随机），改用用户新提出的**两桶无放回轮换**——未当过 position 1 的账号在桶 1、已当过的在桶 2，每日 position 1 从桶 1 随机无放回抽取，**执行**（而非签到成功）后毕业入桶 2，桶 1 空时交换两桶开始新周期。v2.2 模拟验证 position 1 严格均衡且与星期无关。
  4. **censored 持久化**：schema v11 增加 first-wave job 粒度 `egress_censored_reason`，cutoff 回退账号日记入 `after_cutoff`。
  5. 同日逐项确认 v2.1 §3.1 B 组四项既有行为变更推论（import-legacy 拒绝时 HTTP 状态码 422/409/500、崩溃残留 `running` 行启动 fail-closed 清理、`launchDueJobs` 派发状态机对全部 job 生效、`/api/admin/scheduler` 超限 `jobs_truncated` 显式标记），以及 QR 新建禁用占位流程语义变化本身。
- v2.3 第三轮终审修订（2026-12-31）：第三轮外部独立设计终审（[review-CR-0005-2026-12-31-round3](changes/review-CR-0005-2026-12-31-round3.md)，verdict PASS_WITH_REQUIRED_CHANGES，无 BLOCKER、5 项 REQUIRED）出具后，开发 agent 对全部发现逐项源码独立核验（确认 R1–R5 全部成立、O1–O5 事实全部属实），CR-0005 据此修订为 v2.3：
  1. **R1**：`/api/agent/logs` 分页契约补全——`truncated`/`next_before_id` 位于 `results.<type>` 内、`before_id` 仅限单一日志类型、非法值/多类型组合在消耗 token 前返回 422、同步 `logsQueryCapability()`；
  2. **R2**：QR 流补 `created`/`account_enabled` 区分字段；自动 PATCH 仅限新建占位，同名覆盖不再被表单默认值静默覆写；PATCH 失败置位 `accountId` 走编辑态 PATCH（修复"返回编辑并启用必误调 POST 创建"）；模态与 `beforeunload` 仅对 `created=true` 生效并明确解除规则；
  3. **R3**：纠正 `apiResponse` 在 non-2xx 同样抛错的源码事实错误；整批拒绝新增 `'not_applied'` 状态契约；前端绝不误渲染"已创建"且保留全部 YAML content；
  4. **R4**：§3.1 新增 D 组爆炸半径补全——补登记 §11 禁停用使用中代理（v1 输入 7 已批准）、additive 分页/快照/审计扩展、`isRetryable` 排除语义扩展、展示名匹配归一化（命名空间漏洞修复）；**其中第 4–6 项为 v2.3 新增存量行为变化，待用户一次性确认**；
  5. **R5**：`reconcileFinishedJobs` 毕业写入与毕业触发重排纳入 `planMu`，通知负载 tx 提交后发放，前置复核实验开关与 cutoff；
  6. O1–O5 全部采纳：censored 边缘三类写入路径与 freeze-without-cutoff 不可能性论证、backoff 队头阻塞排除、`[我知道了]` 解除拦截与轮询去重注记、引文勘误与独立 `normalizeHostForFingerprint`（拨号行为零变化）、零流量终态消耗轮换名额显式固化。
- v2.4 用户裁决（2026-12-31）：§3.1 D 组第 4–6 项一次性裁毕——第 4 项（`proxy.update` 审计扩展）**确认采纳**；第 6 项（展示名匹配归一化）**确认采纳**；第 5 项（`isRetryable` 排除语义扩展）**否决不采纳**。用户同时确立优先级原则（原文）："宁可多跑一次，宁可增加触发风控，不可漏跑一次。项目优先要确保签到成功了，再考虑降低风控风险。再才是归因问题。"CR-0005 据此修订为 v2.4：`isRetryable` 保持现状完全不变（零存量行为变化），崩溃/派发中断清理路径反转为给首波 job 安排当天自动补签（同日同账号幂等至多一次、retry 不衍生 retry），极端情形下同日重复签到写一次的风控暴露由用户明确接受以换取不漏签；锁外禁用零流量 run 维持现状 retry 行为。用户作出最终实施批准后即可进入代码实现，无需再重跑完整设计审查。
- 最终实施批准（2027-01-01）：用户在实施会话中作出上述最终批准；设计文档、审计报告和 `.gitignore` 本地入账后，开发 agent 按 CR-0005 §18 逐步实施。实现与验证事实以本分支提交和 PROJECT_STATUS 快照为准，远端 issue #66 更新不在本地实施授权内。
- 替代方案与详细设计：见 [CR-0005](changes/CR-0005.md)。
- 影响：本决策已批准并进入实施；schema v11、调度实验、出口分组观测、批量出口配置、QR 两步启用、import-legacy 整批原子、代理停用保护和菜单浮层的权威行为以 CR-0005、ARCHITECTURE、SECURITY、TEST_PLAN、CHANGELOG 与 PROJECT_STATUS 验证快照为准。合并、push、PR、release 和 issue #66 远端更新仍需当次单独授权。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

### D-0037：`validate` 纳入 Go race detector

- 状态：approved
- 日期：2027-01-01
- 批准证据：用户在本会话要求“竞态检测在merge之前加一次ci”，并在方式选择中明确“并入当前分支，提交一个commit说明”。
- 决策：现有 required check `validate` 的 Go 检查增加 `CGO_ENABLED=1 go test -race ./...`，作为普通 `go test ./...` 之外的额外检查；不新增单独 required check，不修改 branch protection 的 check 名称。该 workflow 变更随 `feat/egress-gap-experiment` 当前分支入账。
- 影响：race detector 失败会使 `validate` 失败并阻塞 merge；CI 时间与资源消耗增加。race detector 只能发现测试实际执行路径覆盖到的数据竞态，不能证明系统无竞态。race 测试显式使用 `CGO_ENABLED=1`，发布构建仍保持 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` 静态交叉构建。后续若 CI 成本不可接受，调整或移除该门禁需要新的用户决策。
- 约束区影响：无；本决策不修改 `AGENTS.md` 约束区。

