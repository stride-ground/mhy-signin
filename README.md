# mhy-signin

米游社/米哈游签到服务的 Go 重写版。

目标是用一个 Linux/amd64 静态 Go 二进制、外部原生 `static/` 前端和 SQLite 数据库，完整替代 Python 社区版 fork 的 Web 签到管理能力，降低服务器磁盘占用和部署复杂度。

## 当前状态

在稳定化验收完成前，任何线上使用都按试运行对待，稳定性不做保障。当前阶段、验证快照和未决事项见 [docs/PROJECT_STATUS.md](docs/PROJECT_STATUS.md)；本 README 不维护实时状态。

## 核心文档

- [AGENTS.md](AGENTS.md)：agent/协作者入口与稳定硬约束
- [docs/PRD.md](docs/PRD.md)：产品目标、第一版范围和延期范围
- [docs/RESEARCH.md](docs/RESEARCH.md)：Python 参照系与 Go 重写调研
- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)：目标架构与数据流
- [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)：开发、验证和构建命令
- [docs/WORKTREE.md](docs/WORKTREE.md)：worktree 并行开发布局、同步和清理规范
- [SECURITY.md](SECURITY.md)：凭据与安全边界

## 项目边界

- 不反向代理米哈游密码登录主流程；扫码只保留已验证的 App-BBS 通道。
- Cookie、SToken、Token、SMTP 密码和密钥按秘密信息处理，不得入库、入日志或进入公开提交。
- Go 版独立演进；上游 Python 项目只作为功能参考与对齐来源。
