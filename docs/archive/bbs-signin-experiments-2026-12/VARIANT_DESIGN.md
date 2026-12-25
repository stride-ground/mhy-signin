# 签到方案天花板优先实验——设计稿（待审计）

> 状态：**审计稿，未批准不实施**。用户审计逐条批准后才进入开发。
> 日期：2026-12-11。方法论证据见 `VARIANT_RESEARCH.md`，概念解释见 `VARIANT_EXPLAINER.md`。
> 本文档编号规则：§x.y 供审计时引用。

## 1. 实验逻辑（已批准方向）

**天花板优先，反向消融**：先用成熟社区方案的完整配置测试"到底能不能过风控"，能过再逐步移除组件找必要项；不能过则定性账号/IP 风控主导，停止一切边际调整。废弃原 V1–V4 渐进微调设计。

三个候选配置（每组是一个**自洽整体**，不做弗兰肯斯坦拼装）：

| 组 | 配置 | 本质 |
|---|---|---|
| 控制组 | mainline 现状 | 基线 |
| A 组 | MiyoQian 式完整方案 | 设备身份+指纹+行为全套补齐 |
| B 组 | BetterGI 式极简方案 | 行为保守到极致、写足迹最小 |

## 2. A 组详细设计：MiyoQian 式完整方案

### 2.1 组成总览

四个互相咬合的子系统，缺一不可（这正是"自洽整体"的含义）：

1. **设备档案**：每账号一台自洽的虚拟设备（机型/系统版本/品牌/设备号一致）；
2. **device_fp 供应**：向官方 getFp 申请服务器签发指纹，持久化复用；
3. **协议指纹**：版本/salt/头部/UA 全部按 MiyoQian 配对对齐；
4. **行为**：任务列表推断 + 全任务（签到/读帖/点赞/分享），1034 即停。

### 2.2 设备档案子系统

**机型表**（取自 MiyoQian 预设，8 个真实机型，brand/model/os_version/board 自洽）：

| 机型 | brand | model | os_version | board |
|---|---|---|---|---|
| Xiaomi 14 | Xiaomi | 23127PN0CC | 14 | pineapple |
| Xiaomi 13 | Xiaomi | 2211133C | 13 | kalama |
| Redmi K70 | Redmi | 2311DRK48C | 14 | kalama |
| Redmi K60 | Redmi | 23013RK75C | 13 | cape |
| OnePlus 12 | OnePlus | PJD110 | 14 | pineapple |
| OPPO Find X7 | OPPO | PHZ110 | 14 | mt6989 |
| vivo X100 | vivo | V2309A | 14 | mt6989 |
| Samsung Galaxy S23 | samsung | SM-S9110 | 13 | kalama |

**账号→机型分配**：插件按 `account.id` 对机型表取模——**稳定派生，无需任何分配表或宿主变更**；同账号永远同机型，不同账号大概率不同机型。

**device_json 扩展**（向后兼容，缺省字段由插件首跑自举补齐）：

```json
{"id":"<uuid4>","fp":"<服务器签发>","brand":"Xiaomi","model":"23127PN0CC",
 "name":"Xiaomi 23127PN0CC","os_version":"14","sdk":"34",
 "fp_source":"server","fp_time":1734000000}
```

**自举逻辑**（插件每次运行开头执行，幂等）：

1. device.id 为空 → 生成 uuid4，待回写；
2. device.model 仍是默认 `Mi 6` 或无 os_version → 按账号 id 派生的机型档案覆盖 brand/model/name/os_version/sdk，待回写；
3. device.fp 为空 → 走 §2.3 fp 供应；
4. 所有变更通过 `device_updates` 一次性回写，宿主持久化（宿主现有校验：小写键、标量值、无秘密形状、≤4KB——全部满足，**宿主零改动**）；
5. 当次运行即使用新身份。

### 2.3 device_fp 供应链路

```
插件 → http_json capability（无秘密）→ POST public-data-api.mihoyo.com/device-fp/api/getFp
```

请求体（对齐 MiyoQian）：

```
device_id: 16 hex（Android ID 形态）= uuid5(NAMESPACE_URL, "android_id:"+device.id).hex[:16]
seed_id: 每次新 uuid4;  seed_time: 毫秒时间戳
platform: "2";  app_name: "bbs_cn"
device_fp: 13 hex 随机种子（服务器忽略，另发正式指纹）
ext_fields: JSON 紧凑序列化{
  oaid:     uuid5(NAMESPACE_URL, "oaid:"+device.id) 全串（服务器不收空，缺失回 500）
  board:    机型表值（服务器不收空但不校验内容，缺失回 500）
  brand:    机型表 brand
  manufacturer: MANUFACTURERS 映射（Redmi/POCO→Xiaomi，其余=brand）
  model:    机型表 model
  osVersion: 机型表 os_version
  sdkVersion: sdk 换算（os主版本≤12则+19，≥13则+20；os14→34, os13→33）
  packageName: "com.mihoyo.hyperion"
  packageVersion: "2.106.2"
}
bbs_device_id: device.id
```
（以上逐字段对齐 MiyoQian device.py `build_fp_request`/`ext_fields`/`seed_device_id`，2026-12-11 原件复核）

**三重校验**：retcode=0 **且** data.code="200" **且** fp 匹配 `^[0-9a-f]{13}$`——任一不满足视为失败（防种子回显冒充）。

**失败策略**：不带 fp 继续签到（缺失优于伪造），日志记录，下次运行重试（插件内 60s 级冷却意义不大——每天只跑一两次，天然低频）。

**生命周期**：申请一次、持久化、长期复用。不主动轮换——真实设备 fp 不变。

### 2.4 协议指纹（profile.json 全量值）

| 项 | 值 | 出处 |
|---|---|---|
| salt_app (K2) | `f70f2a3fb531ea0960674df467b5ee4c` | MiyoQian，与 2.106.2 配对 |
| salt_web | `G1ktdwFL4IyGkHuuWSmz0wUe9Db9scyK` | MiyoQian |
| salt_x6 | `t0qEgfub6cvueAPgR5m9aQWWVciEer7v` | 三家一致 |
| app_version | `2.106.2` | MiyoQian BBS_VERSION |
| 签到提交头 app_version | `2.106.2`（**与 MiyoQian 一致**，不用 2.120.0——那是 BetterGI 流派） | 忠实原则 |
| csm_source | `home` | MiyoQian/BetterGI 一致 |
| sys_version | 按机型 os_version（不写死） | MiyoQian |
| UA (API) | `okhttp/4.9.3` | 三家一致 |
| UA (WebView) | `Android <os_version>; <model>` + Chrome/103.0.5060.129 + miHoYoBBS/2.106.2 | MiyoQian |
| gids body | **字符串** `{"gids":"5"}` | 三家一致 |
| x-rpc-device_fp | 有可信 fp 才带 | MiyoQian 原则 |

### 2.5 行为（忠实 MiyoQian + 偏差声明）

- 任务列表推断（mission 58/59/60/61），无预查；
- 全任务：签到+读帖+点赞+分享；
- **偏差**：1034/挑战/403/429 → **停止**（MiyoQian 原本接 solver 重试——本项目不接打码的既定边界不变，A 组测的是"除 solver 外的 MiyoQian 全套"）；
- 点赞/分享等 K2 签名接口启用——这正是需要 salt 配对正确的地方，也顺带验证配对正确性（错配会 -10001，立即可见）。

## 3. B 组详细设计：BetterGI 式极简方案

### 3.1 行为（核心）

1. 逐板块预查 `querySignInStatus?gids=<版块>`（web cookie + webstatic Origin/Referer，无 x-rpc 头）；
2. `is_signed=true` → 报已打卡，**不提交**；
3. 预查不确定/异常/网络失败 → **不提交**，记对应失败原因；
4. `is_signed=false` → 提交签到；
5. 提交后**回读**确认；回读不一致报"回读未确认"，不报成功；
6. 超时**不补发**；
7. 1034/挑战头/403/429 → 立即停止该账号后续社区写请求。

### 3.2 范围与指纹

- **只打卡**，不做读帖/点赞/分享——实验期间该组只有签到任务的米游币，无任务积分（用户已接受，主要收益本来就是签到）；
- 签到提交：**最小头**（device_id/client_type/app_version/channel/verify_key/csm_source/Referer/Cookie/DS）+ x6 + 字符串 gids；
- app_version：**`2.120.0`**（当前真实 App 版本，BetterGI 流派特征）；
- csm_source：`home`；UA：`okhttp/4.9.3`；
- **不做设备建设**：不申请 fp、不换机型——忠实 BetterGI 原设计，同时让 B 成为纯行为变量；
- 唯一 hygiene：device.id 为空时生成 uuid4 回写（真实客户端不可能空 id，这不算设备建设算修残缺）。

## 4. 控制组

mainline 1.0.2 现状不变。**不修补数字 gids 转录 bug**——它是现状的一部分，控制组的意义就是"什么都不动"（修复归属实验后主线工作）。

## 5. V4 挑战流观测（挂载设计）

- 实现为共享 core 的可选开关 `challenge_observe`，**挂载控制组基线**（mainline 行为+观测开关）+1 个不重要账号单独成组——审计裁决：在最高概率触发 1034 的基线流量上捕获挑战配置，避免 A 组通过后观测样本不足；
- 1034 后调 `createVerification?is_high=true`，**记录** gt/返回类型/响应头到插件日志（进 plugin_diagnostics 通道），**然后停止**——不解、不重发；
- 隐私边界：createVerification 是官方客户端弹验证码前的正常前置，观测性调用；响应不含账号内容，只含挑战配置。

## 6. 对游戏签到的影响分析（用户审计问题 4）

### 6.1 实证事实

- 游戏签到（game-cn-mainline）请求头**完全没有** `x-rpc-device_fp`（grep 零匹配）——fp 变更**物理上不可能**触及游戏签到；
- 游戏签到头**含** `x-rpc-device_id`——device_id 变化会影响游戏流量形态；
- 游戏签到走 `api-takumi/event/luna` 家族，与 `bbs-api` 社区接口是不同服务；
- luna 的 DS 用 web salt，与 BBS 的 K2/x6 体系无关——salt 变更不触及游戏。

### 6.2 风险断言

| 变更 | 影响游戏签到？ | 依据 |
|---|---|---|
| fp 申请/携带 | **否** | 游戏头根本无此字段 |
| salt/版本配对 | **否** | 不同签名体系 |
| BBS 专用头部形态 | **否** | 不同接口家族 |
| device_id/机型/os 变化 | **会触及，但低风险** | 游戏签到目前在空 id/乱 id 下全部正常——实证游戏端点对设备身份不敏感；且变得自洽真实只会更像正常流量 |

### 6.3 保护措施

1. 迁移前**备份全部账号 device_json**（sqlite 导出命令随部署手册提供）；
2. 游戏签到结果本来就是实验协议里的对照指标——A 组账号若游戏签到异常会**立即可见**；
3. 万一异常：恢复 device_json 备份即可回滚（fp/机型都是数据不是代码）；
4. B 组不动机型只补空 id，影响面更小。

## 7. 实验协议

### 7.1 分组（9 账号）

| 组 | 账号数 | 选择 | 备注 |
|---|---|---|---|
| 控制 | 2 | 任意 | mainline 现状 |
| A | 3 | **非重点账号**（审计裁决：设备突变+全量任务暴露不进重点账号） | 完整方案，样本最多——它是主候选 |
| B | 2 | **重点账号**（审计裁决：行为保守、写足迹最小、不改机型 fp，对游戏签到影响最小） | 极简方案 |
| V4 观测 | 1 | 最不重要 | A 实现+observe 开关 |
| 机动 | 1 | 剩余 | 替补 |

### 7.2 时间线

- **D0**（用户动作）：全部参试账号在官方 App 手动打卡+人机验证，风控状态归一；A/V4 组账号当天下发插件并首跑（设备自举+fp 申请发生在这次，设备突变与手动验证同日完成，叠加影响最小）；
- **D1/D2**：只跑自动首轮+既有一次自动重试，不手动补跑；
- 指标按模块细分：社区 captcha/成功/已签/接口失败/网络失败；**游戏签到只作对照**——A 组游戏签到异常 = 设备变更副作用警报。

### 7.3 判定矩阵

| 结果 | 结论 | 下一步 |
|---|---|---|
| A、B 都不过 | 账号/IP 风控主导 | 停止边际调整，转向账号/IP 层策略评估 |
| A 过、B 不过 | 设备身份/fp 是关键 | **消融 A**：去 fp 组、换版本组，找必要组件 |
| B 过、A 不过 | 写足迹是关键 | 预查模型移植 mainline 评审 |
| 都过 | 取低成本方案 | 对比 A\B 成本，消融验证 |
| 单组 D1 过 D2 复发 | 只能定性"可能降概率" | 延长观察，不宣称修复 |

### 7.4 消融阶段（D3+，仅当某组通过）

对通过组逐个移除组件：A 组去 fp（其余不动）/A 组换旧版本盐对/B 组去掉预查——每步至少观察 1 天。**反向消融的归因强度不低于正向单变量**，且前提是已经知道天花板存在。

## 8. 技术实施方案

### 8.1 插件架构

- 共享核心 `plugins/bbsvariantscore`（现有 719 行基础，需按本设计修订）+ 三个 wrapper：`bbs-exp-a`（MiyoQian 全套）、`bbs-exp-b`（极简）、`bbs-exp-a-observe`（A+V4 开关）；
- 全部迁移 `plugin_api=2`（当前 manifest 还是 v1，宿主 fail-closed 会拒执行）；
- 插件 id 用 `exp` 前缀明示实验性质；**永不合并 main**，从实验分支构建、sha256 校验、手动部署 `plus/`；
- 插件版本从 0.1.0 起，独立于 reference 体系。

### 8.2 宿主改动：**零（两项均已代码实证）**

- **per-账号插件选择 WebUI 已暴露**：admin.html `pluginAccountSelect`/`pluginAccountVersionSelect` + scope 账号列展示，无需补 UI；
- **capability 无宿主级域名白名单**：`network_hosts` 是**插件 manifest 自声明**（`capability.go` 逐请求比对 `pkg.Manifest.NetworkHosts`，宿主仅校验格式）——实验插件在自己 manifest 里加 `public-data-api.mihoyo.com` 即可，**宿主配置面零扩大**（比审计问题 8 假设的场景更安全）；
- device_updates 通道、plugin_diagnostics 诊断链已就位；
- 参照：reference 插件 already `plugin_api: 2`，迁移范例在树内。

### 8.4 实施顺序

1. 用户审计批准本设计稿；
2. 等用户 docs/UI 分支合并 main（避免基线冲突）；
3. 实验分支从新 main 重开基线，core 修订+三 wrapper+plugin_api=2 迁移；
4. 测试：单测覆盖自举幂等/fp 三重校验/预查分支/挑战即停；本地实例端到端跑通（假宿主）；
5. 构建+sha256+部署手册（含 device_json 备份/回滚命令）；
6. 用户执行 D0。

## 9. 审计问题清单（已于 2026-12-11 全部裁决，批准进入实施）

1. ~~A 组样本 3 个账号含重点账号~~ **裁决：拒绝**——重点账号改放 B 组，A 组全部非重点（已反映于 §7.1）——重点账号将经历设备突变+新指纹方案双重变化，接受吗？（替代：重点账号只放 B 组）
2. **机型按 account.id 取模派生**——**裁决：同意**——接受还是要手动指定哪账号用哪机型？
3. **A 组签到头版本用 2.106.2**——**裁决：同意**（忠实 MiyoQian）而非 2.120.0（BetterGI 值）——接受"各流派各忠其实"原则吗？（替代：A 组签到头也用 2.120.0，但那就不纯粹了）
4. **fp 不轮换**——**裁决：同意**——一次申请长期使用，接受？（MiyoQian 也是这个语义）
5. **B 组 device.id 补空**——**裁决：同意**（定性为底座残缺修复）
6. ~~V4 观测挂 A 实现~~ **裁决：改挂控制组基线**（已反映于 §5）
7. **控制组不修数字 gids bug**——**裁决：同意**
8. **放行 `public-data-api.mihoyo.com`**——**裁决：同意**


## 10. 架构修正案（2026-12-11 实施期用户指令，已执行）

实施阶段用户对分层提出三条架构指令，已全部落入实现：

1. **配置外置**：机型库、设备参数、fp 请求参数等可变内容不得硬编码进流程代码——
   机型库独立数据模块维护（`plugins/bbsutil/devicepresets.json`，embed，**每条目带 source 来源列**，
   当前全部 miyoqian，未来可并入其他来源）；协议参数全部外置 profile.json，调整免重编译。
2. **插件自包含**：流程实现（自举编排/fp 申请/签到行为）归各插件所有，不集中在共享库。
   共享层只保留纯无状态工具（DS 签名/uuid 派生/JSON 解析/挑战检测谓词/账号→机型映射/fp 校验谓词）。
   实验组间不共享流程代码，杜绝单点污染归因——这也镜像了 MiyoQian/BetterGI 本来各自独立的现实。
3. **共享库选用而非强制**：插件与宿主间唯一硬边界是 pluginapi 协议；任何插件可以完全不用
   bbsutil 自行实现一切，只要能对接宿主协议。

实施期发现的额外设计决策（测试驱动暴露）：

4. **设备档案初始化后冻结**：机型对齐仅在 os_version 为空（未初始化）时执行一次。
   已初始化设备永不重新对齐——真实设备不换机型，中途换档会让已注册 fp 与设备字段失去一致性。
   副作用：机型库 future 修订只影响新初始化账号，既有账号设备稳定（这本身符合设备语义）。
5. **端点原件勘误**（开发中对照 BetterGI/MiyoQian 原件修正）：
   - querySignInStatus 正确路径 `/apihub/api/querySignInStatus`（非 apihub/app/api 下）
   - createVerification 正确路径 `/misc/api/createVerification?is_high=true`（非 apihub 下）


## 11. 人机协作验证码恢复接入（2026-12-18，版本 0.2.0）

宿主侧 CR-0003（已合入 main）为 BBS 社区签到硬 1034 增加了人机协作恢复链路：
一次性邮件链接 → 用户浏览器官方 Geetest 真人验证 → 服务端两阶段中继（phase1 重试签到并取挑战材料，
phase2 verifyVerification + x-rpc-challenge 重试 + 回读归因）。插件契约加法演进：
宿主在恢复执行时下发 `interaction`（phase/challenge/resolution），插件在探测验证码时回传挑战材料。

三实验插件 0.1.0 → 0.2.0 同步实现该契约，设计裁定：

1. **恢复通道不属于实验变量**。恢复是用户显式发起的单次交互执行（人坐在浏览器前），
   不是自动流量——它不改变各组"自动签到流量形状"这一被观测对象。实验归因分析时，
   恢复执行（runner 中 trigger=captcha_recovery 的运行）应与自动运行分开统计。
2. **恢复实现保持各插件自身一致性**：头部形态（A 组全量头/B 组最小头/观测组 mainline 形状）、
   gids 转录（字符串/数字）、回读机制（A/观测组任务态回读、B 组 querySignStatus 逐板块回读）
   全部沿用各插件原生机制，不引入跨组统一——与 §10.2 自包含原则一致。
3. **B 组恢复 phase1 直接提交签到写（不做预查）**：恢复语义本身就是"用户要求重试这一次写"，
   预查在恢复通道没有信息价值（写是目的而非手段）。这偏离 B 组自动流量的"未确认不提交"原则，
   但仅适用于用户显式交互通道；自动流量行为不变。
4. **观测组恢复通道不触发观测钩子**：phase1 的 createVerification 调用本身是恢复链路的一部分，
   不计入"挑战流观测"（每运行最多一次观测的约束只适用自动流量）。
5. **端点外置沿用 §10.1**：createVerification/verifyVerification 端点进各 profile.json，免重编译。
6. **行为兼容性**：契约加法演进，0.2.0 插件在旧宿主上自动流量行为完全不变（interaction 字段不出现）；
   0.1.0 插件在新宿主上自动签到也不受影响，仅恢复通道会以 interaction_unsupported 优雅失败。
