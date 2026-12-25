# 实验插件源码快照（冻结证据）

> 本目录是实验插件源码的**证据快照**，`_code` 以下划线开头，Go 工具链（`go build/test/vet ./...`）默认跳过本目录。
> 不构建、不测试、不演进、不维护；唯一持续演进的签到实现是仓库 `plugins/bbs-mainline`。
> 如需复现构建，把对应目录复制到仓库外并自行补齐 `pluginapi` 依赖（与本仓库同版本的 `pluginapi/` 契约包）。

## 目录

- `ceiling/` —— 生产实际运行的天花板实验插件（2026-12-12 至 12-25）：
  - `exp-a/` MiyoQian 式完整方案：设备档案自举 + getFp 服务器签发指纹 + 协议指纹对齐 + 全任务行为（0.2.0，含恢复两阶段契约）
  - `exp-b/` BetterGI 式极简方案：逐板块预查 + 条件提交 + 回读确认 + 挑战即停 + 最小写足迹（0.2.0）；**其行为模型后被移植进 `plugins/bbs-mainline` 演进（D-0034），本快照是实验期原貌**
  - `exp-observe/` 控制组基线 + 挑战流观测钩子（0.2.0）
  - `bbsutil/` 无状态共享工具库（DS 签名/uuid 派生/挑战检测谓词/机型映射/fp 校验谓词 + devicepresets.json 机型库）
  - `wire-smoke/` 线级 smoke harness（真实协议对话验证，构建期验证用）
- `variants-v1-v4/` —— 第一代变体插件（**从未部署生产**，设计被天花板实验取代后废弃）：
  - `v1-precheck/` 预查+条件提交+回读+挑战即停（行为单变量）
  - `v2-profile/` 客户端指纹对齐（指纹单变量）
  - `v3-combined/` V1+V2 组合
  - `v4-observe/` 挑战流观测
  - `bbsvariantscore/` 第一代共享核心

## 归档说明

1. 各插件 `profile.json` 中的 salt/版本号/URL 均为公开逆向资料，不是秘密；快照中不含任何凭据、token 或账号信息。
2. 二进制构件从未进 git；构建 sha256 见 ../VARIANT_OPS.md。
3. 归因结论与实验证据摘要见 ../README.md。
