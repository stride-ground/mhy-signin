# 信息权威来源

本文件定义项目事实、政策、状态和决策的唯一权威位置，防止多点失步。机器可读 registry 见 [authority-registry.json](authority-registry.json)。

## 分类规则

| 类型 | 例子 | 权威位置 |
|---|---|---|
| 易变状态 | 当前阶段、验证快照、未决事项 | [PROJECT_STATUS](PROJECT_STATUS.md) |
| 批准与决策证据 | 用户批准内容、替代方案、影响 | [DECISIONS](DECISIONS.md) |
| 产品范围 | 第一版做什么/不做什么 | [PRD](PRD.md) |
| 技术结构与数据流 | 模块边界、并发约束、兼容策略 | [ARCHITECTURE](ARCHITECTURE.md) |
| 异常指引 | 异常分类、匹配条件、重试场景文案、用户/管理员操作建议 | `internal/guidance/registry.json`、结构说明见 [ARCHITECTURE](ARCHITECTURE.md) |
| 开发命令 | 检查、测试、构建命令 | [DEVELOPMENT](DEVELOPMENT.md) |
| 测试策略 | 测试向量、自动化/人工验收 | [TEST_PLAN](TEST_PLAN.md) |
| Git 政策 | 作者身份、AI 署名、分支、push/merge、远端传输 | [GIT_GOVERNANCE](GIT_GOVERNANCE.md) |
| worktree 并行开发 | 根目录布局、命名、任务边界、push 前 main freshness、清理 | [WORKTREE](WORKTREE.md) |
| commit 政策 | message 结构、语言、验证行 | [COMMIT_MESSAGES](COMMIT_MESSAGES.md) |
| CI 政策 | 触发、required check、分支保护要求 | [CI_CD](CI_CD.md) |
| 安全边界 | 秘密资产、加密与响应流程 | [SECURITY.md](../SECURITY.md) |
| 部署契约 | Linux/amd64、systemd、nginx、备份/回滚 | [DEPLOYMENT](DEPLOYMENT.md) |
| 版本/发布政策 | VERSION、tag、release、artifact、changelog | [VERSIONING](VERSIONING.md)、[RELEASE](RELEASE.md)、`VERSION`、`CHANGELOG.md` |
| 许可证 | 公开分发许可与版权归属 | `LICENSE`、[DECISIONS](DECISIONS.md) |
| 阶段审核门 | 阶段结构与裁剪理由 | [STAGE_GATES](STAGE_GATES.md) |
| 初始化事实 | 项目类型、证据、风险、治理谓词 | [PROJECT_DISCOVERY](PROJECT_DISCOVERY.md) |
| 冻结历史证据 | 已收尾实验的设计/调研/源码快照（只读归档，不演进，豁免权威扫描） | `docs/archive/`（逐归档目录自带 README 索引） |

## 使用规则

1. 新增事实前先确认是否已有权威位置；不要复制维护第二份事实。
2. 其他文档可以引用权威位置，但不得重复写一份会失步的细节。
3. 外部可变事实（CI、PR、远端保护、远端 SHA）权威在仓库外；仓库内只记录查询入口和带时间的历史观察。
4. 修改权威位置或新增事实类型时，同步更新 `authority-registry.json` 和 [AGENTS.md](../AGENTS.md) 的文档地图。
5. 机器检查命令：`python scripts/check_doc_authority.py`。
