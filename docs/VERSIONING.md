# 版本与发布策略

## 版本文件

`VERSION` 是 release 准备与发布时使用的版本号，使用 Semantic Versioning。release 准备分支把它提升到目标版本；tag、`internal/buildinfo.Version` 与 `VERSION` 必须一致。

仓库中的 `VERSION` 不单独证明对应 GitHub Release 已经发布；实际 release、CI 和部署状态以现场查询为准。项目当前处于线上试运行阶段，稳定性不做保障；在稳定化验收完成前，GitHub Release 应继续标记为 prerelease。

## 规则

- 用户可见变化记录在 `CHANGELOG.md`。
- release/tag 需要用户当次明确授权。
- 宿主 tag 名称预期为 `vX.Y.Z`，必须与 `VERSION` 一致。
- 没有批准 release/tag 前，不得创建或推送 tag。
- 预发布或内部构建必须明确标注 commit 或构建时间，避免误认为稳定 release。

## 插件版本分层

reference 签到插件版本独立于宿主版本：权威值是各 `plugins/<plugin-id>/plugin.json` 的 `version`，插件 tag 格式为 `plugin/<plugin-id>/v<version>`。宿主 `vX.Y.Z` 不隐含插件版本升级；full 包只是某一宿主 release commit 上全部 reference 插件最新版本的组合快照。插件 artifact 不可变，影响插件目录或共享 `pluginapi/` 的变更必须提升相应插件 version。详细发布流程、full 包规则和校验材料以 [RELEASE](RELEASE.md) 为准。

## 当前发布形态

目标发布物分层：

- 默认宿主-only 包：Linux/amd64 静态 Go 二进制、外部 `static/`、`.env.example` 和部署文档，不含 `plus/`；
- 非默认 full 包：宿主-only 内容加当前仓库全部 reference 插件，仅在明确指定的里程碑发布；
- 插件独立包：按插件版本独立 tag/release，用于不重发宿主的协议/插件更新。

GitHub Release、压缩包和校验和流程见 [RELEASE](RELEASE.md)；自动发布流水线尚未批准。
