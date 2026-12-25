# mhy-signin 项目操作规则

<!-- CONSTRAINTS:BEGIN -->
> ⚠️ **AI 署名约定**（AI Signature Policy）
> 记录于 2026-12-06。
> 约定：允许保留署名推送
> 修改约定请直接编辑本行；详细规则见 [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md)。
>
> ⚠️ **贡献者身份约定**（Author Identity Policy）
> 记录于 2026-12-06。
> 约定：本地提交身份按机器区分，邮箱均为 `yjpcrseukw@outlook.com`：desktop 机器使用 `desktop`、notebook 机器使用 `notebook`；发现名单外作者身份时暂停并询问。（2026-12-09 按 D-0019 修订）
> 修改约定请直接编辑本行；详细规则见 [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md)。
>
> ⚠️ **远端传输约定**（Remote Transport Policy）
> 记录于 2026-12-06。
> 约定：Git clone/fetch/pull/push 使用 SSH；本仓库使用按机器区分的 OpenSSH alias（desktop：`github-yjp`，identity file `~/.ssh/id_ed25519_yjp`；notebook：`github-sig-yjp`，identity file `~/.ssh/id_ed25519_sig_yjp`）；PR/API/分支保护等非 Git transport 操作如获授权，必须使用 Windows Credential Manager 目标 `github-yjp` 中属于 `stride-ground` 的 token + HTTPS REST API；禁止使用 `gh` CLI 执行这些操作，不使用其他 GitHub 账号或 token。（2026-12-09 按 D-0019 修订）
> 修改约定请直接编辑本行；详细规则见 [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md)。
<!-- CONSTRAINTS:END -->

本文件只保存稳定约束、必读入口和文档地图。当前阶段、验证结果、批准状态、未决事项统一读写 [PROJECT_STATUS](docs/PROJECT_STATUS.md)，不要写进本文件。

## 每次任务开始时的最低阅读

1. 先读 [PROJECT_STATUS](docs/PROJECT_STATUS.md)。
2. 再按任务类型读下方文档地图中的专门文档。
3. 涉及凭据、加密、扫码登录、签到执行、通知或部署时，必须读 [SECURITY](SECURITY.md)、[ARCHITECTURE](docs/ARCHITECTURE.md) 和 [RESEARCH](docs/RESEARCH.md) 的相关章节。
4. 文件存在、自评通过、用户沉默、超时或“看起来合理”都不是用户批准。
5. 涉及并行开发、worktree 创建/清理、分支同步或 push 前 freshness 时，必须读 [WORKTREE](docs/WORKTREE.md)。

## 项目事实

- 本项目是米游社/米哈游签到服务的 Go 重写版，目标是完整替代 Python 社区版 fork 的 Web 服务能力。
- 目标用户是相互信任的熟人社群，由管理员部署一个共享 Web 服务。
- 目标形态：Linux/amd64 静态 Go 二进制 + 同目录外部 `static/` 原生前端 + SQLite 数据库，systemd 运行，nginx 反向代理 HTTPS。
- Go 版独立演进；Python fork 和上游只作为功能参考与对齐来源，不要求持续逐行同步。
- 项目处理高价值账号会话凭据；Cookie、SToken、LToken、CookieToken、云游戏 Token、SMTP 密码、加密密钥都按秘密信息处理。
- 第一阶段实现范围与延期范围以 [PRD](docs/PRD.md) 和 [DECISIONS](docs/DECISIONS.md) 为准。

## 文档地图

| 目的/任务 | 先读 | 修改后记录到哪里 |
|---|---|---|
| 当前阶段、验证快照、未决事项 | [PROJECT_STATUS](docs/PROJECT_STATUS.md) | [PROJECT_STATUS](docs/PROJECT_STATUS.md) |
| 产品目标、范围、验收标准 | [PRD](docs/PRD.md) | 批准后实质变化先记录 [DECISIONS](docs/DECISIONS.md)，必要时建 `docs/changes/CR-<id>.md` |
| Python 参照、Go 重写调研、移植陷阱 | [RESEARCH](docs/RESEARCH.md) | 新调研证据追加或重写对应章节，并同步 DECISIONS |
| 架构、模块边界、数据流、凭据流 | [ARCHITECTURE](docs/ARCHITECTURE.md) | 结构变化时更新 |
| 异常分类与操作指引 | `internal/guidance/registry.json`、结构说明见 [ARCHITECTURE](docs/ARCHITECTURE.md) | 文案/匹配规则变化时更新 registry；结构语义变化时同步 ARCHITECTURE 和 DECISIONS |
| 环境、启动、测试、验证命令 | [DEVELOPMENT](docs/DEVELOPMENT.md) | 命令或流程变化时更新，验证快照写 PROJECT_STATUS |
| 测试策略与关键场景 | [TEST_PLAN](docs/TEST_PLAN.md) | 测试策略变化时更新，实际结果写 PROJECT_STATUS |
| 决策、批准证据、替代方案 | [DECISIONS](docs/DECISIONS.md) | 新决策或批准立即更新 |
| 初始化事实、项目类型、裁剪理由 | [PROJECT_DISCOVERY](docs/PROJECT_DISCOVERY.md)、[STAGE_GATES](docs/STAGE_GATES.md) | 新证据或审核门变化时更新 |
| AI 署名、作者身份、push/merge、SSH/API 边界、分支保护 | [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md) | 政策和证据变化时更新 |
| worktree 并行开发、根目录布局、push 前 main freshness | [WORKTREE](docs/WORKTREE.md) | 布局、同步或并行集成规则变化时更新，并同步 DECISIONS |
| commit message 规范 | [COMMIT_MESSAGES](docs/COMMIT_MESSAGES.md) | 规范变化时更新 |
| CI 触发、质量检查、远端保护要求 | [CI_CD](docs/CI_CD.md) | workflow 或政策变化时更新；实际运行结果不写回仓库 |
| 部署、systemd、nginx、备份与回滚 | [DEPLOYMENT](docs/DEPLOYMENT.md) | 部署契约变化时更新 |
| 信息权威来源与机器检查 registry | [INFORMATION_AUTHORITY](docs/INFORMATION_AUTHORITY.md)、`docs/authority-registry.json` | 新增事实类型或权威位置变化时同步更新 |
| 治理覆盖 artifact | [GOVERNANCE_COVERAGE](docs/GOVERNANCE_COVERAGE.md)、`docs/GOVERNANCE_COVERAGE.json` | 治理项适用性或覆盖状态变化时重新生成/审核 |
| 版本、tag、release 策略 | [VERSIONING](docs/VERSIONING.md)、[RELEASE](docs/RELEASE.md)、`VERSION`、`CHANGELOG.md` | 版本/发布政策变化时更新；用户可见变化记 CHANGELOG |
| 许可证 | `LICENSE`、[DECISIONS](docs/DECISIONS.md) | 许可证或公开分发边界变化时更新 |
| 安全边界、敏感数据、泄漏响应 | [SECURITY](SECURITY.md) | 安全边界变化时更新 |
| 签到插件契约与插件化迭代路线 | [PLUGIN_CONTRACT](docs/PLUGIN_CONTRACT.md)、[PLUGIN_PLAN](docs/PLUGIN_PLAN.md)、[CR-0001](docs/changes/CR-0001.md) | 契约条文或阶段计划变化时更新；决策与残余风险同步 DECISIONS |
| 凭据/协议安全领域规则 | [security](docs/agent-rules/security.md) | 领域约束变化时更新；上升为全局约束需用户批准 |
| 已收尾实验的冻结证据 | `docs/archive/` 只读归档（不演进，豁免权威扫描） | 新归档经用户批准后建立；归档内容冻结不更新 |

<!-- CONSTRAINTS:BEGIN -->
## 核心不变量

1. 不在仓库、日志、邮件、API 响应、截图、commit message 或 issue/PR 中泄露 Cookie、SToken、Token、SMTP 密码、加密密钥、`.env` 内容或真实私密配置。
2. 敏感信息必须加密落库；只允许在执行签到、校验凭据或发送邮件前于内存中短时解密。
3. 不把明文 YAML 当作服务端长期存储；Web 导入 YAML 只在请求内存中解析，不写服务端临时明文文件。
4. 不虚构批准、验证结果、CI 状态、远端保护状态或米哈游真实环境验证结果。
5. 默认使用中文 commit 摘要和正文，type 前缀保持英文机器可读；详细规范见 [COMMIT_MESSAGES](docs/COMMIT_MESSAGES.md)。
6. 不擅自 push、merge、发布、改写历史、删除分支、创建 release/tag 或修改远端仓库设置；这些操作按当次明确授权执行。
7. `AGENTS*.md` 约束区内任何变更都必须被用户明确点名或已批准提案覆盖；模糊指令不构成约束变更授权。
8. 不反向代理米哈游密码登录主流程；扫码登录只保留已验证的 App-BBS 通道，手动凭据兜底。
9. 默认保持签到串行执行；即使 Go 版不再有 Python 全局配置限制，未经单独评审和用户批准不得开启并发签到。
10. `main` 是主分支；禁止直接修改/直接 push `main`，功能开发必须使用短期分支，经 PR 且 CI 绿后合入。
11. issue/PR/CI/merge 流程：issue 用于较大任务或跨 PR 跟踪，必须写清背景、范围和验收；PR 必须来自短期分支并包含 Summary/Test plan/必要决策引用；required check `validate` 成功后才能 merge；agent 可自行选择 merge commit 或 squash；确认合并后可删除对应短期本地/远端分支。
12. 远端凭据权威：Git SSH 使用按机器登记的 OpenSSH alias（desktop=`github-yjp`、notebook=`github-sig-yjp`，详见 GIT_GOVERNANCE）；GitHub API/PR/CI/merge/branch protection/release 使用 Windows Credential Manager 目标 `github-yjp` 的 `stride-ground` token + HTTPS REST API；禁止使用 `gh` CLI 执行这些远端操作；不得输出/保存 token 或私钥内容，不得静默改用 `gh` 当前账号或其他凭据，认证不符时停止并询问。

## Git 与提交约束

- 主干分支：`main`。
- 功能开发使用短期分支，经 PR 合入；政策上禁止直接 push `main`。
- Git clone/fetch/pull/push 使用按机器登记的 SSH alias（见 [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md)），不使用 HTTPS Git remote。
- push、PR、merge、分支保护和远端设置变更需当次明确授权。
- 提交前检查工作区、diff、作者身份、AI 署名和敏感信息。
- 本项目允许保留 AI 署名；署名格式和边界见 [GIT_GOVERNANCE](docs/GIT_GOVERNANCE.md)。
<!-- CONSTRAINTS:END -->

## 编码与验证

- Go 代码依赖、格式化、测试和构建命令以 [DEVELOPMENT](docs/DEVELOPMENT.md) 为准。
- 未运行不宣称通过；验证快照写 [PROJECT_STATUS](docs/PROJECT_STATUS.md)。
- 修改加密、凭据、扫码、通知、调度或签到执行链路时，至少运行相关 Go 测试和文档治理检查；涉及 UI 时进行浏览器 smoke test。
- CI 政策与远端实际配置分离；不要把“写了 policy”当作“远端已配置”。

## 变更控制

对已批准产品范围、凭据模型、安全边界、Git 政策、commit 规范、部署形态或架构边界的实质变化，先在 [DECISIONS](docs/DECISIONS.md) 记录决策；影响已批准基线时再建立 `docs/changes/CR-<id>.md`。用户明确授权的当次变更可作为批准证据。

## Definition of Done 与审核包

每次完成输出一页以内 Review Packet：完成内容和产物入口、验证与置信度、至多三项待决定、风险/未完成事项、当前审核门与下一步。
