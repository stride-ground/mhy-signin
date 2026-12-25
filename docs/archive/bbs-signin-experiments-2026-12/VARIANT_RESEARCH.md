# 签到变体调研笔记（V1–V4 证据复核）

> 状态：进行中，随调研逐项追加。本文件是实验分支工作成果，最终归宿待 RESEARCH.md §12 合并入 main 后并入。
> 调研日期：2026-12-11。调研人：Devin。
> 注意：RESEARCH.md §12（实验设计）本身尚未合并进 main，现存于 docs/captcha-impl-compare 分支。

## 1. 证据来源清单（已复核原件）

| 来源 | 版本/时间 | 证据强度 |
|---|---|---|
| `babalae/bettergi-scripts-list` PR #3926（Antecer，米游社签到脚本） | 2026-12-08 提交，**2026-12-09 实机验证**（BetterGI 0.67.0），状态 open，+1807 行 | **强**：有实机验证记录，行为描述极详细 |
| `Marchen-orz/MiyoQian` master（Python） | 最后更新 2026-12-10，活跃维护 | **中-强**：代码原件已复核，但无逐次签到验证记录 |
| `Womsxd/MihoyoBBSTools` master setting.py | 本项目主线同源上游 | **中**：本项目 mainline 的直接祖先 |

## 2. 版本号与 salt 配对对照（核心证据）

| 实现 | app_version | K2 salt (salt_app) | web salt | x6 salt | 备注 |
|---|---|---|---|---|---|
| 本项目 mainline | 2.117.0 | `9c7b896d7483e9070b27c55f1959c4d5` | `4751cb5557bfad5e249e58462c39fb0a` | `t0qEgfub6cvueAPgR5m9aQWWVciEer7v` | 继承 MihoyoBBSTools，注释自称"Salt和Version相互对应" |
| MiyoQian | 2.106.2 | `f70f2a3fb531ea0960674df467b5ee4c` | `G1ktdwFL4IyGkHuuWSmz0wUe9Db9scyK` | 同上 | 注释："必须和 BBS_VERSION 配套；不匹配时分享接口返回 -10001 invalid request" |
| BetterGI 脚本 | 2.106.2（BBS 通用）/ **2.120.0（社区打卡专用）** | **不使用 K2** | `G1ktdwFL...` | 同上 | passport 2.90.1 / SDK 2.44.0 拆分 |

**关键结论**：

1. x6 salt 三个实现完全一致（`t0qEgfub...`），是跨版本稳定常量；x4/passport/exchange salt 也一致。
2. K2 salt 存在两套互不兼容的配对：`9c7b896d…↔2.117.0`（上游系）与 `f70f2a3f…↔2.106.2`（MiyoQian）。MiyoQian 明确警告错配会导致 -10001。
3. **BetterGI 脚本根本不使用 K2 salt**——它不做点赞/分享等 K2 签名接口，社区打卡提交只用 x6。因此 x6 路径不存在版本配对风险。
4. worktree 中 v2-profile 的 `community_app_version: 2.120.0` **出处已查明：BetterGI PR #3926 脚本常量 `COMMUNITY_APP_VERSION = '2.120.0'`**，不是编造。语义：社区打卡提交头里的 app_version 与一般 BBS API 版本分离——推测依据是真实客户端社区签到流量显示更新版本。

## 3. 社区打卡（signIn）请求形态证据

BetterGI 脚本实际提交（实机验证通过）：

```
POST https://bbs-api.miyoushe.com/apihub/app/api/signIn
body: {"gids":"2"}          ← gids 是【字符串】，不是数字
headers:
  x-rpc-device_id, x-rpc-client_type: 2,
  x-rpc-app_version: 2.120.0  ← COMMUNITY_APP_VERSION
  User-Agent: okhttp/4.9.3
  x-rpc-channel: miyousheluodi
  x-rpc-verify_key: bll8iq97cem8
  x-rpc-csm_source: home      ← 不是 discussion
  Referer: https://app.mihoyo.com
  Cookie: stuid=..;stoken=..;mid=..
  DS: x6(body)                ← 仅 x6，无 K2
```

对照本项目 mainline 当前 signIn：

- DS 已经是 x6（✅ 一致，line 280-281 `h["DS"] = dsX6(...)`）；
- 但头部是全量头（bbsHeaders）含 sys_version/name/model/h265/csm_source=**discussion**/Content-Type charset 等——与实机验证的**最小头**形态不同；
- body gids 形态待查（mainline 需确认数字还是字符串）；
- worktree core.go 已实现 `minimal_sign_headers` / `sign_gids_string` / `csm_source` / `community_app_version` 开关，**设计语义与 BetterGI 证据吻合**。

## 4. 预查（querySignInStatus）与行为规则证据

BetterGI PR #3926 正文与脚本原件确认：

1. `GET querySignInStatus?gids=<版块>` 只认该版块的布尔 `is_signed`，**不从米游币任务列表推断**——本项目 mainline 目前从 mission state 推断，这正是 V1 要修正的行为差异。
2. 预查请求走 web cookie + `Origin/Referer: https://webstatic.mihoyo.com`，**无 x-rpc 头**。
3. 行为规则（PR 正文明确列出，实机验证）：
   - 已签 → 直接报完成，不提交；
   - 预查不确定/字段异常/网络异常 → **不提交**（不确定≠未完成）；
   - 提交后**回读确认**才算成功，回读不一致报"回读未确认"；
   - 超时**不补发**（超时不等于服务端没收到）；
   - 遇挑战头（x-rpc-aigis）/1034/风险字段/403/429 → **立即停止**，不解验证码、不切接口、不重发。

## 5. MiyoQian 设备身份策略（device.py 复核，606 行）

- `device_id`：本地 uuid4 生成后长期保存。
- `device_fp` **只认两种可信来源**：官方 getFp 接口申请 / 用户真机抓包导入；**绝不使用随机串顶替**，申请失败则请求干脆不带 `x-rpc-device_fp`（缺失优于伪造）。
- 机型档案自洽：8 个真实机型预设（Xiaomi 14/13、Redmi K70/K60、OnePlus 12、OPPO Find X7、vivo X100、Galaxy S23），brand/model/os_version/board（SoC 代号）互相匹配；os_version 按机型首发版本，sdk 按 Android 版本换算（≤12 加 19，≥13 加 20）。
- 不生成传感器/电量等遥测数据（真机数据只能随导入 ext_fields 发出）。
- WebView UA 按设备档案拼装：`Android <os_version>; <model>` + Chrome/103.0.5060.129 + `miHoYoBBS/2.106.2`。
- getFp 请求体的 device_id 是 **Android ID**（16 hex）而非 x-rpc-device_id；响应 code 非 200 时 fp 是种子回显，不可信。
- 一般 API 头（K2 签名接口）：`x-rpc-sys_version` 按设备档案（**不是写死 12**——本项目 mainline 写死 `"12"` 是差异点）、`x-rpc-csm_source: home`（本项目用 `discussion`）、含 `x-rpc-h265_supported: 1`、有可信 fp 才带 fp 头。
- MiyoQian 社区签到提交用**全量头** + x6（与 BetterGI 最小头不同）——两个实装证据在这个细节上**不一致**，归因时需作为变量记录。

## 6. 本项目 mainline 与证据的差距清单

| 差异点 | mainline 现状 | 证据形态 | 影响变体 |
|---|---|---|---|
| signIn 头部 | 全量头 csm_source=discussion | 最小头/全量头两派，csm_source=home | V2 |
| signIn body gids | 待确认 | 字符串 `"2"` | V2 |
| sys_version | 写死 "12" | 按设备档案 | V2 |
| app_version 配对 | 2.117.0+`9c7b…` | 自洽但非主流证据；MiyoQian 用 2.106.2+`f70f…` | V2 |
| 签到状态推断 | 米游币任务列表 | querySignInStatus 布尔 | V1 |
| device_fp | 用账号录入值 | 缺失优于伪造 | 策略层 |
| WebView UA | `Unspecified Device` | 按真实机型拼 | V2 |

## 8. 第二批证据（2026-12-11 下午）

### 8.1 signIn body 形态确认

- 本项目 mainline：`{"gids":5}` —— **数字**（main.go:277 `fmt.Sprintf(\`{"gids":%s}\`, forum.ID)`）。
- MiyoQian：`json.dumps({"gids": forum["id"]})` 其中 id 是字符串 —— **字符串**。
- BetterGI：`'{"gids":"2"}'` 硬编码 —— **字符串**。
- 结论：两个独立实装均为字符串，mainline 数字形态是差异点；worktree core 的 `sign_gids_string` 开关方向正确。

### 8.2 MiyoQian 行为模型复核（重要：它不是预查派）

- MiyoQian `_task_flags` 同样从**米游币任务列表**（mission 58/59/60/61 的 `is_get_award`）推断签到状态，**不做 querySignInStatus 预查**。
- 因此"预查+条件提交"的证据链**只有 BetterGI 一个来源**——但 BetterGI 有 2026-12-09 实机验证，且其语义（只信版块布尔、不确定不提交、回读确认、超时不补发）在逻辑上是严格更保守的写请求减少策略，V1 作为行为变体仍成立。
- MiyoQian 遇 1034 走 solver 重试（本项目不接 solver，不适用）；但其挑战流形态是 V4 的直接证据。

### 8.3 V4 挑战流形态（captcha.py/bbs.py 复核）

1. 1034 后：`GET createVerification?is_high=true`（全量头）→ 返回 geetest 初始化数据 `{gt, challenge, ...}`。
2. 打码平台求解后，原请求加 `x-rpc-challenge: <解>` 头重发。
3. **challenge 一次性**："极验 challenge 用过一次就作废，原样重发只会被秒拒（old challenge）"——限流/排队类错误（challenge 未消耗）才可按 Retry-After 原样重试。
4. V4 观测点设计依据：1034 → createVerification 初始化（记录 gt 是否存在、返回类型、响应头）→ **停止**。不解、不重发。createVerification 是官方客户端弹出验证码前的正常前置调用，观察性使用不引入额外写风险，但属单独评审边界。

### 8.4 米游社真实版本时间线（App Store/官网旁证）

| 版本 | 发布日期 | 来源 |
|---|---|---|
| 2.120.1 | 2026-12-04/10 | App Store + dumpipa |
| 2.120.0 | 2026-12-02 | App Store + 官网下载页（当前标注 v2.120.0） |
| 2.119.x | 2026-11 月中下旬 | App Store |
| 2.117.0 | 更早（2.117→2.118→2.119→2.120 序列） | dumpipa 历史版本表 |

**结论**：

- BetterGI 的 `COMMUNITY_APP_VERSION=2.120.0` **与当前真实 App 版本吻合**——社区签到流量对齐当前版本有实证支撑。
- 本项目 mainline 的 2.117.0 已落后 3 个小版本。
- 2.106.2（BBS 通用/扫码）虽旧，但 MiyoQian 与 BetterGI 两个活跃实装都在用，说明这些端点对旧版本容忍；版本拆分策略（签到走新版、通用走旧版）是两个项目不约而同的形态。
- **注意**：iOS 与 Android 版本号 historically 基本同步，但严格说以上证据是 iOS 侧；Android 侧版本号未单独取证，实现时按同号处理并记录此假设。

### 8.5 本项目 mainline 行为差距终版确认

- signIn 触发条件：mission 推断 `!state.Sign` 即提交，无预查、无回读、1034 后无保护性停止语义以外的行为——与 BetterGI 保守模型差距明确，V1 实验价值成立。

## 9. 第三批证据：getFp 与 device_fp 架构结论

### 9.1 MiyoQian getFp 请求结构（device.py 复核）

```
POST https://public-data-api.mihoyo.com/device-fp/api/getFp
{
  device_id: <16 hex，Android ID 形态；导入优先，否则由 device_id uuid5 稳定推出>,
  seed_id: <每次新 uuid4>, seed_time: <ms>,
  platform: "2" (Android), app_name: "bbs_cn",
  device_fp: <13 hex 随机——只是种子，服务器另发>,
  ext_fields: JSON{oaid, board, brand, manufacturer, model, osVersion, sdkVersion,
                   packageName: com.mihoyo.hyperion, packageVersion: BBS_VERSION},
  bbs_device_id: <x-rpc-device_id>
}
```

- 服务器要求 oaid/board 非空，缺一回 code 500；board 是 SoC 代号（预设机型自洽，未知机型填 unknown）。
- 响应必须三重校验：retcode=0 **且** data.code="200" **且** fp 匹配 `^[0-9a-f]{13}$`——否则可能是种子回显，不可信。
- 失败有 60s 冷却，避免登录+任务连环触发重复白等。

### 9.2 对本项目的架构结论（重要）

**fp 申请不含任何凭据**（纯设备注册调用），理论上插件可经 http capability 调用。但**变体插件不应在插件内申请 fp**：

1. 插件无状态——每次运行独立进程，无法跨运行持久化 fp；每跑申请一次 = 设备指纹行为反而更异常（真实设备 fp 长期不变）。
2. fp 的生命周期属于账号设备身份，是**宿主/账号层**关注点，不是插件行为变体。
3. 因此 V2 的边界划清：变的是**版本/UA/头部形态/gids 形态/csm_source**；device_id/fp 仍来自账号录入（现有机制），缺失时按 MiyoQian 原则**不带 fp 头优于伪造**。
4. 若实验证明 fp 质量是关键变量，再单独评审"宿主辅助 fp 申请"功能（宿主可持久化），不进本次变体范围。

## 10. 实验分组方案（9 账号，待用户批准）

### 10.1 约束输入

- 账号共 9 个；用户指示：重点账号谨慎使用，可拿 2 个重点账号配一组实现，另有 1 个不重要账号可用于更激进配置。
- RESEARCH §12.5 协议：账号级 canary、串行不变；D0=手动验证当天；D1 只跑自动首轮+既有的一次自动重试，不手动补跑；至少连续观察 D1/D2，不以单日成功归因；指标按模块细分，游戏签到仅对照。
- §12.4 顺序约束："不建议一开始直接全量组合"——V3 等 V1/V2 单变量结果出来后再上。
- 风险排序（论证见 §4/§8）：V1 写请求严格少于等于 mainline（保守），V0 即现状（基线），V2 改指纹（中等不确定），V4 行为同 V1 但额外调 createVerification（观测目的）。

### 10.2 建议分组

| 组 | 账号数 | 账号选择 | 理由 |
|---|---|---|---|
| V0 控制 | 2 | 任意 | 基线必需；2 个防单账号偶然性 |
| V1 预查 | 2 | **重点账号** | 证据最强且写请求严格更少——重点账号放这里风险不高于现状 |
| V2 profile | 2 | 非重点 | 指纹变更不确定性强，先用非重点账号 |
| V4 观测 | 1 | **不重要账号** | 非通过率候选，纯证据收集，符合用户"不重要账号配激进配置" |
| V3 组合 | 0（暂缓） | — | 待 V1/V2 单变量 D1/D2 读出后再决定 |
| 机动 | 2 | 剩余 | 任一组账号状态异常（如凭据失效）时替换；或 D2 后扩充样本 |

### 10.3 前置条件（含用户动作）

1. **账号风险状态归一**：实验开始前，所有参试账号需在官方 App 手动完成打卡+人机验证（D0），否则各组初始风控状态不可比。
2. 宿主需支持**账号级插件选择**——schema 层已有 `plugin_selections.scope/account_id`，开发阶段须核实 WebUI 暴露程度，不足则补。
3. 变体插件部署：实验分支构建 → sha256 校验 → 手动放置生产 `plus/` → 扫描可见后按组分配。
4. 数据回收：v0.9.1+ 的 `plugin_diagnostics` agent 通道已就位，D1/D2 归因靠它。

### 10.4 判定矩阵（D1/D2 读出后）

| 结果模式 | 归因结论 |
|---|---|
| V1 组 captcha 率显著低于 V0 | 行为降风险有效 → 考虑移植 mainline |
| V2 组低于 V0 而 V1 不明显 | 指纹是关键变量 → 审 version/UA 对齐 |
| 全组同时 captcha | IP/账号风控主导，插件因素次要（§12.5 既定结论方向） |
| V1 通过 D1 但 D2 复发 | 只能说可能降概率，不能宣称修复 |

## 11. 调研结论速查（给开发阶段）

1. **V1 行为设计成立**：BetterGI 实机验证的保守模型——预查布尔、不确定不提交、回读确认、超时不补发、挑战即停。worktree core.go 已实现，方向正确。
2. **V2 profile 三要素**：signIn 最小头+`app_version=2.120.0`（当前真实版本）、gids 字符串、csm_source=home；通用 API 头 sys_version 按设备档案（不写死 12）。worktree v2-profile 雏形方向正确但需按 §3/§8 复核每个键。
3. **salt 配对红线**：K2 两套配对不可混用（`9c7b…↔2.117.0` / `f70f…↔2.106.2`）；x6 跨版本稳定。signIn 只用 x6，不涉 K2 风险。
4. **V2 不含 fp 供应**：fp 缺失优于伪造；插件无状态不做 fp 申请（§9.2）。
5. **V4 边界**：1034→createVerification 观测即停；challenge 一次性，绝不重发（§8.3）。
6. **实验插件永不合入 main**：从实验分支构建部署；有效行为验证后移植进 reference 插件（本轮用户明确要求，防再犯）。

## 7. 待完成的调研项

- [x] getFp 结构与架构结论——插件内不应申请 fp，V2 不含 fp 供应（§9）
- [x] MiyoQian 行为模型——任务列表推断派，非预查派（§8.2）；read/like/share 仍执行
- [x] mainline signIn body 当前 gids 形态确认——数字，两个外部实装均为字符串（§8.1）
- [x] 版本时间线——2.120.x 当前，2.117 落后 3 版（§8.4）
- [x] V4 挑战流形态（§8.3）
- [x] 9 账号分组方案（§10，待用户批准）

## 12. 生产设备身份实况（2026-12-11 sqlite 实证）

生产 9 账号 `device_json` 查询结果：

| 事实 | 数据 |
|---|---|
| **fp** | **9/9 全部为空**——生产无任何账号有 fp |
| device_id | 5 个有 v3 UUID 形态 id（2/3/4/5/6 号账号，推测为 Python 时代 YAML 导入遗留——当前 Go 代码无任何 v3 id 生成逻辑，NewDeviceID 生成的是 v4），4 个为空（1/7/8/9） |
| model | **9/9 全部是 `Xiaomi MI 6`**（2017 年机型）+ `sys_version` 硬编码 `"12"` |
| 出口 | 全部账号同一服务器 IP |

### 对实验设计的影响（重要）

1. **fp 在所有组都是常量（空缺）**——它不会污染 V0–V4 组间对比，实验内部有效性不受 fp 缺失影响。这是好消息。
2. 但**设备身份整体处于残缺状态**：同一老旧机型、硬编码系统版本、id 半有半无。这是所有组共享的基线缺陷——它不区分组，但可能是风控的整体加分项。
3. **V2 实现输入修正**：V2 的 sys_version/UA 按设备档案构造的设计，必须面对生产真实数据——device_json 里**连 os_version 都没有**。V2 实现需要定义：用 Mi 6 一致性填充（Mi 6 时代 Android 8/9 与硬编码 12 冲突）、还是扩展 device_json schema。这不是细节，是 V2 能不能成立的前置问题。
4. **实验中冻结设备身份**：不在实验中途改任何账号的 device id/model——设备变更本身就是风控事件，会污染归因。设备档案归一化是实验后的独立工作流。
5. 决策矩阵补充：若全部组都 captcha 率高，除了"IP/账号风控主导"外，新增候选解释"设备身份整体残缺"——此时设备档案+fp 供应项目优先级上升。
