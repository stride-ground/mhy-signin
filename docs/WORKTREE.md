# Worktree 并行开发规范

本文件是 `mhy-signin` 使用 git worktree 做多 agent / 多分支并行开发的权威规范。目标是在不破坏 `main` 保护、SSH 凭据边界和 PR/CI 门禁的前提下，让多个短期分支可以同时实现、验证，再串行集成。

## 布局契约

1. Git 仓库有一个 main worktree 和零个或多个 linked worktree。本项目的 main worktree 仍是原主工作区（当前开发机上为 `E:\github\mhy-signin`），不移动到 worktree 根目录内。
2. 主工作区只作为 `main` 基准、fetch/pull 对照和集成后检查使用；不得在主工作区直接开发或修改文件。
3. 所有为并行开发创建的 linked worktree 必须放在主工作区同级、以主工作区目录名加 `-worktrees` 命名的专用根目录下。当前目录名是 `mhy-signin-worktrees`（Windows 示例：`E:\github\mhy-signin-worktrees`）。
4. linked worktree 必须直接位于该根目录下，目录名由分支名确定：`feat/foo` → `feat--foo`，`docs/worktree-governance` → `docs--worktree-governance`。
5. worktree 根目录不是 git 仓库，不存放业务文件、真实 `.env`、SQLite 数据库、Cookie、token、密钥或临时明文凭据；它可以作为 Devin/IDE 的信任根目录。
6. 不在仓库内部、系统临时目录或其他任意目录创建 linked worktree；确有例外必须先记录决策并获得用户批准。

## 分支与任务边界

1. 一个并行任务 = 一个短期分支 = 一个 linked worktree = 一个主要负责的 agent/会话。不得让两个 agent 同时编辑同一个 worktree。
2. 分支仍必须使用 [GIT_GOVERNANCE](GIT_GOVERNANCE.md) 中的短期分支类型：`feat/<scope>`、`fix/<scope>`、`docs/<scope>`、`chore/<scope>`、`ci/<scope>`。
3. 使用 helper 创建时，`<scope>` 只含小写字母、数字、`.`、`_`、`-`，不再嵌套 `/`；需要层次时改用连字符，例如 `feat/qr-reauth`。
4. 并行任务应尽量拆分得不修改同一批文件。涉及 `AGENTS.md`、`DECISIONS.md`、`PROJECT_STATUS.md`、CI workflow、治理脚本等共享治理文件时默认串行；确需并行，必须由用户或调度者明确指定路径边界和集成顺序。
5. 任务分派时应写清 allowed paths / prohibited paths、验收命令、端口或数据库隔离要求、依赖先合并的分支以及停止条件。agent 需要越出边界时停止并询问，不静默扩大范围。
6. 每个 worktree 都是一份完整 checkout；依赖安装、测试数据库、本地端口和运行数据按 worktree 独立。不得复用生产或真实账号数据做并行测试。

## 创建 worktree

优先使用仓库内 helper（它会 fetch、校验命名、从最新 `origin/main` 创建分支，并保持分支不跟踪 `origin/main`）。下列路径示例使用 Git Bash 写法；PowerShell 中把 `/e/github` 换成 `E:\github`：

```bash
cd /e/github/mhy-signin
python scripts/worktree.py create docs/example-task
cd /e/github/mhy-signin-worktrees/docs--example-task
```

查看布局：

```bash
python scripts/worktree.py root
python scripts/worktree.py list
```

手工创建只允许在 helper 不可用时进行，且必须遵守同一布局：

```bash
cd /e/github/mhy-signin
git fetch origin
git worktree add --no-track -b docs/example-task /e/github/mhy-signin-worktrees/docs--example-task origin/main
```

不得把新分支上游设置为 `origin/main`；否则容易把主分支误当作 push/pull 目标。

## 开发与本地运行隔离

1. 只在所属 worktree 内编辑、运行和提交；主工作区保持干净。
2. 不从主工作区或其他 worktree 复制真实 `.env`、数据库、Cookie、SToken、Token、SMTP 密码或密钥。需要本地配置时从 `.env.example` 复制模板并填入开发用假值或新生成的测试密钥。
3. 并行启动本地服务时，每个 worktree 必须使用不同的 `MHY_WEB_PORT` 和 `MHY_DATABASE_PATH`；数据库路径应位于该 worktree 自己的已忽略 `data/` 目录或仓库外受控临时目录。
4. 测试输出、日志和截图不得包含秘密明文；这条要求不因 worktree 是本地临时目录而降低。

## push 前同步 main（强制）

**每次 push 前，包括第一次 push、更新已有 PR、修复 CI 后再次 push，都必须先把当前分支同步到最新 `origin/main`，解决冲突并重新验证。**不得只检查本地 `main`，因为它可能落后于远端。

推荐流程：

```bash
cd /e/github/mhy-signin-worktrees/<type>--<scope>
python scripts/worktree.py sync
# 如有冲突：解决冲突后继续，并重新运行相关验证
python scripts/worktree.py check
```

`sync` 的行为：

- 先 `git fetch origin`；
- 远端还没有同名分支时，对未推送本地提交执行 `git rebase origin/main`，保持首次 PR 历史线性；
- 远端已存在同名分支时，执行 `git merge --no-edit origin/main`，避免改写已推送历史或要求 force push；
- 冲突发生时停下来，由人在该 worktree 中解决；rebase 用 `git add` + `git rebase --continue`，merge 用 `git add` + `git merge --continue`；放弃本次同步可用对应的 `--abort`。

`check` 会再次 fetch（除非显式 `--no-fetch`），并至少检查：

- 当前不在 `main`；
- 当前目录位于 canonical worktree 根目录且目录名与分支匹配；
- 工作区和暂存区干净；
- 当前分支未跟踪 `origin/main`；
- `origin/main` 是 `HEAD` 的 ancestor。

只有 `check` 通过、相关测试/治理检查也通过、且当次 push 已获明确授权后，才能执行 push。首次推送示例：

```bash
git push -u origin docs/example-task
```

已设置 upstream 后的后续推送示例：

```bash
git push
```

push 授权边界不变：helper 的 `sync`/`check` 只是本地准备和门禁，不构成 push、PR、merge、release、分支删除或远端设置变更授权。

## 并行 integration 顺序

1. 实现可以并行，集成进 `main` 必须串行；同一时刻只推进一个目标为 `main` 的 PR 到合并完成。
2. 一个 PR 合并使 `main` 前进后，其他活跃分支必须先重新执行 `sync`、解决冲突并通过验证，然后才能继续 push 或更新自己的 PR。
3. 如果多个 open PR 修改同一批文件，后序 PR 应暂停 push/merge，等待用户或调度者指定顺序；不得通过反复 rebase/force push 抢集成顺序。
4. merge、squash、分支清理和远端删除仍按 [GIT_GOVERNANCE](GIT_GOVERNANCE.md) 的授权边界执行；本文件不额外授权。

## 清理 worktree

确认 PR 已合并且 `main` 已包含结果后，先移除 worktree，再按既有授权清理分支：

```bash
cd /e/github/mhy-signin
git worktree remove /e/github/mhy-signin-worktrees/docs--example-task
```

不要直接手工删除 worktree 目录。若目录已被外部删除，先在主工作区执行 `git worktree list` 确认状态，再用 `git worktree prune` 清理 stale administrative files。本地/远端分支删除仍须满足“已合并且获授权”的边界。

## 常见误判

- “主工作区就是 `main`，我在这里改一点文档没关系”——错误；主工作区是基准，不是开发办公区。
- “我已经从 main 切分支了，push 前不用再同步”——错误；远端 `main` 可能在你开发期间已经前进。
- “`git pull` 就是唯一正确同步方式”——错误；linked worktree 中通常应直接 fetch 后以 `origin/main` 为对象 rebase/merge，不需要也无法检出已在主工作区占用的 `main`。
- “worktree 隔离了文件，所以端口、数据库、真实凭据也可以共享”——错误；git 只隔离文件系统，不隔离外部资源。
- “CI 绿了就说明本地 push 前 freshness 已检查”——错误；push 前本地 `check` 是强制步骤，CI 是合并前门禁，二者不能互相替代。

## 参考实践来源

本规范吸收了以下公开实践，并按本项目的短期分支、单一 `main`、SSH-only 和安全敏感边界做了裁剪：

- [Git 官方 git-worktree 文档](https://git-scm.com/docs/git-worktree)：linked worktree 共享对象库但拥有独立 `HEAD`/index；分支同一时间只能在一个 worktree 检出；完成后用 `git worktree remove` 清理。
- [Isolate parallel agents with worktrees and branches](https://agentpractices.dev/software-engineering/version-control-review/isolate-parallel-agents-with-worktrees/)：每个并行 agent 使用独立分支和目录、任务路径尽量不相交、完成后串行集成并复测。
- [aitasks parallel development](https://github.com/beyondeye/aitasks/blob/main/website/content/docs/workflows/parallel-development.md)：worktree 隔离并行实现，merge-back 串行化，分支应从未漂移的最新 base 切出。
- [Git worktrees（Conrad Muan）](https://www.conradmuan.com/blog/git-worktrees)：worktree 内直接从 `origin/main` rebase/merge，而不是切换回主工作区检出 `main`；每个 worktree 独立安装依赖、分配端口和运行数据。
