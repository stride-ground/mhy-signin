# 开发环境与命令

## 环境要求

- Go：语言基线原则上不低于 Go 1.22；本机已核实可用工具链为 `go1.25.10 windows/amd64`。
- Python：仅用于文档治理/仓库检查脚本，不是服务运行时依赖；服务器部署不需要 Python。
- Node：不是构建依赖；只在需要检查原生 JS 语法时可临时使用。
- 不要把真实 Cookie、SToken、Token、SMTP 密码、`.env` 或数据库文件提交进仓库。

## 当前仓库状态

以下文档治理命令适用于当前仓库；Go 命令在 `go.mod` 存在时适用。实时阶段和验证快照以 [PROJECT_STATUS](PROJECT_STATUS.md) 为准。

## 本地临时工作材料

- `/inbox/` 是已忽略的临时文件目录，用于放置审计意见、临时研报和待整理笔记等本地材料；它不是权威文档来源。内容需要长期保留或作为决策/调研依据时，必须整理进 [INFORMATION_AUTHORITY](INFORMATION_AUTHORITY.md) 对应的权威文档。
- `/.workbuddy` 是本地工具状态路径，同样已忽略；不要把其中内容当作项目文档或提交对象。
- 即使这些路径不会进仓库，也不要放入真实 Cookie、SToken、Token、SMTP 密码、密钥、`.env` 内容或数据库明文；临时材料只保留脱敏事实和必要摘要。

## Worktree 并行开发命令

布局、强制同步和冲突处理规则以 [WORKTREE](WORKTREE.md) 为权威。常用命令：

```bash
# 在主工作区或任一 linked worktree 中查看 canonical 根目录与当前布局
python scripts/worktree.py root
python scripts/worktree.py list

# 从最新 origin/main 创建新短期分支 worktree
python scripts/worktree.py create docs/example-task

# 在所属 worktree 内同步最新 origin/main；冲突解决并复验后再检查
python scripts/worktree.py sync
python scripts/worktree.py check
```

## 文档治理检查

```bash
python -m py_compile scripts/*.py
python scripts/check_secrets.py .
python scripts/check_markdown_links.py .
python scripts/check_doc_authority.py
python scripts/check_project_status.py --require-sections
python scripts/check_doc_lifecycle.py
```

提交信息和 AGENTS 约束面检查：

```bash
python scripts/check_commit_messages.py --git-range main..HEAD --repo . --allow-ai-attribution
python scripts/check_agents_mutation.py --base main
```

Git transport、本仓库身份和 token-in-URL 检查：

```bash
python scripts/check_git_policy.py --require-local-identity
```


阶段 0 测试向量重新生成（仅在参照基线或算法审查后）：

```bash
python scripts/generate_test_vectors.py
python -m json.tool testvectors/ds.json >/dev/null
```

## Go 开发命令（实现阶段适用）

仓库通过 `.gitattributes` 固定 `*.go` 使用 LF，避免 Windows `core.autocrlf=true` 新建 worktree 后 `gofmt -l` 全量误报；旧工作区如仍检出 CRLF，可先执行一次 `gofmt -w .`。

初始化后权威命令以 `go.mod` 和本文件更新为准，预期命令为：

```bash
gofmt -w .
go test ./...
go vet ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin
```

如果引入 race 测试，应在 Linux CI 或本机可用环境中明确记录：

```bash
go test -race ./...
```


## 异常指引维护

异常分类和用户/管理员操作提示的权威表是 `internal/guidance/registry.json`。修改该表后至少运行：

```bash
go test ./internal/guidance ./internal/web ./internal/notifier ./internal/runner ./internal/sched
python scripts/generate_test_vectors.py
go test ./internal/notifier
```

重新生成测试向量后必须审查 diff；若出现与本次无关的随机向量变化，不应混入提交。涉及 WebUI 展示时还需要用本地 mock 或浏览器 smoke 复核。

## 本地运行形态（实现阶段目标）

预期环境变量以 `.env.example` 为准。目标启动方式：

```bash
./mhy-signin
```

预期默认监听 `127.0.0.1:8000`，生产环境由 systemd 启动并经 nginx HTTPS 反向代理。实际启动命令、参数和默认值在实现后必须回本文件核实更新。

## 浏览器 smoke test

涉及 UI 时：

1. 启动本地服务。
2. 打开本地首页。
3. 使用开发管理员登录。
4. 创建一个使用假凭据的测试账号。
5. 确认列表展示凭据状态，但页面和网络响应不出现输入的 Cookie/SToken/Token 明文。
6. 使用假 YAML 测试批量导入，确认逐项结果和秘密脱敏。

smoke 覆盖必须枚举功能涉及的全部 UI 表面，不能只验证主路径。例如新增日志类型同时触及运行详情展示与管理员设置页令牌表单时，两处都要实际打开验证；表单类功能必须真实提交一次并走通其下游（如生成的令牌实际查询一次对应接口），不能只检查元素存在。

真实扫码/签到只能作为人工 smoke test，不作为默认自动化测试。

## 数据库

默认 SQLite 文件目标是 `./data/mhy.db`，已在 `.gitignore` 中排除。删除数据库不会删除代码，但会导致加密凭据记录丢失；如果没有备份密钥，密文也无法恢复。
