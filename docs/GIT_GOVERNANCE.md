# Git 治理与远端操作规范

本文件是作者身份、AI 署名、issue/PR/CI/merge、push 权限、远端传输和凭据边界的权威文档。

## 作者身份与 AI 署名

- 本地提交身份：`desktop <yjpcrseukw@outlook.com>`；发现其他身份时暂停并询问，不得静默改写 git config 或历史。
- AI 署名：允许保留 `Generated with [Devin](https://devin.ai)` 和 `Co-Authored-By: Devin <158243242+devin-ai-integration[bot]@users.noreply.github.com>`。
- commit message 规范见 [COMMIT_MESSAGES](COMMIT_MESSAGES.md)。

## issue、PR、CI 与 merge

1. `main` 是受保护主分支；禁止直接修改或直接 push。
2. 工作必须使用短期分支：`feat/<scope>`、`fix/<scope>`、`docs/<scope>`、`chore/<scope>`、`ci/<scope>`。
3. 较大任务或跨 PR 工作先建 issue；issue 写清背景、目标/非目标、验收标准和风险，不包含秘密。小型文档修正可以不建 issue。
4. PR 必须包含 Summary、Test plan 和必要决策引用；标题遵循 commit type 风格。
5. required check `validate` 必须成功后才能 merge。外部 check 状态以 GitHub 现场查询为准，不得凭记忆声明。
6. merge commit 与 squash 由 agent 按历史价值自行选择：多提交且有独立审查价值时优先 merge commit；小型单逻辑变更或修补链可 squash。默认不使用 rebase merge。
7. 确认 PR merged 且 `main` 已包含结果后，可以删除对应短期本地/远端分支；不得删除未合并分支、保护分支或长期分支。
8. push、merge、release/tag、分支保护和其他远端设置变更仍需当次明确授权；D-0013 只授权“已合并短期分支”的常规清理。

## 远端凭据权威

| 操作 | 传输 | 凭据权威 | 规则 |
|---|---|---|---|
| Git clone/fetch/pull/push | SSH | OpenSSH alias `github-yjp` | 有效配置：`github.com`、user `git`、identity file `~/.ssh/id_ed25519_yjp` |
| GitHub PR/API/branch protection/release 操作 | HTTPS API | Windows Credential Manager 目标 `github-yjp` | token 属于 `stride-ground`；不得输出、复制、入库或写入 remote URL |
| GitHub Actions checkout | HTTPS | GitHub Actions 临时凭据 | CI runner 内部例外，不作为本地/手工操作先例 |

`gh` CLI 当前登录账号不是凭据权威。若 `gh` 登录账号、SSH 认证结果或 API `/user` 结果不是 `stride-ground`，停止并询问用户；不得静默切换账号或搜用其他 token。私钥和 token 内容永远不得打印、提交或写入 issue/PR/log。

## 远端配置核对

远端配置不是仓库内容，必须在需要时现场核验。这里只记录政策与带时间的历史观察。

| 项目 | 政策 | 历史核验/证据 | 更新时间 |
|---|---|---|---|
| Git transport / SSH alias | SSH-only；`github-yjp` | alias 认证到 `stride-ground` | 2026-12-06 |
| 默认分支保护 | 要求 PR、required `validate`、禁止 force push/delete、enforce admins | 已回读验证；后续变更前仍需现场核验 | 2026-12-06 |
| required checks | `validate` | PR #1/#2 均为 success 后合并 | 2026-12-06 |
| secrets/deploy keys | 暂无项目自定义 secrets | 未配置 | 2026-12-06 |

## 变更日志

| 日期 | 变化 | 原因/证据 |
|---|---|---|
| 2026-12-06 | 初始记录 | 用户批准 main 保护、SSH/PR/CI 治理、AI 署名保留和作者身份 |
| 2026-12-06 | 公开仓库并配置 main 保护 | D-0012 |
| 2026-12-06 | 明确 merge/squash、分支清理、issue/PR/CI/merge 与凭据权威 | D-0013、D-0016 |
