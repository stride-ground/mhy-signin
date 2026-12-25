# 变体实验操作手册（草稿——构建产物就绪后定稿）

> 状态：**已定稿**（2026-12-11）。构建产物与 sha256 已落实。
> 原则：**先备份、可回滚、纯数据操作**——本实验不涉及宿主二进制变更。

## 1. D0 前备份（必须执行，服务器上）

```bash
# 1.1 备份整库（惯例）
cp /www/wwwroot/go-project/mhy-sigin/data/mhy.db /www/wwwroot/go-project/mhy-sigin/data/mhy.db.bak-$(date +%Y%m%d-%H%M%S)

# 1.2 单独导出 device_json 快照（设备身份专用回滚原料）
sqlite3 /www/wwwroot/go-project/mhy-sigin/data/mhy.db \
  "SELECT id, device_json FROM accounts;" > /root/device_json_backup_$(date +%Y%m%d).txt

# 1.3 核对备份内容（应输出 9 行，每行 id|json）
cat /root/device_json_backup_$(date +%Y%m%d).txt
```

## 2. 账号分组登记（D0 前定稿，按审计裁决）

| 组 | 账号（按实际填充） | 插件 |
|---|---|---|
| 控制 ×2 | 待定 | bbs-mainline 1.0.2（现状不动） |
| A ×3（全非重点） | 待定 | bbs-exp-a |
| B ×2（重点账号） | 待定 | bbs-exp-b |
| V4 观测 ×1（最不重要） | 待定 | bbs-exp-observe（控制组基线+观测开关） |
| 机动 ×1 | 待定 | 暂不动 |

分组落定后此表填实名，作为实验记录的权威分组依据（归因分析时引用）。


## 3.0 构建产物（已构建并线级验证）

| 构件 | SHA-256 |
|---|---|
| `bbs-exp-a-0.1.0-linux-amd64.tar.gz` | `8cd1bb64f168367bc2a8631ed9323cba87d2908179a73933f33e34feed6c5aca` |
| `bbs-exp-b-0.1.0-linux-amd64.tar.gz` | `b4c5689931bc56341a137253b336f2b19d8fde6576417f7fe06be2f2678a75c2` |
| `bbs-exp-observe-0.1.0-linux-amd64.tar.gz` | `2ed0a832fac04028ab8e67d5f6a166a9975cabaea8380a5de8d94b9f1dbc62fe` |

构建物位置（本机）：`E:\github\mhy-signin-worktreeseat--bbs-ceiling-exp\.tmp-buildrtifacts\`
（含 SHA256SUMS.txt；插件包为 plus/ 布局 tar.gz，上传服务器解包即到正确目录结构）

验证状态：
- go vet + go test ./... 全仓 20 包通过；
- 线级 smoke（真实协议对话harness）：三插件 PASS——exp-a fp 申请+档案回写正确、exp-b 预查/回读调用序列正确、
  exp-observe 无设备写回无 fp 调用；
- manifest 通过 package_release.validate_source_manifest 校验（与 reference 插件同一验证器）；
- **宿主 pluginhost.LoadPackage 预检三插件全部 LOAD OK**（api=2/hosts/caps 解析正确，sha256 自洽）；
- 端点已对照 BetterGI/MiyoQian 原件勘误。

## 3.0-upg1 升级批次 0.2.0（2026-12-18，恢复能力）

背景：宿主侧 CR-0003 合入 main——BBS 硬 1034 人机协作验证码恢复（一次性邮件链接 + 浏览器真人 Geetest + 服务端两阶段中继）。
三实验插件同步实现契约两阶段交互（设计裁定见 VARIANT_DESIGN.md §11），0.1.0 → 0.2.0。

| 构件 | SHA-256 |
|---|---|
| `bbs-exp-a-0.2.0-linux-amd64.tar.gz` | `801766b83ad414311a3e31acffcc61e1ea0fe8d949ec788c48f9a428fe541282` |
| `bbs-exp-b-0.2.0-linux-amd64.tar.gz` | `1b88fddef564d7d1523e004cab3fef6334bdcf0050c42c714b7e6942923ab218` |
| `bbs-exp-observe-0.2.0-linux-amd64.tar.gz` | `d7e0981c7a5b9894817370e9caf56605085df75d9274e4d4d5e05965323cd966` |

构件位置（本机）：`E:\github\mhy-signin-dist\exp-plugins-0.2.0\`（含 .sha256 校验文件）

验证状态：
- go test 全仓 21 包通过（含每插件新增 recovery_test.go 七至九项：phase1 出挑战/直成功/v4 保守失败、
  phase2 verify+重试/拒绝/不匹配/仍验证码/不支持指令；B 组另有回读降级 write_accepted 用例）；
- 线级 smoke 扩展两阶段恢复场景三插件全 PASS：phase1 出 v3 挑战材料、phase2 verify 请求体含 validate、
  重试带 x-rpc-challenge 头、write_confirmed 归因；普通流量场景（fp 供应/预查序列/无设备写回）保持原 PASS 不变；
- artifact 预检：plus/ 布局正确、linux 入口 sha256 与 manifest 自洽、0o755 执行位、api=2；
  （windows/amd64 缺失属预期——发布物为 linux-only，LoadPackage 平台键按运行时解析）
- manifest 经 package_release 源校验（零占位 sha256/semver/entry 对齐）。

**升级部署语义（与首次部署不同，注意）**：
1. 账号级插件选择按 **版本+sha256 固定**——投放 0.2.0 后既有账号选择仍指向 0.1.0，**不会自动升级**；
2. 部署步骤：上传解包到 plus/（与 0.1.0 目录并存）→ 重启宿主（插件扫描在启动时进行；换新宿主本来就要重启）→
   管理员 WebUI 插件管理**逐账号重新选择**到 0.2.0；
3. 0.1.0 目录建议保留至全部账号迁移完成且观察无异常后再清除（回滚原料）；
4. 0.2.0 在旧宿主上自动流量行为不变（契约加法），但恢复链路只有新宿主（含 CR-0003）才存在——
   本次升级应与宿主 CR-0003 版本部署同批进行。

## 3. 插件部署

```bash
# 3.1 上传实验插件包到服务器 plus/ 目录（scp 或面板（构件见 §3.0））
#     文件形态：bbs-exp-a-<ver>-linux-amd64.tar.gz 等，附 sha256

# 3.2 服务器上校验后解包
cd /www/wwwroot/go-project/mhy-sigin/plus
sha256sum -c <对应校验文件>
tar xzf <包名>

# 3.3 管理员 WebUI → 插件管理：
#   a) 确认三个实验插件包被发现且状态正常
#   b) 按 §2 分组表逐账号设置「账号级插件选择」
#   c) 控制组账号确认仍为全局默认（bbs-mainline）
```

**注意**：实验插件不替换任何 reference 插件，不动全局默认选择——全部走账号级覆盖。

## 4. 回滚预案

### 4.1 设备身份回滚（fp/机型/id 全部还原）

```bash
# 按备份文件逐账号还原（示例 id=1，值从备份文件复制）
sqlite3 /www/wwwroot/go-project/mhy-sigin/data/mhy.db \
  "UPDATE accounts SET device_json='<备份中的原值>' WHERE id=1;"
```

### 4.2 插件选择回滚

管理员 WebUI → 插件管理 → 删除对应账号级选择（回落全局默认）即可，无需停服务。

### 4.3 完整撤离

删除账号级选择 + 还原 device_json + 从 plus/ 移除实验插件目录。宿主全程未动，无需回滚宿主。

## 5. D0 执行清单（用户操作日）

1. [ ] 备份（§1 两条命令都跑，核对输出）
2. [ ] 9 个参试账号在官方 App 手动打卡+人机验证（风控状态归一）
3. [ ] 插件部署+账号级选择（§3）
4. [ ] A/V4 组账号手动触发一次运行——首跑将发生设备自举+fp 申请，**当场检查运行详情**：
   - 无 plugin_runtime 错误
   - 日志中出现 fp 申请结果（成功/失败均预期内，失败则缺失不带）
   - device_json 已更新（sqlite 抽查一个账号）
5. [ ] 记录 D0 各账号状态到实验日志

## 6. D1/D2 观察规程

- 只跑自动首轮+既有一次自动重试，**不手动补跑**；
- 每日记录：各账号 社区 captcha/成功/已签/接口失败 + **游戏签到对照**（A 组游戏异常=设备变更副作用警报）；
- 观察入口：管理员 WebUI 运行详情 + plugin_diagnostics agent 令牌查询；
- 判定矩阵见 VARIANT_DESIGN.md §7.3。
