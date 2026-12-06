# 版本与发布策略

## 版本文件

`VERSION` 是当前开发目标版本号，使用 Semantic Versioning。

当前项目尚未发布任何可用版本；`VERSION` 只表示开发目标，不代表已发布。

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
