# Changelog

## Unreleased

- 暂无。

## v0.1.0 - 2026-12-06

首个 Go 版预生产发布。

### Added

- Go v1 Web 服务、SQLite 存储、session/CSRF、账号管理和静态前端。
- App-BBS 扫码登录、legacy YAML Web 批量导入、米游社/国服游戏签到链路。
- 串行 runner、SMTP 通知首版、自动调度与 retry 首版。
- 每个账号独立展示下一次自动执行时间，前端按 UTC+8 秒级显示。

### Governance

- 建立 Go 重写项目的文档治理、CI、release 流程与实施基线。
- 添加 MIT License，并记录公开仓库与 `main` 保护决策。

### Known limitations

- 国际服、云游戏、网页活动尚未移植。
- 完整真实联调和至少一个生产自动调度窗口观察仍未完成；本版本不应视为生产切换完成。
