# GOVERNANCE_COVERAGE

- 项目：`mhy-signin`
- 生成时间：`2026-12-09T02:16:08Z`
- companion：`agents-md-authoring`
- companion 状态：`available`
- contract version：`1.3.0`
- contract SHA-256：`d5ebfaba5d352e7f078c0b2532fed55323cf47b3a7f21aed93a16ad959e622d2`

## Predicates

| predicate | value | source | evidence / reason |
|---|---|---|---|
| `has_deployment` | `true` | `user_answer` | User approved Linux/amd64 + systemd + nginx reverse proxy |
| `has_ui` | `true` | `repo_evidence` | Project reuses a native HTML/CSS/JS admin UI |
| `installed_runtime_asset` | `false` | `repo_evidence` | Output is a service binary, not an agent runtime asset |
| `library_cli_or_skill` | `false` | `repo_evidence` | Output is a service binary, not a library, CLI, or agent skill |
| `long_lived_project` | `true` | `user_answer` | User approved a complete Go replacement with independent evolution |
| `multi_branch_parallel` | `true` | `user_answer` | User approved parallel agent development with git worktrees on 2026-12-09 (D-0020) |
| `multi_doc` | `true` | `repo_evidence` | This baseline creates multiple long-lived governance and product documents |
| `multi_domain` | `true` | `repo_evidence` | Web API, QR login, sign-in runtime, scheduler, notifier, importer, and crypto are distinct domains |
| `public_or_distributed` | `true` | `user_answer` | User chose to make the repository public so GitHub Free branch protection can be enabled |
| `security_sensitive` | `true` | `repo_evidence` | Project handles account session credentials, SMTP passwords, and encryption keys |
| `uses_agents_constraints` | `true` | `repo_evidence` | AGENTS.md uses CONSTRAINTS zones |
| `uses_ci_or_release` | `true` | `user_answer` | User requires PR CI green before merge |
| `uses_git` | `true` | `repo_evidence` | Repository has git history and an approved branching policy |

## Contract Items

| item id | title | requirement | applicability | status | evidence / reason |
|---|---|---|---|---|---|
| `core.docs-skeleton` | 核心文档骨架 | `core` | `applicable` | `covered` | target_path:AGENTS.md<br>target_path:README.md<br>target_path:docs/PRD.md<br>target_path:docs/ARCHITECTURE.md<br>target_path:docs/DEVELOPMENT.md<br>target_path:docs/TEST_PLAN.md<br>target_path:docs/PROJECT_DISCOVERY.md<br>target_path:docs/PROJECT_STATUS.md<br>target_path:docs/DECISIONS.md |
| `git.commit-governance` | Git 协作与 commit 治理 | `conditional` | `applicable` | `covered` | target_path:docs/GIT_GOVERNANCE.md<br>target_path:docs/COMMIT_MESSAGES.md<br>decision:D-0001：main 分支与 PR/CI 门禁<br>decision:D-0002：作者身份<br>decision:D-0003：AI 署名<br>decision:D-0004：远端传输 |
| `info.single-authority` | 信息权威来源与防漂移 registry | `recommended` | `applicable` | `covered` | target_path:docs/INFORMATION_AUTHORITY.md<br>target_path:docs/authority-registry.json<br>target_path:scripts/check_doc_authority.py |
| `agents.constraint-mutation-guard` | AGENTS 约束区 mutation 授权与 guard | `conditional` | `applicable` | `covered` | target_path:AGENTS.md<br>target_path:docs/DECISIONS.md#D-0011<br>target_path:scripts/check_agents_mutation.py |
| `agents.domain-rules` | 领域规则分层（多领域/多模块） | `conditional` | `applicable` | `covered` | target_path:docs/agent-rules/security.md<br>target_path:AGENTS.md 文档地图 |
| `ci.quality-policy` | CI/CD 政策与边界 | `conditional` | `applicable` | `covered` | target_path:docs/CI_CD.md<br>target_path:.github/workflows/ci.yml |
| `release.versioning` | 版本、tag、release 与 CHANGELOG | `conditional` | `applicable` | `covered` | target_path:VERSION<br>target_path:docs/VERSIONING.md<br>target_path:CHANGELOG.md<br>target_path:docs/RELEASE.md |
| `runtime.install-source` | 运行时安装方式与来源的显式决策 | `conditional` | `not_applicable` | `not_applicable` | applies_when 按当前 predicates 求值为 false；若项目事实变化必须重新评估 |
| `branch.parallel-governance` | 多分支并行开发门禁 | `conditional` | `applicable` | `covered` | target_path:docs/WORKTREE.md<br>target_path:scripts/worktree.py<br>target_path:docs/STAGE_GATES.md<br>decision:D-0020：采用主工作区 + 专用根目录 linked worktrees 的并行开发模式<br>notes:轻量适配：短期分支并行，ownership 由任务分派路径边界承载；出现长期并行 feature 或冲突失控时升级 registry / integration queue |
| `license.distribution` | 许可证与分发合规 | `conditional` | `applicable` | `covered` | target_path:LICENSE<br>decision:D-0012：公开仓库并采用 MIT License |
| `security.secrets-hygiene` | 安全/secrets 边界 | `conditional` | `applicable` | `covered` | target_path:SECURITY.md<br>target_path:.gitignore<br>target_path:.env.example<br>target_path:scripts/check_secrets.py<br>target_path:docs/agent-rules/security.md |
| `ui.review-materials` | UI 审核材料与变更控制 | `conditional` | `applicable` | `waived` | 既有 UI 复用场景下的显式裁剪；不是静默省略。<br>waiver:用户 / 用户选择外部 static/ 原生前端语义复用，目标是迁移既有管理台而不是重设计 UI；裁剪记录见 docs/STAGE_GATES.md |
| `deploy.deployment` | 部署边界 | `conditional` | `applicable` | `covered` | target_path:docs/DEPLOYMENT.md<br>decision:D-0007：部署形态 |
| `docs.lifecycle-consistency` | 文档生命周期一致性（CR/决策/测试编号） | `recommended` | `applicable` | `covered` | target_path:docs/DECISIONS.md<br>target_path:docs/STAGE_GATES.md<br>target_path:scripts/check_doc_lifecycle.py |

## Completion

- status：`complete`
- blocking reasons：无

## Project-specific Extensions

无。
