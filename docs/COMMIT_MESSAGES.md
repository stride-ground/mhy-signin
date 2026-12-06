# Commit Message 规范（中文正文、英文 type）

## 基本格式

采用 Conventional Commits 兼容结构：

```text
<type>(<scope>): <中文摘要>

<中文正文：为什么改、改了什么、边界/影响>

验证：<验证命令与结果；未验证则说明原因>
Refs: <D-xxxx/CR-xxxx/issue；没有可省略>
```

规则：

1. `type` 使用英文小写，便于工具解析。
2. `scope` 可选；推荐机器字符集为小写 ASCII 字母或数字开头，后续可含小写 ASCII 字母、数字、`.`、`_`、`/`、`-`。
3. 摘要使用中文，具体说明“什么发生了怎样的变化”。
4. 完整首行显示宽度不超过 72 显示列；中文宽字符按 2 列估算。
5. 正文使用中文，至少一个短段落；重要变更应分点。
6. `验证：` 必填。没有验证必须说明原因，不能省略。
7. 涉及破坏性变化时，正文必须明确写出兼容影响、迁移或回滚方式。
8. 修改 `AGENTS*.md` 约束区时，commit 必须引用覆盖该变化的 `D-xxxx` 决策编号。

## type 表

| type | 使用场景 |
|---|---|
| `feat` | 新增用户、consumer 或 agent 可见能力 |
| `fix` | 修复代码、脚本、检查器或流程机制缺陷 |
| `docs` | 文档-only 变化，包括治理规则、流程语义、决策记录、CR、审核规则 |
| `style` | 格式、排版、空白，不改变语义 |
| `refactor` | 重构，不改变外部行为 |
| `test` | 测试-only 或测试基础设施变化 |
| `chore` | 依赖整理、清理、构建辅助维护等无语义变化杂务 |
| `ci` | CI/CD workflow、触发条件、流水线检查配置 |
| `perf` | 性能优化 |
| `revert` | 回滚既有提交 |

不要使用 `misc`、`update`、`tmp`、`wip` 作为 type 或摘要主体。`docs` 与 `chore` 不应混用：治理规则和流程语义变化是 `docs`；无语义变化的维护杂务才是 `chore`。

## 正文必须包含的信息

推荐三段式：

```text
为什么：<问题/动机/用户决策>
改了什么：<关键行为、文件或契约变化>
边界/影响：<不改什么、兼容性、风险、后续事项>
```

`验证：` 行必须具体，不写“已测试”“没问题”“本地通过”这类空话。

## merge commit 边界

普通人工 commit 不使用 `merge` type。GitHub PR merge commit 的处理方式待用户在合并策略中确认；机器检查默认结构性豁免 merge commit，实质内容由被合并的普通提交承载。

## AI 署名约束

本项目按 D-0003 允许保留 AI 署名。即使允许，署名也不得包含秘密值、token 或非预期作者身份；commit 检查命令需使用 `--allow-ai-attribution`。

## Windows 编码写入侧 invariant

禁止经 PowerShell/cmd 管道写入中文 commit message（例如 `echo 中文 | git commit -F -`），因为中文可能在到达 git 前丢失。安全路径：`git commit -m`、UTF-8 文件 + `git commit -F`、Git Bash heredoc。

## 机器检查

```bash
python scripts/check_commit_messages.py --git-range main..HEAD --repo . --allow-ai-attribution
```
