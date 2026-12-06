# Release 流程

本文件是发布流程权威。文档存在不代表已批准创建 tag、GitHub Release 或自动发布；每次 release/tag 仍需用户当次明确授权。

## 发布物目标

正式发布物应包含：

1. Linux/amd64、CGO 禁用的静态 Go 二进制 `mhy-signin`；
2. 外部 `static/` 目录；
3. `.env.example` 与部署文档入口；
4. 打包文件 `mhy-signin-vX.Y.Z-linux-amd64.tar.gz`；
5. `SHA256SUMS.txt` 及校验说明。

预发布或内部构建必须标注 commit SHA 或构建时间，不得冒充稳定 release。

## 标准流程

1. 在短期分支准备 release：更新 `VERSION`、`CHANGELOG.md`、必要部署/升级说明。
2. 通过 PR，确认 required check `validate` 成功后合入 `main`。
3. 同步本地 `main`，确认工作区干净、HEAD 与 `origin/main` 一致。
4. 经用户当次明确授权后创建 annotated tag：`vX.Y.Z`，tag 必须与 `VERSION` 一致。
5. 构建：`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/mhy-signin`。
6. 打包二进制、`static/`、`.env.example` 和部署文档入口，生成 `SHA256SUMS.txt`。
7. 经用户当次明确授权后创建 GitHub Release，上传 tar.gz 和 checksums；正文链接 CHANGELOG 和升级/回滚说明。
8. 下载 artifact 复核 SHA256，记录验证结果到当次 Review Packet；不要把易变 release 状态长期写入仓库文档。

## 自动化边界

未来可以增加 tag 触发 release workflow，但必须先单独评审并更新本文件。GitHub Actions 可使用 runner 注入的 `GITHUB_TOKEN` 发布本仓库 release；手工/API 操作仍使用 [GIT_GOVERNANCE](GIT_GOVERNANCE.md) 中的 Windows Credential Manager `github-yjp` token。

## 回滚

- 应用回滚按 [DEPLOYMENT](DEPLOYMENT.md) 的备份/回滚流程执行。
- 错误的 GitHub Release 不得静默重写；必须先记录问题并经用户授权后撤销、标记 deprecated 或发布修正版本。
- tag 一旦推送，不得删除或改写；错误通过新 tag 修正。
