# Release 流程

本文件是发布流程权威。文档存在不代表已批准创建 tag、GitHub Release 或自动发布；每次 release/tag 仍需用户当次明确授权。

## 发布物类型

项目发布物分为三层，不得混用名称或语义：

| 类型 | 文件名 | 默认性 | 内容 | 适用场景 |
|---|---|---|---|---|
| 宿主-only 包 | `mhy-signin-vX.Y.Z-linux-amd64.tar.gz` | **默认发布物** | Linux/amd64 静态宿主二进制、外部 `static/`、`.env.example`、`docs/DEPLOYMENT.md`、`VERSION`；**不得包含 `plus/`** | 普通宿主升级；管理员继续使用已部署插件或 builtin |
| full 包 | `mhy-signin-vX.Y.Z-linux-amd64-full.tar.gz` | 非默认，只在明确指定的里程碑发布 | 宿主-only 全部内容 + 当前仓库全部 reference 插件的 `plus/` 版本化目录 | 首次部署、插件基线整体更新、用户明确指定的大版本/里程碑 |
| 插件独立包 | `<plugin-id>-<plugin-version>-linux-amd64.tar.gz` | 按插件独立发布 | 单个插件的 `plus/<kind>/<plugin-id>/<version>/` 目录 | 协议漂移、插件修复或新增游戏/板块等不需要重发宿主的场景 |

校验材料：

- 每个 `.tar.gz` 都有对应的 `<filename>.sha256` 单行校验文件；
- 宿主 release 可附 `SHA256SUMS.txt` 汇总该校验批次中的宿主/full artifact；
- `release-manifest.json` 是构建机器生成的 artifact 清单与审计材料，记录 artifact 类型、宿主版本、插件版本和 hash。

## 版本与 tag 分层

### 宿主版本

- 宿主 tag：`vX.Y.Z`，必须与 `VERSION`、`internal/buildinfo.Version` 一致。
- 宿主 release 默认只代表宿主/API/schema/UI/内置实现版本，不代表插件版本必然同步变化。
- 一次宿主 release 可以同时上传 host-only 包和 full 包；二者文件名必须按上表区分。

### 插件版本

- reference 插件版本由各自 `plugins/<plugin-id>/plugin.json` 的 `version` 决定，独立于宿主 `VERSION`。
- 插件 tag 固定格式：`plugin/<plugin-id>/v<plugin-version>`，例如 `plugin/game-cn-mainline/v1.0.1`。
- 插件 release 只上传该插件对应平台的 tar 包和单行 sha256 校验文件；插件修复/协议适配不需要创建宿主 tag。
- 同一 `(plugin-id, version)` 只允许发布一次；tag 一旦推送不得删除或改写。发现错误时提升插件版本并发布新 tag，不得重发同名 artifact。

### full 包的“插件必然最新”规则

full 包不是简单复用历史 artifact。打包时必须：

1. 先同步目标 release commit（通常为最新 `origin/main`）；
2. 从该 commit 当前源码重新构建宿主与全部 reference 插件；
3. 自动发现 `plugins/*/plugin.json` 下的所有 reference 插件，不得手工挑选导致漏包；
4. 使用打包时写入真实 artifact SHA-256 的 `plugin.json`；
5. 在 `plus/REFERENCE_PLUGINS.json` 和 `release-manifest.json` 中记录携带的插件 id/kind/version；
6. 不承诺包含仓库外第三方插件；“全部插件”指本仓库 reference 插件全集。

只要插件 artifact 发布必须先经 `main` 合并，以上流程就能保证 full 包在其 release commit 上携带当前最新 reference 插件版本。若目标是历史宿主版本，不得声称其 full 包携带“最新”插件，只能声称携带该 commit 的插件快照。

## 插件不可变版本纪律

1. 插件包一旦发布即不可变；任何影响插件 artifact 的变更都必须提升 `plugin.json` 的 `version`。
2. `plugins/<plugin-id>/` 下任何文件变化都要求该插件 version 提升。
3. `pluginapi/` 会被编译进所有 reference 插件；其变化视为影响全部 reference 插件，所有受影响插件 version 都必须提升。
4. 源码中的 `plugin.json` artifact SHA-256 只允许保留 64 个零的占位符；真实 hash 由 `scripts/package_release.py` 在打包时计算并写入 artifact 内 manifest，不得把平台相关真实 hash 提交进源码。
5. CI 使用 `scripts/check_plugin_versions.py` 机器检查前两条版本提升纪律，使用 `scripts/package_release.py` + `scripts/check_release_artifacts.py` 机器检查 artifact 布局、hash、执行位和 full/host 边界。

## 标准宿主 release 流程

1. 功能/修复先经短期分支 PR 合入 `main`。
2. 新建 release 准备分支：更新 `VERSION`、`internal/buildinfo.Version`、`CHANGELOG.md`、必要部署/升级说明。
3. 通过 PR，确认 required check `validate` 成功后合入 `main`。
4. 同步本地 `main`，确认工作区干净、HEAD 与 `origin/main` 一致；同时按 [GIT_GOVERNANCE](GIT_GOVERNANCE.md)「API 写入的编码核对」机器核对本次所有 squash merge commit message 中文正确——tag 指向后乱码将永久固化，不可修复。
5. 经用户当次明确授权后创建 annotated tag：`vX.Y.Z`。
6. 普通宿主 release 构建：
   `python scripts/package_release.py --mode host --out <empty-dir>`。
7. 若本次明确是 full 里程碑 release，改为构建：
   `python scripts/package_release.py --mode all --out <empty-dir>`。
8. 无论哪种模式，都必须执行：
   `python scripts/check_release_artifacts.py <dir>`。
9. 经用户当次明确授权后创建 GitHub Release。普通 release 上传 host-only tar 与校验材料；full release 上传 host-only tar、full tar 与校验材料，并在正文明确列出 full 包携带的插件 id/version。项目稳定化验收完成前继续标记为 prerelease。
10. 下载 artifact 复核 SHA256，记录验证结果到当次 Review Packet；不要把易变 release 状态长期写入仓库文档。

## 插件独立 release 流程

1. 插件变更必须先通过 PR 合入 `main`，并满足“插件不可变版本纪律”。
2. 同步本地 `main`，确认工作区干净、HEAD 与 `origin/main` 一致。
3. 构建并复核：
   `python scripts/package_release.py --mode plugins --out <empty-dir>`；
   `python scripts/check_release_artifacts.py <dir>`。
4. 经用户当次明确授权后，为每个待发布插件创建 annotated tag：
   `plugin/<plugin-id>/v<plugin-version>`，tag 目标必须是用于构建的 `main` commit。
5. 推送 tag 后创建对应 GitHub Release；每个插件一个 release，上传该插件 tar 包及 `<tar>.sha256`。
6. release 正文至少说明：插件 id/kind/version、适用的插件契约兼容版本（具体字段权威为 PLUGIN_CONTRACT）、包含平台、artifact SHA-256、与上一插件版本的用户可见变化。
7. 插件 release 不触发宿主自动升级；管理员下载/拷贝到服务器 `plus/` 后仍需在 WebUI 扫描、预检、canary/全局选择，宿主不会自动启用新包。

## 自动化边界

当前批准的是 CI **构建验证** artifact，不是自动发布。不得在未单独评审前增加 tag 触发自动 release workflow。GitHub Actions 可使用 runner 注入的 `GITHUB_TOKEN` 执行 CI；手工/API release 操作仍使用 [GIT_GOVERNANCE](GIT_GOVERNANCE.md) 中的 Windows Credential Manager `github-yjp` token。

## 回滚

- 应用回滚按 [DEPLOYMENT](DEPLOYMENT.md) 的备份/回滚流程执行；`plus/` 多版本目录保留用于插件回滚。
- 错误的 GitHub Release 不得静默重写；必须先记录问题并经用户授权后撤销、标记 deprecated 或发布修正版本。
- tag 一旦推送，不得删除或改写；错误通过新 tag 修正。
