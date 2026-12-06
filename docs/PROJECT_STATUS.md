# 项目状态

## 当前快照

- 阶段：阶段 0 测试向量已生成；Go 项目骨架和业务代码尚未开始。
- 基线分支：`main`；后续所有工作必须新建短期分支。
- 主干分支：`main`。
- 本文件只记录仓库/人工控制状态和带时间戳的历史验证观察；CI、远端分支保护、open PR 等外部可变事实需要现场查询。
- 已批准方向：Go 完整替代 Python 社区版；完整 Web YAML 导入；国际服/云游戏/网页活动延后；Go 独立演进；外部 `static/`；Linux/amd64 + systemd + nginx；语义兼容；只保留 App-BBS 扫码。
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

时间：2026-12-06 13:50（Asia/Shanghai），本机 Windows 工作区。

- 本仓库：尚未加入 Go 代码；无 Go 测试可运行。
- 本机 Go 工具链检查：`go version go1.25.10 windows/amd64`。
- Python 参照 fork 复验：`uv run pytest` 结果为 77 passed，2 warnings，耗时约 15.5 秒。
- Python 参照 fork 工作区观察：`master` 与 `origin/master` 同步，HEAD 短 SHA `d265ab8`；本地工作区干净。
- 远端核验观察（2026-12-06）：仓库 `stride-ground/mhy-signin` 存在且为 public；branch protection 回读显示 `validate` required、enforce admins=true、allow force pushes=false、allow deletions=false；PR #1 最终 head 的两组 `validate` check-run 均为 success，PR 已合并。该观察只代表核验时点；后续合并前必须重新查询。
- 阶段 0 本地验证（2026-12-06）：`python scripts/generate_test_vectors.py` 成功生成 7 个 JSON 向量；`python -m json.tool testvectors/ds.json` 通过。
- 本仓库文档治理检查（2026-12-06 14:20 左右）：`python -m py_compile scripts/*.py` 通过；`check_secrets.py`、`check_markdown_links.py`、`check_doc_authority.py`、`check_project_status.py --require-sections`、`check_doc_lifecycle.py` 均通过；`check_git_policy.py --require-local-identity` 通过（当时尚无 git remote）。

## 未完成/风险

- Go 项目骨架、`go.mod`、业务代码仍未开始；阶段 0 测试向量已生成但仍需在 Go 实现中消费验证。
- Python 参照版真实每日调度窗口、真实凭据刷新回写、真实事件邮件投递仍需继续观察；这些不阻塞 Go 地基，但会影响最终切换验收。
- 自动调度容量仍是 04:30-06:00 半开窗口最多 90 个分钟格；更大账号规模需要另行决策。

## 待决定

1. 当前无阻塞决策；merge/squash、已合并分支清理、延期模块语义、release 文档和远端凭据权威已分别由 D-0013 至 D-0016 记录。

## 下一步

1. 初始化 Go module 和项目骨架，编写消费阶段 0 测试向量的第一批 Go 单元测试。
