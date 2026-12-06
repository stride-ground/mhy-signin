# 项目状态

## 当前快照

- 阶段：文档治理与实施基线阶段；Go 业务代码尚未开始。
- 当前工作分支：`docs/governance-baseline`。
- 主干分支：`main`。
- 本文件只记录仓库/人工控制状态和带时间戳的历史验证观察；CI、远端分支保护、open PR 等外部可变事实需要现场查询。
- 已批准方向：Go 完整替代 Python 社区版；完整 Web YAML 导入；国际服/云游戏/网页活动延后；Go 独立演进；外部 `static/`；Linux/amd64 + systemd + nginx；语义兼容；只保留 App-BBS 扫码。
- 本地分支政策和文档骨架正在按用户批准建立。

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

时间：2026-12-06 13:50（Asia/Shanghai），本机 Windows 工作区。

- 本仓库：尚未加入 Go 代码；无 Go 测试可运行。
- 本机 Go 工具链检查：`go version go1.25.10 windows/amd64`。
- Python 参照 fork 复验：`uv run pytest` 结果为 77 passed，2 warnings，耗时约 15.5 秒。
- Python 参照 fork 工作区观察：`master` 与 `origin/master` 同步，HEAD 短 SHA `d265ab8`；本地工作区干净。
- 本仓库文档治理检查（2026-12-06 14:20 左右）：`python -m py_compile scripts/*.py` 通过；`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py` 均通过；`check_git_policy.py --require-local-identity` 通过（当时尚无 git remote）。

## 未完成/风险

- Go 项目骨架、`go.mod`、测试向量、业务代码均未开始。
- 远端仓库创建、初始 push、分支保护和首个 PR 尚未完成。
- 延期模块（国际服/云游戏/网页活动）在导入和 UI 中的精确提示语义尚未定义。
- Python 参照版真实每日调度窗口、真实凭据刷新回写、真实事件邮件投递仍需继续观察；这些不阻塞 Go 地基，但会影响最终切换验收。
- 自动调度容量仍是 04:30-06:00 半开窗口最多 90 个分钟格；更大账号规模需要另行决策。

## 待决定

1. GitHub PR 合并方式（merge commit / squash / rebase）和合并后是否自动删除分支。
2. 延期模块在 UI/API/导入警告中的精确语义。
3. 许可证是否明确为私有内部项目，暂不选择公开许可证。

## 下一步

1. 完成文档治理基线并通过本地检查。
2. 创建远端仓库、推送初始 `main`、配置分支保护。
3. 用 PR 合入文档治理基线，确认 CI 门禁可用。
4. 进入阶段 0：生成并固定加密、签名、cookie、调度测试向量。
