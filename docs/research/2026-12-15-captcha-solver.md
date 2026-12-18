# 米游社验证码签到与自动过码调研报告

> **状态：专题调研证据附录，不构成已批准产品决策。** 本报告回答“公开项目是否实现了米游社验证码签到、当前验证码是否仍存在、自动过验证码的难度和代价”。是否调整第一版“不做验证码 provider / 打码服务”的既定范围，仍需用户在 [DECISIONS](../DECISIONS.md) 中显式决策；影响已批准范围时应建 CR。
>
> - 调研日期：2026-12-15
> - 调研方式：公开项目/文档/议题桌面调研 + 本项目既有真实运行证据；**未调用真实米哈游验证码链路，未充值或实测任何打码服务**。
> - 价格、成功率、题型支持均为公开资料在调研日的快照，可能随时变化；商业服务商宣传成功率不能视为已验证事实。

---

## 1. 结论摘要

1. **有公开项目实现了米游社验证码签到，且不止一种路线。** 高置信参照是 [MiyoQian](https://github.com/Marchen-orz/MiyoQian) 与 [Axiu-Plugin](https://github.com/AxiuCN/Axiu-Plugin)：它们都把商业/自托管打码服务接入签到流程，支持失败重试；上游 [MihoyoBBSTools](https://github.com/Womsxd/MihoyoBBSTools) 本身只提供 `game_captcha` / `bbs_captcha` hook，默认可返回 `None`，不自带可用 solver。另有手动/半自动路线：本地 HTML、一次性网页链接、App 内嵌 Geetest 组件。
2. **验证码/人机验证在当前仍然是真实风险，但不是所有账号、所有任务、所有时间必弹。** 本项目自己的 2026-12-09 真实运行已发生社区签到集中 `1034`，且同一轮游戏签到仍可能成功；公开项目直到 2026 年仍在维护验证码识别、手动验证和风险提示。它更像按账号、IP、设备指纹、历史行为、任务类型动态触发的风控，而不是固定协议错误。
3. **“自动过验证码”的协议接入难度是中等，真正难点不在 HTTP 调用。** 社区签到硬 `1034` 流程和游戏签到内嵌风控流程均有公开实现可参照；难点在于极验 v3/v4 差异、挑战一次性语义、题型/行为轨迹变化、失败重试放大、商业服务排队/超时，以及证明“真实写入成功”而不是误判。
4. **直接金钱成本很低，工程与风险成本不低。** TTORC/rrocr 公开资料显示单次极验识别大约是人民币分位级；2captcha 官方价格约 2.99 美元/1000 次。即使一个账号每天触发一次，商业打码现金成本通常也只是每账号每月几角人民币量级。但本项目当前契约明确把 solver/打码 provider 排除在插件契约 v2 之外，且禁止把打码服务商域名放入 `network_hosts`；因此合规、安全、架构和治理成本远高于单次识别费。
5. **不建议把既定决策直接改成“默认自动绕过验证码”。** 更稳妥的调整方向是：继续保持默认不启用；先利用现有 `plugin_observations` / `plugin_debug_transcripts` / `signin_evidence` 量化验证码频率；若频率证明人工处理成本过高，再单独批准一个**默认关闭、显式 opt-in、宿主侧托管 solver key、只发送挑战材料、严格限制重试与出域**的试点。
6. **若做自动 solver，推荐宿主侧 `captcha_solve` 能力，而不是让插件直连打码服务。** 这能把 solver API key、出域、超时、审计和脱敏留在宿主，符合现有凭据边界；这需要修订 [PLUGIN_CONTRACT](../PLUGIN_CONTRACT.md) v2 非目标/能力模型，属于框架性变化，不是单纯改 reference 插件。

---

## 2. 术语与范围边界

本报告把“验证码”拆成三类，不能混写：

| 类别 | 典型表现 | 本报告是否重点覆盖 |
|---|---|---|
| 社区签到硬人机验证 | `POST /apihub/app/api/signIn` 返回 `retcode=1034` | 是 |
| 游戏签到内嵌风控 | 签到接口 `retcode=0`，但 `data.success=1` 或 `data.is_risk=true` | 是 |
| 登录、AIGIS、游戏记录查询等其他验证 | `1034` / `10035` / `10041` / `x-rpc-aigis` 等，场景和参数不同 | 只作为生态证据，不作为本项目签到实现范围 |

自动化客户端看到的通常不是“弹窗”本身，而是 API 返回错误码或挑战材料；官方米游社 App/网页把这些材料渲染成 Geetest 交互界面。本文中“弹验证码”按用户语义理解为“触发人机验证/风控挑战”。

---

## 3. 当前验证码是否仍存在

### 3.1 结论

**仍存在，且当前仍会影响自动签到；但触发率是动态、分层的，不能写成“现在必弹”。**

高置信事实：

- 本项目 2026-12-09 的真实运行已发生社区签到集中 `1034`；同轮游戏签到仍可能成功，说明不能用聚合 `captcha` 状态掩盖模块差异。该事件及后续归因已记录在 [RESEARCH](../RESEARCH.md) 第 11 节。
- [MihoyoBBSTools#236](https://github.com/Womsxd/MihoyoBBSTools/issues/236) 从 2025-03 起持续报告“社区签到触发验证码”，2026-06 仍有用户反馈填写 fp 后每天触发。
- MiyoQian 在 2026 年把“自动过验证码”作为重大功能，并明确提示：米游币任务比游戏社区签到更容易遇到验证码或风控；真机设备信息不能保证不再出现验证码。
- Axiu-Plugin、AstrBot 米游社签到插件等 2026 年仍维护自动过码或一次性真人验证页面，说明验证码不是已经消失的历史问题。

反向/限定证据：

- 公开 issue 中也有用户长期未触发验证码；test_nine 维护者曾说自己“大半年没跳验证”。这支持“触发率因账号、IP、设备、行为而异”，不支持“所有账号必然每天触发”。
- 本项目 2026-12-08 同批账号曾成功，2026-12-09 集中触发，说明状态会随时间/风控窗口变化。
- 2026 年上游 issue 还同时存在 `-100`、`-10001`、扫码/凭据、协议漂移等失败，不应把所有失败都归因于验证码。

### 3.2 对当前触发规律的保守判断

| 判断 | 置信度 | 依据 |
|---|---|---|
| 验证码风控仍然活跃 | 高 | 本项目真实运行 + 2026 年活跃项目持续适配 |
| 社区/米游币写操作比游戏签到更容易触发 | 中高 | MiyoQian 明确提示 + 本项目社区集中触发而游戏同轮可成功 |
| 稳定 device_id/fp/profile 可以降低失败面，但不能保证消除验证码 | 高 | 上游 2026 issue、MiyoQian 设备信息说明、本项目 fp 对齐后仍触发 |
| 手动在官方 App 完成验证可能暂时清除或降低风控状态 | 中 | 本项目一次真实观察：官方 App 手动打卡后次日自动化恢复；样本太少，不能写成保证 |
| 当前挑战到底是极验 v3 还是 v4 | **不能确定** | 本项目日志当时只到 `1034`，没有 createVerification 初始化响应；公开实现同时支持 v3/v4，且不同场景/版本可能返回不同形态 |

---

## 4. 公开项目实现情况

| 项目/路线 | 实现程度 | solver / 验证方式 | 对本项目的参考价值 | 限制 |
|---|---|---|---|---|
| [Womsxd/MihoyoBBSTools](https://github.com/Womsxd/MihoyoBBSTools) | 上游主线签到实现；包含验证码处理流程 | `captcha.py` 的 `game_captcha` / `bbs_captcha` 是 hook，默认可返回 `None` | 协议流程与项目演进史参照 | 本身不是开箱即用的自动过码方案 |
| [Marchen-orz/MiyoQian](https://github.com/Marchen-orz/MiyoQian) | 活跃项目，明确宣称支持自动过验证码；默认关闭 | 打码狗、自定义接口；自动区分 v3/v4；最多按 `max_retries` 重新获取挑战 | **最高价值参照**：任务解析、v3/v4 数据模型、重试纪律、429/503 排队、余额通知、隐私边界 | Python 项目；商业接口多为 HTTP 文档形态；本项目不能直接照搬架构 |
| [AxiuCN/Axiu-Plugin](https://github.com/AxiuCN/Axiu-Plugin) | 米游社签到 + 自动过码；社区签到最多重试 3 次 | test_nine、ttocr、2captcha、GT-Manual 手动回退 | 证明多 provider + 手动回退在真实用户生态中存在 | 依赖 Yunzai/Python/Node 生态；与本项目单二进制目标冲突 |
| [luguoyixiazi/test_nine](https://github.com/luguoyixiazi/test_nine) | 自托管极验 solver 服务，不是签到项目 | FastAPI/Docker + ONNX/视觉模型，处理九宫格和点选 | 证明自托管 AI solver 可行 | 需要 Python/模型/持续维护；作者也承认轨迹/行为可导致“识别正确但验证失败” |
| [Sakamakiiizayoi/ttocr_auto](https://github.com/Sakamakiiizayoi/ttocr_auto) | ttocr/2captcha 到 nonebot mystool 的适配层 | 商业打码 | 证明商业 solver 接入形态成熟 | 不是独立 solver；文档中的最低充值信息是旧快照 |
| [starudream/miyoushe-task](https://github.com/starudream/miyoushe-task) | Go 项目，曾支持 rrocr/ttocr；已归档 | 商业打码 + `geetest.html` 手动输入 gt/challenge | 证明 Go 集成商业打码与手动 HTML 兜底技术上可行 | 已归档，不能证明当前有效性 |
| [having5548/TravelerNote](https://github.com/having5548/TravelerNote) | 游戏签到自动；社区签到刻意只做手动 | 可配置 HTTPS“无感验证”接口；失败后网页手动完成再重试 | 很好的产品边界参照：自动/手动分流、区分游戏与社区 | 移动 App 形态与共享 Web 服务不同 |
| [BTMuli/TeyvatGuide](https://github.com/BTMuli/TeyvatGuide) | 桌面 App 内嵌 Geetest 组件 | 用户手动完成 v3/v4 验证 | 证明 v3/v4 手动辅助 UI 可行 | 桌面 App 内嵌组件，不等于服务端无人值守 |
| [AstrBot 米游社签到插件](https://plugins.eloina.cn/plugin/PhiLia011/astrbot_plugin_mihoyo_signin) | 查询遇 `1034/10035/10041` 时生成一次性验证链接 | 用户打开网页完成官方极验，插件再重试 | 对共享 Web 服务很有启发：人机协助而非打码 | 公开说明主要面向查询场景；仍需验证签到写链路适配 |
| [MA-Warehouse/MAVerify-Plugin](https://github.com/MA-Warehouse/MAVerify-Plugin) | 把游戏极验挑战交给外部验证程序 | v3 号称真实链路验证；v4 是预适配 | 提供重要反例：`refresh` 模式会把 Cookie 交给外部程序 | **本项目不应复制 Cookie 外传模式** |

结论：**“有没有人做过”不再是问题；问题是哪条路线符合本项目的部署形态、凭据边界、合规承受度和用户交互模型。**

需要区分“实现存在”和“长期可靠有效”：上述项目能证明协议链路和 solver 接入已被实现，但公开资料普遍缺少可复现的分账号、分题型、分时间成功率统计。README 宣称、单次用户反馈和服务商宣传都不能外推为本项目生产环境的成功率；若本项目进入试点，必须自行采集 write confirmed、重试次数、费用和后续风控变化。

---

## 5. 公开实现中的签到验证码协议形态

以下是公开代码层面的协议结构摘要，不代表本项目已做真实环境复验。

### 5.1 社区签到硬 `1034` 流程

公开实现中的主线流程：

1. 社区签到 `signIn` 返回 `retcode=1034`。
2. 客户端请求 `createVerification?is_high=true` 获取挑战材料。v3 常见字段是 `gt/challenge`；v4 形态可能是 `captcha_id/risk_type` 或嵌套 `geetest_v4/v4_info`。
3. solver 或人工完成挑战：
   - v3 结果核心字段是 `challenge/validate`，`seccode` 通常为 `validate + "|jordan"`；
   - v4 结果核心字段是 `lot_number/captcha_output/pass_token/gen_time`；提交时按公开实现补充 `captcha_version=v4` 语义，`captcha_id` 主要是挑战输入，不能假设一定需要在业务提交中原样回传。
4. 客户端把结果提交到 `verifyVerification`；成功后服务端返回一个新的业务 challenge。
5. 客户端把该 challenge 放入 `x-rpc-challenge` 重试社区签到。

关键纪律：**挑战一次性使用**。solver 返回结果但提交失败时，不应原样重发同一个挑战，而应重新获取挑战再识别；MiyoQian 也明确把非排队类识别失败交给“重新获取验证码”流程处理。

### 5.2 游戏签到内嵌风控流程

游戏签到并不一定走社区签到的 `createVerification` 硬流程。公开实现中常见形态是：

1. 签到接口返回 `retcode=0`，但 `data.success=1`（v3 常见）或 `data.is_risk=true`（v4 语义）。
2. 响应 `data` 内直接带有挑战材料：
   - v3：`gt/challenge`；
   - v4：`geetest_v4` / `v4_info` / `captcha_id/risk_type`。
3. solver/人工产出结果。
4. 客户端把结果作为 `x-rpc-*` 头加入**下一次签到请求**：
   - v3：`x-rpc-challenge/x-rpc-validate/x-rpc-seccode`；
   - v4：`x-rpc-captcha_version/x-rpc-gt_version/x-rpc-lot_number/x-rpc-captcha_output/x-rpc-pass_token/x-rpc-gen_time`。
5. 如果仍返回风险状态，则重新签到获取新挑战，而不是重复使用旧结果。

### 5.3 v3/v4 不能假设

- TeyvatGuide 类型定义和 MiyoQian `parse_task` 都按 v3/v4 双形态处理。
- MAVerify 文档称游戏平台“目前暂未实际下发 V4”但已做预适配；genshin.py 2026 年 PR 又显示 HoYoLAB/App 登录场景已出现 v4。二者并不矛盾：**登录、游戏记录、社区签到、游戏签名的版本 roll-out 可能不同**。
- 本项目目前没有真实 createVerification/签到挑战初始化证据，不能断言自己遇到的是 v3 还是 v4。任何实现都应做版本自动识别，并把未知形态保守归类为 `captcha` 或 `partial`，不得当作成功。

---

## 6. 自动过码的难度评估

### 6.1 技术难度分解

| 工作项 | 难度 | 说明 |
|---|---:|---|
| 社区 `1034` 流程接入 | 中 | 公开实现完整，HTTP 流程本身不复杂；需要正确处理 DS、请求头、挑战换取和一次性语义 |
| 游戏签到内嵌风控接入 | 中 | 公开实现完整；需要区分 `retcode` 与 `data.success/is_risk`，避免把内嵌风控误判成凭据失效或普通失败 |
| v3/v4 自动识别 | 中 | 字段形态有公开参照，但真实 roll-out 不稳定；需要保守 fallback |
| solver API 调用 | 低-中 | 商业接口多为提交/轮询或同步返回；429/503、超时、余额、结果有效期需要处理 |
| 自托管视觉 solver | 高 | 模型、ONNX 运行时、题型覆盖、轨迹/行为模拟、持续更新都不是一次性工作 |
| 证明真实签到成功 | 中 | 不能只看“已签到”；必须用签到前状态、写入响应、签到后状态或奖励/天数变化归因。本项目已有 D-0031 的 `signin_evidence` 基础 |
| 本项目架构内合规接入 | **中高** | 当前 PLUGIN_CONTRACT v2 明确排除 solver；不是单纯插件代码工作量 |

### 6.2 “识别图片正确”不等于“通过风控”

即使视觉识别答案正确，米哈游/极验仍可能根据轨迹、设备、IP、账号历史、挑战上下文、时间行为判断为自动化。test_nine 作者明确提醒过“验证正确但结果失败”的轨迹/行为问题；MiyoQian 也提示真机设备信息不能保证无验证码。

因此自动 solver 的现实目标是：**提高单次被拦截请求的通过率**，不是承诺解除风控、降低账号风险或让账号从此不弹验证码。

---

## 7. 成本评估

### 7.1 商业 solver 现金成本（公开资料快照）

| 服务 | 公开价格/计费 | 粗略单次成本 | 关键限制 |
|---|---|---:|---|
| TTORC | 充值比例 1 元=1000 点；极验三代/四代全类型项目 388/488 各 10 点；识别失败不扣点 | 约 ¥0.01/次 | 官方对接文档示例使用 `http://api.ttocr.com`；结果有效期约 60 秒；是否支持 HTTPS 需实测确认 |
| rrocr | 充值比例 1 元=1000 点；公开价格表显示极验题型 5/10/20 点 | 约 ¥0.005-0.02/次 | 接口文档同样以 HTTP 示例为主；价格表注明以系统类型设置为准 |
| 打码狗 | 极验二代/三代/四代题型多为 100 特殊积分 | **无法可靠折算** | 公开价格页列出积分，但未清晰给出基础人民币/特殊积分换算；文档接口为 HTTP |
| 2captcha | Geetest v3/v4 官方价格约 $2.99/1000 solves | 约 $0.00299/次（约人民币分位级，汇率浮动） | 官方 API 使用 HTTPS；异步 task/poll 模式，集成略复杂；成功率和米游社适配不能只看宣传 |
| NexCaptcha | 公开宣传 Geetest v4 $4.49/1000、成功率 98.6% | 约 $0.00449/次 | 服务商宣传数据，未独立验证；需额外尽调 |

按“一个账号每天触发一次、每天一次识别”粗算：TTORC 约 ¥0.30/账号/月；10 个账号约 ¥3/月。若每次触发最多重新获取并识别 3 次且都计费，则上限约放大 3 倍。这个数字说明：**现金成本通常不是主要矛盾**。主要成本是 API key 保管、传输安全、隐私/合规、重试放大、工程维护和账号风控。

旧适配层文档称 TTORC 最低充值约 ¥30、2captcha 最低充值约 $3；这不是本次在官方支付页复核到的当前事实，只能作为“初始投入也很小但非零”的低置信参考。若进入实施评审，应以注册后官方账户内实时价格、最低充值、退款/失败扣费和隐私条款为准。

### 7.2 传输安全是供应商选择的硬门槛

TTORC、rrocr、打码狗的公开接入文档大量使用明文 HTTP 示例。即便服务端实际也接受 HTTPS，也必须实测确认；在未确认前不应把携带 API key/userkey 的请求按 HTTP 发出。2captcha 官方 API 是 HTTPS，但接入模式和数据政策仍需尽调。

### 7.3 自托管 solver 成本

test_nine 类服务的边际现金成本接近零，但代价转移到：

- Python/FastAPI/Docker/ONNX 运行时；
- 模型文件下载、版本更新和题型覆盖；
- CPU/GPU 资源与可用性监控；
- 米哈游/极验题型变化后的重新训练或等待上游更新；
- 与本项目“单个静态 Go 二进制、服务器不依赖 Python”的部署目标冲突。

因此自托管 solver 更适合作为独立 sidecar 或爱好者部署项，不适合作为本项目第一版默认依赖。

### 7.4 工程与治理成本

对本项目而言，生产级自动 solver 至少需要：

1. 明确产品决策与风险披露，修改 PRD 非目标/延期范围；
2. 修订 PLUGIN_CONTRACT 的能力模型和 v2 非目标；
3. 新增 solver provider 配置与 API key 秘密资产模型，纳入 SECURITY 加密/脱敏边界；
4. 设计宿主侧 solver 调用、出域、超时、重试、余额/配额和审计；
5. reference 插件支持两类签到挑战流程与 v3/v4 解析；
6. 通知、Web 指引、run evidence、reason_code 区分 solver 未启用/失败/余额不足/提交失败；
7. fake host + 等价性夹具 + 受限真实账号 canary 验证。

许可也需要纳入评审：MiyoQian、starudream/miyoushe-task、Axiu-Plugin 等 license 不同，Axiu-Plugin 为 GPL 系列；本项目应优先按公开协议行为做独立实现。若直接复制代码或改写实质表达，必须先审查许可证兼容性，不能把“公开可见”当作“可随意复制”。

这不是一个“加几行 HTTP 调用”的变更。

---

## 8. 本项目当前架构的硬约束

当前项目已经具备良好的基础：

- `captcha` 是一等结果状态，不自动重试；
- 指引明确建议官方 App 手动验证、不要连续重试；
- D-0031 已提供 `plugin_observations`、`plugin_debug_transcripts` 和 `signin_evidence`，可用于未来实验归因；
- 插件化架构让签到协议变化可以更快跟进。

但 [PLUGIN_CONTRACT](../PLUGIN_CONTRACT.md) v2 对 solver 有明确硬约束：

1. 第 13 节明确写出：验证码 solver/打码 provider 集成不属于契约 v2，不得由实现悄悄引入；`network_hosts` 不得包含打码服务商域名。
2. `http_json` 只允许 `https://`，host 必须精确命中 manifest `network_hosts`；自定义 solver URL、局域网 HTTP solver 都不能在现有契约下直接调用。
3. v2 secret refs 只有 `cn_cookie/stoken/os_cookie`；没有 solver API key/userkey 的秘密模型。
4. `direct_network` 只是保留名，v2 宿主不实现；让 reference 插件私自直连 solver 会绕开宿主审计、超时、脱敏和出域控制，即使技术上可行也不符合契约纪律。

因此，本项目若要做 solver，推荐路径是：

```text
插件识别挑战并发出 captcha_solve capability 请求
    -> 宿主读取已加密保存的 solver key
    -> 宿主调用经批准的 solver endpoint
    -> 宿主只把 validate/v4 结果返回插件
    -> 插件重试米哈游签到
```

这样插件仍不接触任何 solver key；宿主可以统一审计、限流、脱敏、关闭功能和记录成本。该设计需要作为契约演进单独评审。

---

## 9. 安全、隐私与合规风险

### 9.1 秘密与隐私边界

可接受的最小数据原则：

- 只向 solver 发送挑战材料，如 v3 `gt/challenge`、v4 `captcha_id/risk_type`、必要 referer/UA；
- **绝不发送** Cookie、SToken、LToken、ticket、账号密码、SMTP、加密密钥、日志 token；
- 不发送可选 Cookie；不采用 MAVerify `refresh` 这种会把 Cookie 交给外部程序的模式；
- solver API key/userkey 是新的秘密资产，必须加密落库、禁止进入日志/通知/截图/transcript；
- gt/challenge/validate 不是长期凭据，但属于挑战材料和账号操作上下文，应按敏感调试字段处理；`plugin_debug_transcripts` 已有类似边界可复用。

### 9.2 第三方数据共享

即使是熟人社群，启用第三方 solver也意味着把账号行为的一部分外包给第三方。管理员至少应向用户明示：哪个 provider、发送哪些字段、不发送哪些字段、费用和失败行为。更稳妥的产品形态是账号级 opt-in；是否必须账号级，是待用户决策点。

### 9.3 服务条款与账号风险

米游社用户服务协议公开文本包含“未经米哈游事先明确书面许可，不得以机器人软件、蜘蛛软件、爬虫软件等任何自动程序、脚本、软件获取米游社软件及相关服务的任何信息、内容及数据”等约束。米哈游/游戏官方公告也表明第三方自动化工具可能导致账号处罚、奖励回收或封禁。

需要客观表述：本项目自动签到本身已经处于第三方自动化灰区；**自动过验证码是在风控明确拦截后继续完成写操作，风险程度高于单纯协议签到**。这不一定构成法律意义上的违法行为，但明显增加服务条款/账号处罚风险。报告不能替用户做合规结论，只能说这是必须显式接受的产品风险。

### 9.4 风控反馈风险

- solver 通过单次挑战不等于清除账号风控；
- 高频自动重试可能进一步增加账号/IP/设备风险；
- 商业 solver 的识别速度、代理、行为轨迹可能与真实用户差异明显，反而形成更稳定的风控特征；
- 失败重试会同时放大现金成本、上游写请求面和风控暴露。

因此任何实现都必须默认关闭、低速、有限重试，并保留一键停用。

---

## 10. 可选产品路线比较

| 路线 | 用户体验 | 现金成本 | 工程成本 | 安全/合规风险 | 适合条件 |
|---|---|---:|---:|---:|---|
| A. 维持现状：检测到 captcha，引导官方 App 手动验证 | 触发时需用户手动处理；但最清晰 | 0 | 已基本完成 | 相对最低 | 触发频率低、用户可接受偶尔手动 |
| B. WebUI 一次性人工验证链接/内嵌官方 Geetest | 用户不用打开官方 App，但仍需人工 | 0 | 中 | 低于自动 solver，但仍是第三方页面承载挑战 | 想降低操作摩擦，不要求完全无人值守 |
| C. 商业 solver 自动过码 | 接近无人值守 | 分位级/次 | 中高（因本项目契约/密钥/审计） | 最高：条款、账号风控、第三方数据共享 | 验证码频率高且用户明确接受风险 |
| D. 自托管 AI solver sidecar | 接近无人值守 | 边际低，运维高 | 高 | 数据不必出域给商业 provider，但模型/行为不可靠；部署复杂 | 有运维能力、愿意持续追模型和题型 |
| E. 混合：默认手动，opt-in solver，失败回退人工 | 灵活 | 可控 | 高 | 风险可被显式分层 | 长期最合理，但首期范围最大 |

### 10.1 人工验证链接路线的实现要点

公开生态已经证明“让用户在受控网页完成官方 Geetest，再由服务端继续原请求”可行；它在本项目中的合理形态不是反向代理米哈游登录，也不是把 Cookie 下发给浏览器，而是：

1. 服务端用宿主内凭据创建或接收签到挑战，数据库只保存一次性 challenge 状态、过期时间、账号/任务关联和完成状态；
2. WebUI 生成一次性页面或入口，加载官方 Geetest v3/v4 组件，用户在浏览器中真人完成挑战；
3. 浏览器只把 challenge/validate 或 v4 结果提交回本服务，不接触 Cookie/SToken；
4. 服务端完成 `verifyVerification` 或携带 `x-rpc-*` 头重试签到，随后立即作废该次状态；
5. 日志和调试 transcript 只保留哈希/脱敏事实，不保存完整挑战结果。

这条路线的工程成本主要在 v3/v4 前端组件适配、一次性状态机、CSRF/TTL、防重复提交和签到恢复交互。它不能做到无人值守，也不能证明会像官方 App 手动验证一样降低后续风控；但它不需要 solver key、按次付费或把挑战材料交给商业 provider。

### 10.2 建议

1. **短期不建议推翻“默认不做自动过码”的底线。** 目前证据足以证明“能做”，但不足以证明“必须默认做”。
2. **先用现有观测能力量化 1-2 周。** 至少按账号、模块、任务、原因码统计：硬 `1034`、游戏内嵌风控、credential_expired、其他协议错误。没有频率数据，很容易为低频问题引入高权限第三方依赖。
3. **若数据证明人工处理成本过高，优先批准一个小范围 opt-in 试点，而不是全量默认开启。** 建议范围：
   - 只做宿主侧 `captcha_solve` capability，不允许插件直连 solver；
   - solver key 加密保存，传输必须 HTTPS；
   - 默认关闭，管理员显式启用；是否账号级 opt-in 待决策；
   - 只发送挑战材料，禁止 Cookie/账号凭据；
   - 初期只选择一个 provider 或一个自定义 HTTPS 接口规范；
   - 每次触发最多重新获取 1-2 次，另设账号级每日 solver 调用上限；
   - 失败仍回落到现有 `captcha` 手动指引；
   - 用 `signin_evidence` 区分 write accepted/write confirmed，禁止把“已签到”当作 solver 成功证据；
   - 先 canary 少数账号，保留一键停用。
4. **如果用户对第三方共享和条款风险敏感，路线 B（人工验证链接）可能是更好的第一步。** 它不能做到完全无人值守，但显著降低“打开官方 App 找入口”的摩擦，也不需要 solver key 和持续费用。
5. **不建议首期做自托管视觉 solver。** 它会把项目从签到服务拖入模型运维和题型对抗，不符合单静态二进制部署目标。

---

## 11. 建议的决策问题

用户若考虑调整既定决策，建议逐项回答，而不是只问“做不做验证码”：

1. **风险接受**：是否接受在风控已明确拦截后仍自动完成写操作的账号/条款风险？
2. **数据共享**：是否接受把挑战材料发送给第三方 solver？是否必须账号级 opt-in？
3. **路线优先级**：先做人工验证链接，还是直接做商业 solver opt-in？
4. **provider 约束**：只允许 HTTPS provider/自定义 HTTPS endpoint，还是愿意尽调 TTORC/rrocr/打码狗是否支持 HTTPS？
5. **重试与预算**：每次触发允许几次重新获取？每账号每日 solver 调用和费用上限是多少？
6. **验证门槛**：试点达到什么证据才算成功？例如连续若干天、多少账号、write confirmed 比例、无 credential/risk 恶化迹象。

---

## 12. 主要证据来源

以下链接均为 2026-12-15 桌面调研快照；外部事实以原站当前内容为准。

### 12.1 公开实现

- [Womsxd/MihoyoBBSTools](https://github.com/Womsxd/MihoyoBBSTools)：上游签到参照；验证码 hook 与社区签到 `1034` 问题史。
- [MihoyoBBSTools#236](https://github.com/Womsxd/MihoyoBBSTools/issues/236)：社区签到验证码长期/持续触发证据。
- [Marchen-orz/MiyoQian](https://github.com/Marchen-orz/MiyoQian)：自动过验证码、打码狗/自定义接口、v3/v4、重试纪律、设备信息局限。
- [AxiuCN/Axiu-Plugin](https://github.com/AxiuCN/Axiu-Plugin)：test_nine/ttocr/2captcha + 手动打码回退；签到最多重试 3 次。
- [luguoyixiazi/test_nine](https://github.com/luguoyixiazi/test_nine)：自托管视觉 solver。
- [test_nine#5](https://github.com/luguoyixiazi/test_nine/issues/5)：题型覆盖和游戏差异证据。
- [test_nine#4](https://github.com/luguoyixiazi/test_nine/issues/4)：网络/题型/轨迹导致失败与维护成本证据。
- [Sakamakiiizayoi/ttocr_auto](https://github.com/Sakamakiiizayoi/ttocr_auto)：商业 solver 适配层与最低充值旧快照。
- [starudream/miyoushe-task](https://github.com/starudream/miyoushe-task)：Go + rrocr/ttocr + `geetest.html` 手动兜底；已归档。
- [having5548/TravelerNote](https://github.com/having5548/TravelerNote)：游戏自动、社区手动、无感验证接口/手动网页回退的产品边界参照。
- [BTMuli/TeyvatGuide](https://github.com/BTMuli/TeyvatGuide)：v3/v4 手动 Geetest 组件参照。
- [AstrBot 米游社签到插件](https://plugins.eloina.cn/plugin/PhiLia011/astrbot_plugin_mihoyo_signin)：一次性真人验证码网页。
- [MA-Warehouse/MAVerify-Plugin](https://github.com/MA-Warehouse/MAVerify-Plugin)：v3 接管、v4 预适配、Cookie 外传风险反例。
- [genshin.py#358](https://github.com/seriaati/genshin.py/pull/358)：HoYoLAB/App 登录场景的 Geetest v4 适配与 roll-out/请求头差异证据；不直接证明签到场景已切换 v4。
- [Snap Genshin 文档](https://deepwiki.com/Snap-Hutao/Snap.Hutao/6.2-daily-check-in)：项目级历史反证——曾因无法可靠绕过行为识别而停维护自动签到；仅作态度/风险证据，不作当前协议证据。

### 12.2 打码服务价格/API

- [TTORC 项目价格](https://www.ttocr.com/docs?slug=zzprobe1920)：1 元=1000 点，极验三代/四代 10 点，失败不扣点。
- [TTORC 极验对接文档](https://www.ttocr.com/docs?slug=geetest-doc)：提交/轮询、60 秒有效期、频率限制、HTTP 示例。
- [rrocr 识别接口](https://www.kancloud.cn/rrocr/rrocr/2294925)：v3/v4 参数、返回结构、HTTP 示例。
- [rrocr 价格](https://www.kancloud.cn/rrocr/rrocr/2294926)：充值比例与 5/10/20 点题型价格。
- [打码狗价格](http://www.damagou.top/price.html)：极验题型 100 特殊积分；充值赠送表。
- [打码狗开发文档](http://www.damagou.top/help.html)：v3/v4 API 参数及 HTTP 示例。
- [2captcha Geetest API](https://2captcha.com/p/geetest)：v3/v4 支持、HTTPS API、约 $2.99/1000 solves。
- [NexCaptcha Geetest v4](https://www.nexcaptcha.com/captcha/geetest-v4/)：价格与成功率宣传，未独立验证。

### 12.3 条款/风险

- [米游社用户服务协议](https://www.miyoushe.com/ys/agreement)：自动化程序/脚本获取服务信息的限制条款。
- [原神第三方工具处理说明](https://ys.mihoyo.com/main/news/detail/160792)：第三方自动化工具可能导致账号封禁、奖励回收；该公告针对游戏工具，作为账号风险方向性证据使用。
- [HoYoverse Terms of Service](https://genshin.hoyoverse.com/en/company/terms)：禁止使用干扰/破坏服务的软件、脚本、插件；作为国际服/通用条款参照。

### 12.4 本项目内部证据

- [RESEARCH](../RESEARCH.md) 第 11 节：2026-12-08/09/10 验证码真实运行归因。
- [PRD](../PRD.md)：第一版延期“验证码 provider / 打码服务”，非目标包括不承诺绕过验证码或规避风控。
- [PLUGIN_CONTRACT](../PLUGIN_CONTRACT.md)：v2 能力、secret refs、`network_hosts`、captcha 不重试语义、第 13 节 solver 非目标。
- [SECURITY](../../SECURITY.md)：现有秘密资产、日志/调试 transcript 边界。
