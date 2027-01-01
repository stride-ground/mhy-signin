# CI/CD 政策

本文件记录 CI 政策与质量门禁。文件存在不代表远端分支保护已经配置；远端实际状态必须在需要时现场查询。

## CI 触发

CI workflow：`.github/workflows/ci.yml`

- `pull_request` 目标分支为 `main` 时运行；
- push 到 `main` 和 `feat/**`、`fix/**`、`docs/**`、`chore/**`、`ci/**` 分支时运行。

## 当前质量检查

Required check 名称：`validate`

当前检查内容：

1. Python 治理脚本语法编译；
2. 高置信度秘密材料扫描；
3. Markdown 本地链接检查；
4. 文档权威来源检查；
5. `PROJECT_STATUS` 时间语义检查；
6. 决策/CR/测试编号生命周期一致性检查；
7. commit message 规范检查；
8. AGENTS 约束区 mutation 证据检查；
9. reference 插件不可变版本纪律检查：插件目录或共享 `pluginapi/` 变化时要求对应插件 version 提升；
10. Go 代码存在时执行 `gofmt`、`go test ./...`、`CGO_ENABLED=1 go test -race ./...`、`go vet ./...`、`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build`，并实际生成/复核 host-only、full 与插件独立发布 artifact 的布局、hash、执行位和边界。

`go test -race` 在 `validate` 内运行，因此失败会使 required check 失败；它只能发现测试执行路径覆盖到的数据竞态，不构成“无竞态”的全局证明。race 测试显式使用 `CGO_ENABLED=1`；发布构建仍保持 `CGO_ENABLED=0` 静态交叉构建。

commit message 检查的 git range 按触发方式计算：PR 和非 main 分支 push 使用 `origin/main..HEAD`；`main` push 使用 `github.event.before..HEAD`，确保 post-merge 检查的是本次推进引入的提交，而不是恒空的 `origin/main..HEAD`。

## 分支保护政策

`main` 的保护政策：

- 禁止直接 push；
- 必须通过 PR 合并；
- required check：`validate`；
- required branch up-to-date；
- 禁止 force push；
- 禁止删除分支；
- enforce admins。

是否需要 review approval 数量、merge 方式和合并后自动删分支仍待用户确认；未确认前不得虚构为已批准。

## CI 凭据边界

`actions/checkout` 在 GitHub Actions 内使用平台 `GITHUB_TOKEN` 和 HTTPS，是 CI-only 例外；这不改变本地 Git clone/fetch/pull/push 的 SSH-first 政策。

CI 不得保存或打印真实 Cookie、SToken、Token、SMTP 密码或 `MHY_SECRET_KEY`。真实米哈游验证只能在用户明确批准的人工 smoke test 中进行，不作为 CI 默认步骤。

## 发布/CD

当前批准 CI 构建并复核发布 artifact（host-only、full、插件独立包），但**没有**批准自动发布、release、tag 或部署流水线。任何 release/tag/服务器部署变更都需要当次明确授权，并遵循 [RELEASE](RELEASE.md)、[VERSIONING](VERSIONING.md) 和 [DEPLOYMENT](DEPLOYMENT.md)。
