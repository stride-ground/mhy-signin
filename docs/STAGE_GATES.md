# 阶段审核门

本项目是“后端服务 + 复用既有产品 UI + 安全敏感凭据系统”的混合项目，不是从零 UI 产品。审核门按后端服务为主、UI 复用裁剪为辅组合。

## 审核门

| 阶段 | 进入条件 | 完成标准 | 通过后允许 |
|---|---|---|---|
| 0. 文档治理与实施基线 | 用户批准 Go 版范围和治理要求 | AGENTS/PRD/架构/测试/部署/Git/CI 文档建立；本地治理检查通过；远端 main 保护和 PR/CI 流程可用 | 开始测试向量和 Go 地基 |
| 1. 规格与测试向量 | 阶段 0 完成 | Fernet/PBKDF2/cookie/DS/调度/通知测试向量固定；API/data contract 明确延期模块语义 | 开始 crypto/store 实现 |
| 2. 地基 | 测试向量批准 | Go module、配置、SQLite migration、Fernet、PBKDF2、静态文件服务可用并有测试 | 开始 Web API |
| 3. Web API 与扫码 | 地基可用 | 第一版 API、session/CSRF、账号/用户/审计/设置、App-BBS 扫码和 Web YAML 导入有自动化测试 | 开始签到 runtime |
| 4. 签到 runtime | API 基础可用 | 米游社社区签到和国服游戏签到在 fake 协议测试下语义正确；runner 串行、凭据回写和脱敏正确 | 开始调度/通知联调 |
| 5. 调度与通知联调 | runtime 可用 | 调度、重试、邮件队列、SMTP fake、用户/管理员文案分层通过测试 | 开始端到端并行验证 |
| 6. 并行验证 | Go 功能第一版完整 | Python/Go 对同一测试数据库/API 行为对比；真实账号扫码、手动签到、真实调度窗口、真实 SMTP 逐项验证 | 准备部署切换 |
| 7. 部署切换与回滚演练 | 并行验证通过 | linux/amd64 二进制、static、systemd、nginx、备份/回滚流程验证；用户批准切换 | 生产替换 Python 服务 |

## 裁剪说明

| 阶段/机制 | 状态 | 理由 | 何时重新启用 |
|---|---|---|---|
| 低保真 wireframes | 裁剪 | 前端从 Python 版继承，当前不重设计 UI | 重设计页面或增加复杂新页面时 |
| 高保真 design spec | 裁剪 | 同上 | UI 视觉/交互发生实质变化时 |
| 可点击 Demo | 裁剪 | 现有 Web UI 已是可参考实现 | 前端语义偏离 Python 版或新增复杂流程时 |
| 多分支并行 ownership | 轻量启用 | 用户批准 agent 并行开发；并行单位为短期分支 + worktree，路径边界由任务分派明确，integration 串行，规则权威为 [WORKTREE](WORKTREE.md) | 同时维护多个长期 feature 分支、冲突失控或跨 PR 依赖复杂化时升级为显式 ownership registry / integration queue |

裁剪不等于跳过验证。浏览器 smoke、API 语义测试和真实账号验证仍是必需验收门。

## 阶段状态归属

- 当前阶段、批准状态、验证快照和未决事项写 [PROJECT_STATUS](PROJECT_STATUS.md)。
- 批准证据和理由写 [DECISIONS](DECISIONS.md)。
- 本文件只保存阶段结构和裁剪理由，不记录实时状态。
