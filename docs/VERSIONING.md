# 版本与发布策略

## 版本文件

`VERSION` 是 release 准备与发布时使用的版本号，使用 Semantic Versioning。release 准备分支把它提升到目标版本；tag、`internal/buildinfo.Version` 与 `VERSION` 必须一致。

仓库中的 `VERSION` 不单独证明对应 GitHub Release 已经发布；实际 release、CI 和部署状态以现场查询为准。项目当前处于线上试运行阶段，稳定性不做保障；在稳定化验收完成前，GitHub Release 应继续标记为 prerelease。

## 规则

- 用户可见变化记录在 `CHANGELOG.md`。
- release/tag 需要用户当次明确授权。
- tag 名称预期为 `vX.Y.Z`，必须与 `VERSION` 一致。
- 没有批准 release/tag 前，不得创建或推送 tag。
- 预发布或内部构建必须明确标注 commit 或构建时间，避免误认为稳定 release。

## 当前发布形态

目标发布物：

- Linux/amd64 静态 Go 二进制；
- 外部 `static/` 目录；
- `.env.example` 和部署文档。

GitHub Release、压缩包和校验和流程见 [RELEASE](RELEASE.md)；自动发布流水线尚未批准。
