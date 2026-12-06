# Git 治理

本文件是作者身份、AI 署名、分支、push/merge 权限和远端操作边界的权威文档。`AGENTS.md` 顶部只保留必须立即看到的摘要。

## 作者身份政策

| 场景 | 允许身份 | 处理方式 |
|---|---|---|
| 本地普通提交 | `desktop <yjpcrseukw@outlook.com>` | 提交前检查 author/committer |
| GitHub PR merge commit | 待确认 | 未确认前不合并 PR |
| 其他身份 | 无默认允许 | 暂停并询问用户 |

发现历史或待推送提交身份不符时，不得静默改写历史；先说明影响并等待用户决定。

## AI 署名政策

合法枚举必须原样使用，供 hook/脚本解析：

- `允许保留署名推送`
- `push 前必须剥离署名`
- `每次单独询问`

当前约定：`允许保留署名推送`

本项目允许保留 `Generated with` / `Co-Authored-By` 等 AI 署名；署名不替代作者身份、敏感信息和秘密扫描。

## 分支与合并

- 默认分支：`main`
- 是否允许直接 push 默认分支：否
- 功能分支命名：`feat/<short-kebab>`；修复：`fix/<short-kebab>`；文档/治理：`docs/<short-kebab>`；维护：`chore/<short-kebab>`；CI：`ci/<short-kebab>`。
- 合并方式：待确认（merge commit / squash / rebase 尚未选择）。
- 合并后是否删除本地/远端分支：待确认。
- 多分支并行时是否需要 ownership/integration queue：当前不适用；若开始多条长期并行 feature 分支，先补充分支治理。

## push / merge / 发布授权边界

以下操作不随“完成任务”自动授权，必须按当次明确授权执行：

- `git push`
- 创建或合并 PR
- 改写历史、强推
- 删除分支
- 创建 release/tag
- 修改远端仓库设置、分支保护、secrets

本轮用户已明确授权创建与本地同步的远端仓库、使用 `main` 作为主分支并配置保护；具体每次 merge 仍需当次明确授权或按用户在 PR 审核中的明确指示执行。

## 远端传输与凭据边界

| 操作类型 | 默认方式 | 凭据边界 | 说明 |
|---|---|---|---|
| Git clone/fetch/pull/push | SSH | SSH key/agent | 使用 `git@github-yjp:<owner>/<repo>.git` 形式 |
| HTTP(S) Git remote | 仅显式例外 | credential helper/平台凭据 | SSH 不可用时必须暂停询问并记录例外范围/原因；不得静默 fallback |
| GitHub Actions checkout fetch | CI-only 例外 | `GITHUB_TOKEN` | `actions/checkout` 在 CI 内部使用平台 token，不代表本地允许 HTTPS Git remote |
| GitHub PR/API/release/分支保护操作 | HTTPS API | token | 操作本身必须已获授权；使用目标账号对应 token，不输出到日志 |

设置 remote 前必须检查 OpenSSH config（含 `Include`）里的 `Host` alias。当前优先 alias 是 `github-yjp`。检查 SSH config 时不得读取、复制或提交私钥内容；只记录 alias 名称、是否存在和高层用途，不记录本机密钥路径。

禁止把 token、密码或敏感 userinfo 写入 remote URL，例如 `https://<token>@github.com/<owner>/<repo>.git`。

## 远端配置核对

远端配置不是仓库内容，必须在需要时单独核验。这里记录政策与带时间的历史观察，不代表外部当前状态。

| 项目 | 政策 | 历史核验/证据 | 更新时间 |
|---|---|---|---|
| Git transport / SSH alias | SSH-first；优先 `github-yjp` | 本机 alias 已确认可认证到 `stride-ground` | 2026-12-06 |
| HTTP(S) Git remote 例外 | 无默认允许；CI checkout 是 CI-only 例外 | 无本地例外 | 2026-12-06 |
| 默认分支保护 | 要求 PR、required CI、禁止 force push、禁止删除分支、enforce admins | 2026-12-06 现场核验：`validate` required、enforce admins=true、allow force pushes=false、allow deletions=false | 2026-12-06 |
| required checks | `validate` | 2026-12-06 首次 PR 上两组 `validate` 运行为 success；后续仍以现场 PR checks 为准 | 2026-12-06 |
| secrets/deploy keys | 暂无项目自定义 secrets | 未配置 | 2026-12-06 |

## 变更日志

| 日期 | 变化 | 原因/证据 |
|---|---|---|
| 2026-12-06 | 初始记录 | 用户批准 main 保护、SSH/PR/CI 治理、AI 署名保留和作者身份 |
| 2026-12-06 | 仓库改为 public 并配置 main 保护 | D-0012；GitHub 私有仓库 Free 套餐不支持 branch protection，用户选择公开仓库 |
