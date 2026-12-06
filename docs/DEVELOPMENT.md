# 开发环境与命令

## 环境要求

- Go：语言基线原则上不低于 Go 1.22；本机已核实可用工具链为 `go1.25.10 windows/amd64`。
- Python：仅用于文档治理/仓库检查脚本，不是服务运行时依赖；服务器部署不需要 Python。
- Node：不是构建依赖；只在需要检查原生 JS 语法时可临时使用。
- 不要把真实 Cookie、SToken、Token、SMTP 密码、`.env` 或数据库文件提交进仓库。

## 当前仓库状态

当前还没有 `go.mod` 和 Go 业务代码。本文件中的 Go 命令是实现阶段的约定；文档治理检查命令在当前阶段已经适用。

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

真实扫码/签到只能作为人工 smoke test，不作为默认自动化测试。

## 数据库

默认 SQLite 文件目标是 `./data/mhy.db`，已在 `.gitignore` 中排除。删除数据库不会删除代码，但会导致加密凭据记录丢失；如果没有备份密钥，密文也无法恢复。
