# Git 治理与远端操作规范

本文件是作者身份、AI 署名、issue/PR/CI/merge、push 权限、远端传输和凭据边界的权威文档。

## 作者身份与 AI 署名

- 本地提交身份按机器区分，邮箱均为 `yjpcrseukw@outlook.com`：desktop 机器使用 `desktop`、notebook 机器使用 `notebook`；发现名单外身份时暂停并询问，不得静默改写 git config 或历史。新增机器必须先在本文件登记身份与 SSH alias 取值后再使用。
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

## worktree 并行开发

worktree 根目录布局、命名、任务边界、push 前同步 `origin/main`、冲突处理和清理规则以 [WORKTREE](WORKTREE.md) 为权威。摘要约束：并行开发不得在主工作区直接修改；每个任务使用独立短期分支和独立 linked worktree；每次 push 前必须同步最新 `origin/main`、解决冲突并重新验证，且 push 仍需当次明确授权。

## 远端凭据权威

| 操作 | 传输 | 凭据权威 | 规则 |
|---|---|---|---|
| Git clone/fetch/pull/push | SSH | 按机器 OpenSSH alias：desktop `github-yjp`、notebook `github-sig-yjp` | 有效配置：HostName `github.com`、user `git`；identity file desktop 为 `~/.ssh/id_ed25519_yjp`、notebook 为 `~/.ssh/id_ed25519_sig_yjp`；alias 必须认证到 `stride-ground` |
| GitHub PR/API/branch protection/release 操作 | HTTPS REST API | Windows Credential Manager 目标 `github-yjp` | token 属于 `stride-ground`；禁止使用 `gh` CLI；不得输出、复制、入库或写入 remote URL |
| GitHub Actions checkout | HTTPS | GitHub Actions 临时凭据 | CI runner 内部例外，不作为本地/手工操作先例 |

## API 写入的编码核对

2026-12-09/11 事故教训：Windows PowerShell 5.1 的 `Invoke-RestMethod` 对不带 charset 的 string body 按 ASCII 编码，导致两个 squash 合并 commit message 在 `main` 历史中永久乱码（`main` 禁止改写，不可修复）；`.ps1` 脚本文件无 BOM 时 PS 5.1 按 ANSI 误读非 ASCII 内容也会导致解析错误。因此：

1. GitHub API 写操作（merge、PR/release 创建或编辑）的 body 必须以 UTF-8 字节数组发送，不得依赖 PS 5.1 默认 string 编码；`.ps1` 脚本文件必须带 BOM 保存。
2. 规范实现为仓库内 `scripts/gh-api.ps1`（JSON API）与 `scripts/gh-upload.ps1`（二进制 asset 上传）；token 只在运行时从 Windows Credential Manager 内存读取，脚本本身不含秘密。修改 API 调用方式时优先改这两个脚本，不要临时重写遗漏编码处理。
3. 任何包含非 ASCII 内容的 API 写操作完成后，必须立即回读对象并机器核对关键中文内容存在且无 `?` 替换痕迹，然后才能继续后续步骤。
4. squash merge 的核对必须先于 tag 创建：merge commit 一旦进入 `main` 历史即不可修复，tag 指向后更是永久固化；发现乱码时只能在 tag 创建前通过修复 PR 正文/release 正文等可编辑对象补救，并向用户披露。

`gh` CLI 当前登录账号不是凭据权威；即使它能认证，也不得用于创建/合并 PR、查询或修改 branch protection、release、issue 或其他 GitHub API 操作。此类操作必须直接使用 HTTPS REST API，并在内存中读取 Windows Credential Manager 目标 `github-yjp` 的 token；可先调用 `/user` 验证返回 login 为 `stride-ground`。若不是 `stride-ground`，停止并询问用户；不得静默切换账号或搜用其他 token。私钥和 token 内容永远不得打印、提交或写入 issue/PR/log。

## 远端配置核对

远端配置不是仓库内容，必须在需要时现场核验。这里只记录政策与带时间的历史观察。

| 项目 | 政策 | 历史核验/证据 | 更新时间 |
|---|---|---|---|
| Git transport / SSH alias | SSH-only；按机器 alias（desktop=`github-yjp`、notebook=`github-sig-yjp`） | desktop alias 认证到 `stride-ground`（2026-12-06）；notebook alias `github-sig-yjp` 认证到 `stride-ground`、`git ls-remote` 成功、CredMan `github-yjp` token 调 `/user` 返回 `stride-ground`（2026-12-09） | 2026-12-09 |
| 默认分支保护 | 要求 PR、required `validate`、禁止 force push/delete、enforce admins | 已回读验证；后续变更前仍需现场核验 | 2026-12-06 |
| required checks | `validate` | PR #1/#2 均为 success 后合并 | 2026-12-06 |
| secrets/deploy keys | 暂无项目自定义 secrets | 未配置 | 2026-12-06 |

## 变更日志

| 日期 | 变化 | 原因/证据 |
|---|---|---|
| 2026-12-06 | 初始记录 | 用户批准 main 保护、SSH/PR/CI 治理、AI 署名保留和作者身份 |
| 2026-12-06 | 公开仓库并配置 main 保护 | D-0012 |
| 2026-12-11 | 增加 API 写入编码核对小节，登记 `scripts/gh-api.ps1`/`gh-upload.ps1` 为规范实现 | v0.8.0 squash commit 乱码事故；用户批准写入 |
| 2026-12-06 | 明确 merge/squash、分支清理、issue/PR/CI/merge 与凭据权威 | D-0013、D-0016 |
| 2026-12-06 | 明确禁止用 `gh` 执行 GitHub API/PR 操作；必须使用 Windows Credential Manager token + HTTPS REST API | D-0017 |
| 2026-12-09 | 作者身份与 Git SSH alias 修正为按机器区分，登记 notebook 取值 | D-0019；notebook 实测与原文档不符 |
| 2026-12-09 | 增加 worktree 并行开发权威入口与 push 前 main freshness 要求 | D-0020 |
