# 项目发现

## 发现日期与来源

- 日期：2026-12-06
- 参照项目：`stride-ground/MihoyoBBSTools` 社区版 fork
- 参照基线：fork `master` 短 SHA `d265ab8`；上游 runtime 基线短 SHA `33a012d`
- 本仓库初始调研：`docs/RESEARCH.md` 的初版提交，随后按用户在本轮会话中的明确决策更新

## 事实 / 推断 / 建议 / 待确认

### 事实

1. Python fork 已实现管理员/用户两层登录、账号管理、加密凭据、扫码 App-BBS 闭环、手动签到、邮件通知、审计、自动调度和 Web YAML 批量导入。
2. Python fork 的真实验证包括：App-BBS 扫码成功、完整手动签到成功、真实 SMTP 邮件发送成功；自动调度真实每日窗口、真实凭据刷新回写仍需观察。
3. Python fork 本地测试在 2026-12-06 复验为 77 个测试通过。
4. Python fork 的 legacy 签到 runtime 与上游几乎相同，只有 `main.py` 为显式 execution context 做了小改动。
5. 本仓库一开始只有 `.gitignore` 和初版 `docs/RESEARCH.md`，没有 Go 代码、CI、远端仓库或治理文档。
6. 本机 Go 工具链已核实为 `go1.25.10 windows/amd64`。
7. 用户已明确选择完整替代 Python 版，而不是只做核心实验。
8. 用户已明确选择 Go 独立演进；Python 上游只作为功能参考与对齐来源。
9. 用户已明确选择外部 `static/`、Linux/amd64、systemd、nginx 反向代理。
10. 用户已明确要求使用 `main` 主分支、保护 `main`、禁止直接修改 `main`、分支 + PR + CI 绿后合并，并保留 AI 署名。

### 推断

1. 项目类型是**后端服务 + 复用既有产品 UI + 安全敏感凭据系统**的混合项目。
2. UI 三阶段（粗图/高保真/可点击 Demo）可以裁剪，因为前端已经从 Python 版继承且本阶段不重设计；但 API 语义和真实浏览器 smoke 不能裁剪。
3. 最大的技术风险不是 Web CRUD，而是米哈游协议保真、真实环境验证和加密兼容。
4. 自动调度已写入 Python 主干预期行为，因此如果目标是完整替代，Go 第一版必须包含调度器。
5. 国际服、云游戏和网页活动延期后，legacy YAML 导入与 UI/任务配置之间会出现“配置存在但不可执行”的语义边界，需要在 API/data contract 审核门明确。

### 建议

1. 先完成测试向量、加密和 SQLite 地基，再移植 Web API；不要从签到 runtime 开始。
2. 初版保持串行签到，即使 Go 架构天然支持并行，也不把并发作为默认能力。
3. 上游 Python 项目只作为协议常数和功能参考；不要建立需要持续逐行同步的依赖。
4. 第一版只保留已验证的 App-BBS 扫码通道，避免把“扫码 confirmed 但签到不可用”的旧通道误判为成功。

### 待确认

1. 初始化遗留待确认项已闭环：merge/squash 与分支清理见 D-0013，延期模块提示语义见 D-0014，公开仓库与 MIT License 见 D-0012；后续未决事项以 [PROJECT_STATUS](PROJECT_STATUS.md) 为准。

## 治理事实分类

| 事实 | 值 | 证据 |
|---|---|---|
| long_lived_project | true | 用户要求完整替代并长期独立演进 |
| uses_git | true | 本仓库已有 git 历史和用户批准的分支政策 |
| multi_doc | true | 本初始化建立多份长期治理/产品文档 |
| uses_agents_constraints | true | `AGENTS.md` 使用 CONSTRAINTS 约束区 |
| uses_ci_or_release | true | 用户要求 PR CI 绿后才能合并 |
| security_sensitive | true | 项目处理账号会话凭据、SMTP 密码和加密密钥 |
| has_ui | true | 复用原生 HTML/CSS/JS 管理台 |
| has_deployment | true | 目标部署为 Linux/amd64 + systemd + nginx |
| multi_domain | true | Web API、扫码、签到 runtime、调度、通知、导入、加密分属不同领域 |
| public_or_distributed | true | D-0012：用户选择公开仓库并采用 MIT License |
| installed_runtime_asset | false | 产物不是安装到 agent runtime 的 skill/插件 |
| library_cli_or_skill | false | 产物是服务二进制，不是库、CLI 或 agent skill |
| multi_branch_parallel | true | D-0020：用户批准以 git worktree 支持多 agent 并行开发 |

## 主要风险

1. 米哈游协议真实环境只能人工验证，自动化 fake 不能证明真实可用。
2. Fernet、PBKDF2、cookie 顺序和 DS 签名必须字节/语义兼容，否则无法平滑迁移。
3. YAML 导入接触明文秘密，是安全风险集中点。
4. 延期模块若在 UI 中展示不清，会造成用户误以为国际服/云游戏/网页活动已支持。
5. Go 独立演进降低了上游同步压力，但也意味着协议变化需要自主监测和评估。
