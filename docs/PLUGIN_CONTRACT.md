# 签到插件契约 v2

> **状态：生效。** 本文件描述当前宿主与 reference 插件实际执行的契约。
> 生效后，本文档成为宿主（`mhy-signin` 主程序）与签到插件之间契约的权威来源。
> 实施路线、阶段划分与决策点见 [PLUGIN_PLAN](PLUGIN_PLAN.md)。
>
> 修订记录：2026-12-10 形成 v1 初版；2026-12-11 在初始采用期按用户明确指示纠正传输设计并提升为 v2：移除冗余 `body_json`，传输/响应资源上限改为宿主部署配置，不再保留 v1 artifact 兼容包袱。

本文档约定宿主与外部可执行插件之间的：插件包布局、manifest 格式、进程执行模型、消息协议、能力（capability）模型、凭据引用机制、结果模型、版本兼容规则与安全要求。

关键词 **MUST / MUST NOT / SHOULD / MAY** 按 RFC 2119 语义使用。

---

## 0. 契约版本与演进规则

- 当前契约版本：`plugin_api = 2`。v1 已在初始采用期撤回；当前宿主 **MUST** 拒绝执行 `plugin_api=1` artifact，避免旧 hardcoded 256 KiB 传输假设与新宿主混用。
- 加法演进（新增可选字段、新增消息类型、新增 capability 等向后兼容扩展）不提升 `plugin_api`；宿主与插件实现 **MUST** 忽略未知字段。枚举集合的增加（如新 status）按破坏性变更对待，除非本文档明确将其列为加法演进。
- 破坏性变更（改变既有必填字段语义、删除字段、改变消息帧格式、改变既有消息的处理顺序）必须将 `plugin_api` 提升为新的整数版本，并在本文档追加新版本章节；旧版本章节保留。
- 宿主 **MAY** 同时支持多个历史 `plugin_api` 版本；是否废弃旧版本由版本/发布政策决定。当前实现只接受 v2。
- 插件在 manifest 中声明唯一的 `plugin_api`（见 §3）。宿主不支持该版本时，插件视为不可用，**MUST NOT** 被选择或执行。
- `manifest_version` 的演进规则：新增**可选**字段不提升 `manifest_version`；新增**必填**字段或改变既有字段语义时提升，且宿主 **MUST** 在一段时间内继续接受旧 `manifest_version` 的 manifest（具体兼容窗口由宿主版本政策决定）。

---

## 1. 术语与角色

| 术语 | 含义 |
|---|---|
| host / 宿主 | `mhy-signin` 主程序进程，负责调度、串行执行、凭据保管、能力代理、结果落库与通知。 |
| plugin / 插件 | 一个独立的可执行程序（static Go binary 或等价物），实现一类签到模块的协议逻辑。 |
| plugin package / 插件包 | 一个版本化目录，包含 manifest、可执行文件与可选 profile，见 §2。 |
| manifest | `plugin.json`，描述插件身份、版本、入口、凭据要求、网络范围等元数据，见 §3。 |
| profile | `profile.json`，插件包内的协议资料数据（URL、salt、版本号、板块/游戏元数据等），由宿主读取并通过 `run` 消息传给插件，见 §6.1。 |
| job | 一次插件调用承担的执行单元：一个账号 × 一个模块。 |
| capability | 宿主提供给插件的受控能力。v1 只定义 `http_json` 一个 capability。 |
| secret ref | 不透明凭据引用标记，插件用它引用宿主持有的秘密，本身不是秘密值，见 §7.2。 |
| builtin | 编译进宿主的内置实现，作为回退方案，行为不受本契约约束。 |

模块类型（`kind`）v2 定义两个：

| kind | 含义 |
|---|---|
| `bbs` | 米游社社区签到及帖子任务。 |
| `game.cn` | 国服游戏签到（一个插件可实现多个游戏）。 |

---

## 2. 插件包布局

运行时插件根目录默认为宿主工作目录下的 `plus/`（宿主配置可覆盖）。布局：

```text
plus/
  bbs/
    <plugin-id>/
      <semver-version>/
        plugin.json            # 必填，manifest
        plugin-linux-amd64     # 入口可执行文件，文件名由 manifest entry 指定
        plugin-windows-amd64.exe  # 可选，仅开发/测试环境使用
        profile.json           # 可选，协议资料
  games/
    <plugin-id>/
      <semver-version>/
        ...
```

规则：

1. `<plugin-id>` 只允许小写字母、数字、`.`、`_`、`-`；`<semver-version>` 必须符合语义化版本。
2. 同一 `<plugin-id>` 下多个版本目录并存；选择/回滚以版本目录为单位。
3. 插件包一旦部署到服务器即视为**不可变**：任何变更（包括只改 `profile.json`）都必须以新版本目录发布，不得在原地修改。原版本保留用于回滚，清理策略由部署/备份政策另行规定。
4. `plus/` 目录对服务运行用户只读；插件 artifact 的安装与更新由管理员通过受信渠道完成，**不经过 Web 界面上传**。
5. 宿主扫描时忽略：不符合命名规则的目录、manifest 缺失/解析失败、`plugin_api` 不受支持、入口文件缺失的插件包；扫描结果中对管理员可见并标注原因。扫描 **MUST** 使用不跟随符号链接的方式检查（`Lstat` 或等价物），拒绝符号链接与非普通文件，并在 Linux 目标上校验入口文件具有可执行位——避免 symlink 逃逸与"看起来有包实际不可执行"。
6. 扫描时宿主 **SHOULD** 顺带比对 manifest 内声明的 `sha256` 与入口文件实际摘要；不一致时不阻断，但作为管理员可见的告警展示（与 §10.3 中"manifest 不是信任根"的定位一致：该比对只用于早期发现腐坏/错放，不构成信任判断）。

---

## 3. Manifest（`plugin.json`）

字段表：

| 字段 | 类型 | 必填 | 语义与校验规则 |
|---|---|---|---|
| `manifest_version` | int | 是 | manifest 格式版本，v1 固定为 `1`。演进规则见 §0。 |
| `id` | string | 是 | 插件 id，必须与所在目录名 `<plugin-id>` 一致。 |
| `kind` | string | 是 | `bbs` 或 `game.cn`；必须与所在类别目录一致（`plus/bbs/` ↔ `bbs`，`plus/games/` ↔ `game.cn`）。 |
| `name` | string | 是 | 展示名，用于管理端列表。 |
| `version` | string | 是 | 语义化版本，必须与所在目录名 `<semver-version>` 一致。 |
| `plugin_api` | int | 是 | 契约版本，v2 为 `2`。 |
| `entry` | object | 是 | `os/arch` → 入口文件名映射，至少包含 `linux/amd64`。文件名必须是相对本目录的单个文件名，不允许路径分隔符。 |
| `sha256` | object | 是 | `os/arch` → 入口文件的 SHA-256（64 位小写 hex）。用途见 §10.3。 |
| `credential_schema` | string | 是 | 插件要求的凭据模式标识，命名规则见 §9.1。 |
| `credential_requires` | string[] | 是 | 执行所需凭据能力列表，v2 合法值见 §9.2。 |
| `credential_optional` | string[] | 否 | 可选凭据能力，缺省时插件应能降级执行。 |
| `reauth.compatible_from` | string[] | 是 | 可无缝切换（对用户无感）的来源 credential_schema 列表；空数组表示除相同 schema 外都不兼容。 |
| `reauth.auto_migrate` | object[] | 否 | 可自动迁移声明，元素为 `{"from": "<schema>", "reason": "<说明>"}`；宿主据此把迁移归入"自动迁移"而非"重新授权"，见 §9.3。 |
| `network_hosts` | string[] | 是 | `http_json` 允许访问的目标主机名白名单（不含端口、不含 scheme），见 §7.3。空数组表示完全不允许网络访问。 |
| `capabilities` | string[] | 是 | 插件申请的 capability 列表。v2 合法值只有 `http_json`；`direct_network` 为保留名，见 §13。 |
| `timeouts.run_seconds` | int | 否 | 单次执行自报时限，缺省 300；宿主按 §4.4 封顶。 |
| `description` | string | 否 | 管理端展示用说明。 |
| `tasks` | object | 否 | 任务配置元数据；供 Web 按插件声明渲染账号任务开关。加法字段，不改变 `plugin_api`，见 §3.1。 |


### 3.1 `tasks` 任务配置元数据

`tasks` 是可选加法字段，用于描述该插件消费的账号级 `task_config` 子树。宿主/前端 **MUST** 把未知字段忽略；存在 `tasks` 时按本节校验，不存在时宿主使用对应 builtin 模块的内置元数据回退。该元数据只驱动配置 UI 与配置迁移展示，不替代插件执行时对 `task_config` 的防御性解析。

结构：

```json
{
  "tasks": {
    "groups": [
      {
        "key": "games.cn",
        "name": "国服游戏签到",
        "path": ["games", "cn"],
        "type": "bool_children",
        "enable_key": "enable",
        "default_enabled": true,
        "item_field": "checkin",
        "items": [
          {"key": "genshin", "name": "原神（国服）", "default": true}
        ]
      }
    ]
  }
}
```

字段语义与校验：

- `groups[]` 非空；`key` 是稳定机器标识（如 `mihoyobbs`、`games.cn`），同一 manifest 内不得重复；`name` 是用户可见展示名；`path` 是该组在账号 `task_config_json` 中的嵌套路径。
- `type=bool_children`：组内每个 item 是独立布尔开关，写入 `path/<item.key>/<item_field>`；必须声明非空 `item_field`（当前实现使用 `checkin`）。
- `type=key_list`：组内 item 组成一个值列表，写入 `path/<list_key>`；必须声明非空 `list_key`（当前社区板块使用 `checkin_list`）。item `key` 使用字符串表示稳定 ID；前端可把它转换为数字以保持既有存储格式。
- `enable_key` 是组级开关字段，通常为 `enable`；`default_enabled` 与 item `default` 只用于新账号/缺失配置回显默认，不得覆盖账号已保存值。
- group `key`、item `key`、item `name` 不得为空；同一 group 内 item `key` 不得重复。
- 该结构只支持当前所需的两层“组 + 子项”层级。更深层的任务树、非布尔参数或每插件自定义表单属于后续契约加法/版本演进，不得用未知字段私自扩展后依赖宿主理解。

配置兼容要求：

1. 前端保存时必须保留未被当前生效插件元数据描述的既有 `task_config` 键值，不得因 UI 未渲染而静默丢弃。
2. 对已保存账号，已存在的布尔/列表值优先于 manifest default；缺失项才使用 default 回显。
3. 新增任务项只需要新版本插件包同时更新 `tasks` 元数据与执行逻辑/profile；宿主不需要为该 item 增加硬编码分支。

交叉校验规则（任一不满足则 manifest 无效）：

1. `credential_requires` 与 `credential_optional` 必须互斥（无交集）。
2. `capabilities` 含 `http_json` 时，`network_hosts` 必须非空。
3. `network_hosts` 各项不得含端口、scheme、路径、通配符，必须是合法主机名。
4. `entry` 的每个 `os/arch` 键必须在 `sha256` 中有对应项，反之亦然。
5. `credential_requires`/`credential_optional` 各项必须是 §9.2 定义的合法能力名。

未知字段 **MUST** 被宿主忽略（为后续加法演进预留）。

示例（hash 为占位符，实际为 64 位小写 hex）：

```json
{
  "manifest_version": 1,
  "id": "bbs-mainline",
  "kind": "bbs",
  "name": "米游社社区签到（主线实现）",
  "version": "1.0.0",
  "plugin_api": 2,
  "entry": {
    "linux/amd64": "plugin-linux-amd64",
    "windows/amd64": "plugin-windows-amd64.exe"
  },
  "sha256": {
    "linux/amd64": "<linux-amd64-binary-sha256>",
    "windows/amd64": "<windows-amd64-binary-sha256>"
  },
  "credential_schema": "mhy.appbbs.v2",
  "credential_requires": ["cn_cookie", "device"],
  "credential_optional": ["stoken", "mid", "device_fp"],
  "reauth": {
    "compatible_from": ["mhy.appbbs.v2"]
  },
  "network_hosts": [
    "bbs-api.miyoushe.com",
    "api-takumi.mihoyo.com"
  ],
  "capabilities": ["http_json"],
  "timeouts": {"run_seconds": 300},
  "description": "对齐上游主线版本的社区签到实现"
}
```

---

## 4. 进程执行模型

### 4.1 调用粒度

- 一次插件进程调用 = 一个 job = 一个账号 × 一个模块类型。
- v2 中宿主对每个启用的模块类型每次运行最多调用一次插件（`job.scope` 固定为 `"all"`）；`scope` 字段为后续更细粒度调用预留，插件 **MUST** 接受并自行解释。
- 宿主在一次账号运行内按既有语义串行执行各模块；插件调用严格发生在宿主串行 runner 内，宿主 **MUST NOT** 并发执行多个签到插件进程。

### 4.2 启动与环境

宿主启动插件进程时：

1. **MUST NOT** 继承宿主进程环境变量；**MUST** 使用显式最小环境集合。v2 明确允许且必须传递的非秘密运行资源配置只有 `MHY_PLUGIN_MAX_MESSAGE_BYTES`、`MHY_PLUGIN_STDOUT_BYTES`、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`、`MHY_PLUGIN_MAX_LOG_BYTES`、`MHY_PLUGIN_RUN_SECONDS_CAP`；任何秘密值或敏感配置——加密密钥、SMTP 密码、数据库路径、日志访问 token、`.env` 其他内容等——**MUST NOT** 出现在插件环境中。
2. 工作目录 **SHOULD** 设置为宿主创建的每 job 独立空目录；插件不需要也不应依赖读写自身包目录（`profile` 由宿主传入，见 §6.1）。
3. 宿主 **MUST** 关闭插件进程不需要的文件描述符，仅保留 stdin/stdout/stderr。
4. stderr 由宿主捕获，截断（≤ 8 KiB）后仅用于管理员诊断，**MUST NOT** 直接进入用户通知；落库前按宿主脱敏名单（见 §11）处理。

### 4.3 退出语义

| 情形 | 宿主处理 |
|---|---|
| 退出码 0 且收到合法 `result` 消息 | 正常完成，按 §8 映射结果。 |
| 退出码非 0，或退出前未收到 `result`，或 `result` 校验失败 | 本次 job 记为 `failed` + `error_type=plugin_runtime`，不映射为凭据/验证码类错误，不进入对凭据状态的任何推断。 |
| 超时未退出 | 宿主强制终止进程（先 SIGTERM/等价物，宽限后 SIGKILL/等价物），按上一条处理。 |

`plugin_runtime` 的宿主侧完整语义（重试、通知、指引）见附录 C 映射表；它 **MUST NOT** 触发凭据失效或重新授权语义。

### 4.4 超时与资源限制

宿主按以下规则计算**生效值**，并在 `run.limits` 中告知插件（见 §6.1）：

- 单次执行截止时刻：`deadline = 启动时刻 + min(manifest.timeouts.run_seconds, 宿主配置上限)`；宿主配置上限缺省 600 秒，硬上限 900 秒。`run.limits.deadline_unix` 即该生效截止时刻的 Unix 时间戳；单次 `http_json` 的剩余可用时间也由它约束（两者冲突时取更早者）。
- `http_json` 调用次数上限：`min(200, 宿主配置值)`，宿主配置只允许下调；生效值经 `run.limits.max_capability_calls` 告知。超出后宿主对后续请求返回 `error.kind=limit`。
- 传输资源上限是宿主部署配置，不是写死的协议版本常量：`MHY_PLUGIN_MAX_MESSAGE_BYTES`（单条 NDJSON，缺省 4 MiB）、`MHY_PLUGIN_STDOUT_BYTES`（插件 stdout 总量，缺省 4 MiB）、`MHY_PLUGIN_HTTP_RESPONSE_BYTES`（单个上游响应体边界，缺省 1 MiB）、`MHY_PLUGIN_MAX_CAPABILITY_CALLS`（缺省/硬上限 200，只能下调）、`MHY_PLUGIN_MAX_LOG_BYTES`（缺省 64 KiB）、`MHY_PLUGIN_RUN_SECONDS_CAP`（缺省 600 秒，硬上限 900 秒）。宿主启动时必须校验这些值为正整数、`max_capability_calls <= 200`、`run_seconds_cap <= 900`，且 `max_message_bytes >= 2 * max_http_response_bytes + 256 KiB`；该校验为外层 JSON 字符串转义、响应头与信封开销预留空间。配置无效时宿主必须拒绝启动，而不是静默降级。
- 在通过校验的配置范围内，`http_json` 上游响应体 **MUST** 完整穿过宿主/插件传输层；宿主 **MUST NOT** 为了适配内部 NDJSON 帧而截断响应体。只有上游响应本身超过显式配置的 `max_http_response_bytes` 时，宿主才允许在该边界截断并标记 `truncated: true`。若因异常内容或实现错误导致响应仍无法编码进生效帧，宿主必须向插件返回 `error.kind=limit` 并记录管理员诊断，不得将其归类为插件协议违例或插件崩溃。
- `result.tasks` 数组长度 ≤ 64；`result` 消息整体仍受单条消息上限约束。
- 宿主实现 **SHOULD** 限制插件进程可用内存/CPU（如 systemd 或 OS 级手段），但这属于部署加固而非契约强制。

---

## 5. 传输与消息帧

1. 宿主与插件通过插件进程的 stdin/stdout 通信，使用 **NDJSON**：每条消息是一行完整 JSON 对象，UTF-8 编码，以 `\n` 结尾。
2. 所有消息含字符串字段 `type`；`capability_request`/`capability_response` 另含整数字段 `id` 用于关联。
3. 交互顺序：

```text
host  → plugin : run                    （stdin 第一条，也是宿主主动发送的唯一非响应消息）
loop:
  plugin → host : log                   （任意时刻，可选）
  plugin → host : capability_request
  host  → plugin : capability_response  （与 request 的 id 相同）
plugin → host : result                  （stdout 最后一条）
plugin exits
```

4. v2 为同步请求-响应模式：插件在收到前一 `capability_response` 前 **MUST NOT** 发出下一个 `capability_request`（即最多一个未决请求）；`log` 不受此限。
5. 宿主在发完 `run` 后 **MUST** 持续读取 stdout 并及时响应，避免管道死锁；收到 `result` 后 **SHOULD** 关闭 stdin 并等待进程退出（宽限建议 5 秒，之后按超时处理）。实现上，宿主 **MUST** 保证写 stdin 与读 stdout 并发进行（如独立 goroutine），不得因同步写入大消息而暂停读取——否则在插件未及时消费 stdin 时可能双向阻塞。
6. 以下情形一律按协议违例处理：宿主终止该 job 并记 `plugin_runtime`——
   - 收到无法解析的 stdout 行或未知 `type`；
   - `capability_request` 出现在 `run` 写入之前或 `result` 之后；
   - 请求 `id` 重复或非递增；
   - 同一时刻出现第二个未决 `capability_request`。
7. 插件收到 stdin EOF 或无法解析的消息时 **SHOULD** 尽快以 `result`（failed）退出。

---

## 6. 消息类型

### 6.1 `run`（host → plugin）

每次调用的第一条也是唯一一条宿主主动消息。

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `type` | string | 是 | 固定 `"run"`。 |
| `plugin_api` | int | 是 | 本次执行使用的契约版本。 |
| `job` | object | 是 | `{"kind": "bbs"\|"game.cn", "scope": "all"}`。 |
| `account` | object | 是 | 账号非秘密元数据：`id`(int)、`display_name`、`uid`、`stuid`、`mid`（字符串，可为空）。 |
| `secret_refs` | string[] | 是 | 本 job 可用于 `http_json` 的凭据引用名列表，见 §7.2。**只列名字，不含任何秘密值。** |
| `device` | object | 是 | 设备 profile：`id`、`name`、`model`、`fp`（字符串，可缺省/为空）。设备 ID 按敏感非秘密信息处理，插件 **MUST NOT** 将其写入日志。 |
| `task_config` | object | 是 | **以模块根键为起点的配置子树**：`bbs` job 传账号 `task_config_json` 中 `mihoyobbs` 键的值；`game.cn` job 传 `games.cn` 键的值。缺省时为兼容默认值形状的对象。插件看不到其他模块的键。 |
| `profile` | object\|null | 是 | 插件包内 `profile.json` 的内容；无此文件时为 `null`。结构由插件自定义，契约不约束。 |
| `limits` | object | 是 | 生效限额，由宿主按 §4.4 计算：`deadline_unix`（int，生效截止时刻）、`max_capability_calls`（int，生效调用上限）、`max_log_bytes`（int）、`max_message_bytes`（int）、`max_stdout_bytes`（int）、`max_http_response_bytes`（int）。 |
| `meta` | object | 是 | `run_id`(int)、`trigger`（`schedule`/`retry`/`manual`/`captcha_recovery`）、`host`（`{"version": "...", "api": 1}`）、`plugin`（`{"id","version","sha256"}`）。 |
| `interaction` | object\|null | 否 | 人机协作恢复指令，仅 `trigger=captcha_recovery` 的恢复执行出现；普通签到执行 **MUST** 省略。字段与语义见 §6.6。 |

补充约定：

- **秘密值（Cookie、SToken 等）任何时候都不得出现在 `run` 消息中。** 插件需要通过秘密发请求时，使用 §7 的引用机制。
- 延期模块（国际服/云游戏/网页活动等）的"已保存但当前版本不支持执行"提示由宿主基于完整配置自行计算并合并进最终结果，插件不感知这些键，也 **MUST NOT** 自行生成该提示。

### 6.2 `capability_request`（plugin → host）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `type` | string | 是 | 固定 `"capability_request"`。 |
| `id` | int | 是 | 插件侧递增请求 id，从 1 开始，严格递增不重复。 |
| `capability` | string | 是 | v2 仅 `"http_json"`。 |
| `params` | object | 是 | capability 特定参数，见 §7.1。 |

### 6.3 `capability_response`（host → plugin）

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `type` | string | 是 | 固定 `"capability_response"`。 |
| `id` | int | 是 | 与对应 request 相同。 |
| `ok` | bool | 是 | 请求是否成功执行（含上游返回错误码的 HTTP 响应仍算执行成功，`ok=true`）。 |
| `result` | object | 条件 | `ok=true` 时必填，见 §7.4。 |
| `error` | object | 条件 | `ok=false` 时必填：`{"kind": "...", "message": "..."}`，kind 枚举见附录 B。 |

### 6.4 `log`（plugin → host）

```json
{"type": "log", "level": "info", "message": "米游社：签到成功"}
```

- `level`：`debug`/`info`/`warn`/`error`。
- `message` 单行，宿主累计超过 `max_log_bytes` 后丢弃后续日志。
- 日志面向操作者诊断，**MUST NOT** 包含秘密值、完整 Cookie、设备 ID 或完整响应体；宿主仍按脱敏名单做二次脱敏（见 §11，纵深防御）。
- 流式日志用于诊断；面向用户的结构化结果仍必须通过 `result.tasks` 表达，**MUST NOT** 仅靠日志传递结果语义。

### 6.5 `result`（plugin → host）

每次调用 stdout 的最后一条消息。

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `type` | string | 是 | 固定 `"result"`。 |
| `status` | string | 是 | 枚举：`success`/`partial`/`failed`/`captcha`/`credential_expired`/`reauth_required`，语义见 §8。**不接受 `skipped`。** |
| `tasks` | object[] | 是 | 结构化任务结果数组，长度 ≤ 64。元素字段见下表。 |
| `logs` | string[] | 否 | 非流式补充日志（与流式 `log` 消息并存时宿主按序合并）。 |
| `device_updates` | object\|null | 否 | 申请写回账号 `device_json` 的非秘密键值（如新生成的 `fp`），见 §8.3。 |
| `interaction` | object\|null | 否 | 人机协作挑战材料，仅恢复执行 phase=1 探测到验证码时交回；字段与语义见 §6.6。出现本字段时 `status` **MUST** 为 `captcha`。 |
| `write_evidence` | string | 否 | 写入归因证据分级：`write_accepted`（写请求被接受但 readback 未确认）\|`write_confirmed`（readback 确认写入生效）。仅在恢复执行成功时有意义；普通签到执行 **SHOULD** 省略。 |

`tasks[]` 元素字段：

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `key` | string | 是 | 任务键。已迁移任务 **SHOULD** 沿用宿主既有键（如 `mihoyobbs`、`games.cn.genshin`）以保证指引与展示一致；新增任务 **MAY** 使用新键，宿主按既有 key_prefixes 前缀规则兜底匹配，未知键回落通用指引——这是 Phase 4"新增游戏免发版"的前置兼容条款。 |
| `name` | string | 是 | 展示名。 |
| `status` | string | 是 | 枚举：`success`/`partial`/`failed`/`captcha`/`credential_expired`/`reauth_required`/`skipped`。`skipped` 语义见 §8.1。 |
| `reason` | string | 否 | 面向用户的一句话原因，≤ 200 字符；**MUST NOT** 包含响应体原文、秘密值或设备标识。 |
| `reason_code` | string | 否 | 机器可读分类码，字符集小写字母/数字/`_`/`.`/`:`，≤ 64 字符；推荐形如 `net_failure`、`timeout`、`api_error`、`retcode:<数值>`。宿主异常指引优先按 `key + reason_code` 匹配，`reason` 自由文本仅用于展示与兜底匹配——插件改写文案不会导致指引静默退化。指引覆盖以宿主发布的推荐词表为准；词表外的自定义 code 按通用指引兜底——该机制保证的是**文案漂移不退化**，不承诺新增异常类型免宿主更新即获得专门指引。 |

### 6.6 人机协作交互字段（`interaction`，CR-0003 加法演进）

本字段族支撑 BBS 社区签到硬 `1034` 的两阶段人机协作恢复：宿主把"重试签到、创建挑战、提交验证结果"的协议动作委托给模块实现（插件或 builtin），真人验证本身始终在用户浏览器内由官方 Geetest JS 完成，**不经过插件**。

**`run.interaction`（host → plugin）**：仅恢复执行出现。

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `kind` | string | 是 | 固定 `"geetest_recovery"`。实现收到其他 kind **MUST** 以 `failed` + `reason_code=interaction_unsupported` 拒绝，不得猜测执行。 |
| `phase` | int | 是 | `1` = 重试签到并在 1034 时创建挑战；`2` = 提交验证结果并重试签到。 |
| `challenge` | object | 条件 | phase=2 必填：宿主原样回传 phase=1 交回的挑战材料（含 `version` 键），实现 **MUST** 用其中的 `challenge` 做用户提交一致性校验。 |
| `resolution` | object | 条件 | phase=2 必填：用户浏览器提交的验证结果。v3 键为 `geetest_challenge`/`geetest_validate`/`geetest_seccode`；v4 键为 `lot_number`/`captcha_output`/`pass_token`/`gen_time`。 |

**`result.interaction`（plugin → host）**：仅 phase=1 探测到验证码时交回。

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `kind` | string | 是 | 固定 `"geetest"`。 |
| `version` | string | 是 | `"v3"` \| `"v4"`，按 `createVerification` 响应实际形态判定，**MUST NOT** 假设。 |
| `challenge` | object | 是 | 挑战材料原始键值。v3：`gt`/`challenge`/`new_captcha`（`"1"`/`"0"` 字符串）；v4：`captcha_id`/`risk_type`/`user_info`（如适用）。 |

**校验与纪律（宿主强制，实现 MUST 遵守）**：

1. `result.interaction` 出现时 `status` 必须为 `captcha`；`challenge` 非空、序列化后 ≤ 8 KiB、键名只含小写字母/数字/下划线、值必须为字符串——违反任一者宿主按契约违例丢弃本次执行结果。
2. 两阶段时序：phase=1 **MUST** 先重试签到写请求，仅在硬 `1034` 响应时创建挑战；签到直接成功（无 1034）**MUST NOT** 创建挑战。
3. phase=2 **MUST** 校验 `resolution.geetest_challenge` 与回传挑战的 `challenge` 一致后才可调用 `verifyVerification`；不一致时以 `captcha` + `reason_code=challenge_mismatch` 返回，且 **MUST NOT** 产生网络请求。
4. 挑战与 validate 均为一次性：实现 **MUST NOT** 缓存、复用或重放任何 `challenge`/`validate`/`seccode`/v4 四元组。
5. 验证材料按秘密级脱敏处理：`validate`/`seccode`/`captcha_output`/`pass_token` **MUST NOT** 出现在 `tasks[].reason`、`logs` 或任何持久化字段中（宿主另按脱敏名单二次过滤，纵深防御）。
6. v4 形态在当前版本为保守失败路径：实现无法确认支持时以 `failed` + `reason_code=captcha_v4_unsupported` 终止，引导用户使用官方 App，**MUST NOT** 猜测未验证的线上 v4 链路。
7. `write_evidence` 只允许 `write_accepted`/`write_confirmed`；readback 不可用时回落 `write_accepted` 并在 `reason` 中说明。
8. 终态失败原因码（宿主据此结束恢复状态机）：`credential_expired`、`captcha_v4_unsupported`、`captcha_shape_unknown`、`interaction_unsupported`、`reauth_required`；其余 `captcha` 类原因码（`verify_rejected`、`still_captcha`、`challenge_mismatch` 等）按可重试处理，由宿主回到等待用户态。

---

## 7. Capability：`http_json`

### 7.1 请求参数

```json
{
  "type": "capability_request",
  "id": 3,
  "capability": "http_json",
  "params": {
    "method": "POST",
    "url": "https://bbs-api.miyoushe.com/apihub/app/api/signIn",
    "headers": {
      "Content-Type": "application/json; charset=UTF-8",
      "cookie": "stuid=100000001;stoken={{$secret:stoken}};mid=example-mid;",
      "DS": "1733721600,abcdef,<md5hex>"
    },
    "body": "{\"gids\":5}",
    "timeout_ms": 20000
  }
}
```

| 字段 | 类型 | 必填 | 语义 |
|---|---|---|---|
| `method` | string | 是 | `GET`/`POST`（v2 仅此两种）。 |
| `url` | string | 是 | 绝对 `https://` URL；host 部分必须通过 §7.3 校验。 |
| `headers` | object | 否 | 值为字符串；串内可嵌入秘密引用标记，见 §7.2。 |
| `body` | string | 否 | 请求体；完整 `capability_request` 帧必须小于生效 `max_message_bytes`，因此可用 body 上限取决于 URL/header/envelope 大小，不再是固定 256 KiB。 |
| `timeout_ms` | int | 否 | 单次请求超时，缺省 20000，上限 30000；同时受 `deadline_unix` 约束。 |

### 7.2 secret 引用（串内插值）

- `run.secret_refs` 列出本 job 可用引用名；v2 定义的名字：`cn_cookie`、`stoken`、`os_cookie`。宿主按该账号实际凭据填充情况生成此列表：某名字不在列表中即表示该凭据不存在或不可用于本 job，插件应据此判定降级或 `reauth_required`，而不是在请求失败后才推断。
- header 字符串值中，**`{{$secret:<name>}}`** 是秘密引用标记。宿主在真正发出请求前，把每个标记替换为对应秘密明文：
  - 整值就是一个标记（如 `"Cookie": "{{$secret:cn_cookie}}"`）→ 整值替换，覆盖简单场景；
  - 标记嵌入更长字符串（如 `"cookie": "stuid=100000001;stoken={{$secret:stoken}};mid=example-mid;"`）→ 串内插值，覆盖复合 Cookie 等场景。**组合方式（拼接顺序、静态字段、分隔符）完全由插件/profile 控制；宿主只控制有哪些秘密可用**——协议组合方式漂移时只需更新插件，不需要宿主发版。
- 替换只发生在宿主内存中且只在发请求前进行；秘密值不进入插件进程空间，不出现在任何消息中。宿主记录的调试 transcript 一律保存**替换前**的原文（含 `{{$secret:...}}` 标记形态）。
- 引用未在 `secret_refs` 中出现的名字 → `error.kind=policy`，不产生网络流量。
- 标记语法在 v2 中是保留语法：header 值无法表达字面量 `{{$secret:` 文本（无正当用途）。
- v2 替换范围**仅 HTTP header**；URL query 与 body 内不支持秘密替换（认证/换票类流量不属于本契约，见 §13）。契约演进时如需扩展，作为加法变更处理。
- 标记文法严格：`{{$secret:` + 小写引用名 + `}}` 精确匹配，不接受空白与大小写变体；未闭合或非法名称按 `error.kind=policy` 处理。`url`/`body` 中出现该前缀序列同样按 `policy` 拒绝、**不原样转发**——把标记文本发给上游既无意义，又会在排障时被误判为宿主 bug。
- 插件不得通过字形拼接、分片、多次请求对比响应等方式间接套取或推断秘密值；插件是可信代码，此条为契约纪律而非技术防线。

### 7.3 网络范围校验

宿主对每次 `http_json` 请求按顺序校验：

1. URL 必须为 `https` scheme；**不得包含 userinfo 与 fragment**；host（小写、不含端口）必须严格等于 manifest `network_hosts` 中某一项；不允许子域名通配。
2. 请求头中引用的 secret 名必须在 `run.secret_refs` 内。
3. 方法与大小限制符合 §7.1。

任一失败 → `ok=false`、`error.kind=policy`，不产生网络流量。

重定向策略（ MUST ）：

- 宿主执行 `http_json` 请求时 **MUST NOT** 自动跟随重定向（如 Go 中 `CheckRedirect` 返回 `http.ErrUseLastResponse`）；3xx 响应连同 `location` 头原样作为响应返回给插件。
- 插件若需要跳转，必须用目标 URL 重新发起一次 `capability_request`——该目标会重新经过上述全部白名单校验。由此白名单对每一跳都成立，注入的秘密不会随自动跳转流向未校验主机。

### 7.4 响应结构

```json
{
  "type": "capability_response",
  "id": 3,
  "ok": true,
  "result": {
    "status": 200,
    "headers": {"content-type": ["application/json; charset=utf-8"]},
    "body_text": "{\"retcode\":0,\"message\":\"OK\",\"data\":{}}",
    "truncated": false
  }
}
```

- `headers`：key 小写，值为字符串数组（保留多值）。
- `body_text` 总是存在（只在超过 §4.4 的上游响应边界时截断），是插件解析响应体的唯一权威字段。v2 移除 v1 中冗余的 `body_json`：它重复携带同一份响应、放大帧体积，且不增加任何信息；宿主 **MUST NOT** 发送该字段，插件 **MUST NOT** 依赖它。
- 宿主对响应头中的 `set-cookie` **MUST** 做值替换脱敏（替换为固定占位符）后再传给插件——v2 签到执行不依赖读取响应 cookie，凭据刷新由宿主负责；若未来某流程确需读取，作为契约加法变更评审。

---

## 8. 结果模型

### 8.1 status 枚举与宿主映射

| 插件 status | 宿主 run 映射 | 语义 |
|---|---|---|
| `success` | success | 模块内全部任务完成或本就完成。 |
| `partial` | partial | 部分任务失败/部分完成，无更高严重度状态。 |
| `failed` | failed | 模块整体未能执行（如任务列表都拿不到）。 |
| `captcha` | captcha | 触发人机验证；**不**自动重试；引导用户官方 App 手动验证的既有语义不变。 |
| `credential_expired` | failed + error_type=credential_expired | 凭据失效（-100 等）；不自动重试。 |
| `reauth_required` | failed + error_type=reauth_required | 当前凭据形态不满足本插件要求，需要用户重新授权；不自动重试。 |

`skipped`（仅 `tasks[].status` 合法）：前置条件不满足、未执行（如未绑定游戏角色）。它在严重度归并中视为**中性**——不抬高模块严重度；`result.status` 不接受 `skipped`（若全部任务 skipped，模块级通常为 `success`，语义为"没有需要执行的工作"）。

严重度排序：`credential_expired`/`reauth_required` > `captcha` > `failed` > `partial` > `success`（`skipped` 中性不参与）。宿主在聚合多模块结果时按既有规则归并。

**宿主一致性重算（MUST）**：宿主收到 `result` 后，用 `tasks[]` 的严重度重算下限，与插件自报的 `status` 取较严重者作为模块级结果；两者不一致时在 run summary 中标记 `status_mismatch` 并写审计日志。该机制是对插件 bug 的一致性防线，不改变插件对业务语义的首要表达权。

### 8.2 判定纪律

- 插件 **MUST NOT** 把 captcha 判定为 credential_expired 或 reauth_required；三者用户动作完全不同。
- `reauth_required` 只用于凭据 schema/能力不满足（如必需字段缺失且无法非交互补齐），**MUST NOT** 用于普通 -100 凭据过期。
- 未识别 retcode **SHOULD** 归为 `partial` 并在 reason/reason_code 中保留数值（`retcode:<n>`），便于事后分析；**MUST NOT** 静默当作成功。

### 8.3 `device_updates` 写回

- 仅用于非秘密设备元数据（如 `fp`、设备型号修正）；宿主校验：对象序列化 ≤ 4 KiB、键只允许小写字母/数字/下划线、值为标量。
- 宿主对值做秘密形状检查，命中高置信度秘密形状（cookie/token 赋值形状等）时拒绝整个写回并记录审计。
- 写回采用浅合并进账号 `device_json`，与凭据加密存储链路无关。

---

## 9. 凭据 schema 与重新授权兼容声明

### 9.1 credential_schema 命名

形如 `mhy.<channel>.v<N>`。当前已定义：

| schema | 含义 |
|---|---|
| `mhy.appbbs.v2` | App-BBS 扫码通道产出的凭据集合：国服 Cookie（含 v2 字段别名）+ 可选 SToken/MID + 设备 profile。 |

新 schema 的出现意味着凭据模型变化，属于需要评审的框架性变更。

### 9.2 凭据能力名与满足条件

v2 合法能力名及"该能力在账号上已满足"的判定条件：

| 能力名 | 类型 | 满足条件 |
|---|---|---|
| `cn_cookie` | 秘密（secret ref） | 对应密文字段解密后非空。 |
| `stoken` | 秘密（secret ref） | 对应密文字段解密后非空。 |
| `os_cookie` | 秘密（secret ref） | 对应密文字段解密后非空。 |
| `mid` | 非秘密元数据 | 账号 `mid` 为非空字符串。 |
| `device` | 敏感非秘密元数据 | `device_json` 可解析为 JSON 对象（`id` **允许为空**——存量账号默认即如此，不得仅因 id 为空判定不满足）。 |
| `device_fp` | 敏感非秘密元数据 | `device.fp` 为非空字符串。 |

### 9.3 切换兼容性预检算法

管理员在后台选择新插件版本时，宿主对每个受影响账号执行：

```text
if 账号.credential_schema == 插件.credential_schema:
    → seamless（无感）
elif 账号.credential_schema ∈ 插件.reauth.compatible_from:
    → seamless（无感）
elif 账号.credential_schema ∈ 插件.reauth.auto_migrate[].from 且宿主支持对应迁移:
    → auto_migrate（首次执行时非交互补齐，仍无感）
else:
    → reauth_required（需要用户重新扫码授权）
```

同时按 §9.2 的满足条件校验 `credential_requires` 各项；任何必需项缺失且不可迁移 → `reauth_required`。

宿主在切换确认页展示三档账号计数与清单，并在确认后：

1. seamless/auto_migrate：不写账户标记，正常执行；
2. reauth_required：在账号上落 `reauth_required` 标记（账号表非秘密列），并通过既有通知通道提醒用户重新授权；执行前预检命中该标记时直接以 `reauth_required` 结束该模块，不产生签到请求。

`reauth_required` 标记的**清除路径**（任一满足即清除）：

1. 用户重新授权成功，且新凭据满足当前生效插件的 `credential_requires`；
2. 管理员手动清除（写审计日志）；
3. 切换插件版本/撤销账号覆盖后重新预检，该账号不再属于 reauth_required 集合。

通知语义（产品决策已定）：reauth 提醒**复用凭据失效族的通知机制**——通知事件类型映射为 `credential_expired`，受账号既有 `notify_on_credential_expired` 开关门控，沿用既有通知队列与时间窗口，不新增独立开关、不绕过既有窗口。

---

## 10. 发现、选择与信任模型

### 10.1 扫描

宿主在启动时、管理员手动触发"重新扫描"时扫描 `plus/`（扫描细则见 §2 第 5/6 条）；执行 job 前 **MUST** 重新校验所选插件包仍存在且未变（见 §10.3）。

### 10.2 选择

- 选择是管理员显式操作；宿主至少支持按 `kind` 的全局选择（各选一个 `(plugin_id, version)`），并 **SHOULD** 支持按账号覆盖（canary；本项目自 Phase 3 起作为必须实现的产品需求）；覆盖/全局/builtin 的解析顺序属宿主实现细节，见 [PLUGIN_PLAN](PLUGIN_PLAN.md)。新放入 `plus/` 的插件包 **MUST NOT** 自动生效。
- 宿主在数据库中持久化每次选择：scope（全局/账号）、kind、plugin_id、version、artifact SHA-256、操作人、时间；并写审计日志。
- 内置 builtin 实现始终作为一个可选项存在，用于回退。

### 10.3 信任链

威胁模型与控制的对应关系必须被正确理解：

1. manifest 内的 `sha256` **不是信任根**：能改写插件目录的攻击者也能改写 manifest。它的用途是管理员/CI 在分发时对照校验，以及扫描期的腐坏告警（§2 第 6 条）。
2. 真正的运行时控制是：**选择时宿主把 artifact 实际 SHA-256 持久化进数据库；每次执行前重新计算并比对**；不一致则 fail closed（job 记 `plugin_runtime` 失败并告警管理员），不静默回退、不执行。
3. 所选插件包整体缺失/损坏/版本不存在时，宿主对该模块同样 fail closed：相关 job 记 `plugin_runtime` 失败并告警管理员；**任何情况下都不自动回退到 builtin 或其他版本**——执行哪个实现必须始终是管理员的显式决定（失效时的运营行为细节见 PLUGIN_PLAN）。
4. 因此插件分发渠道（CI 构建产物 + 管理员受信拷贝）是本模型的安全前提；插件是高权限可信代码，宿主不提供针对恶意插件的沙箱（见 §11）。

reference 插件的具体 tag/release、host-only 与 full bundle 分层属于项目发布治理，权威为 [RELEASE](RELEASE.md) 与 D-0026；这些发布规则不改变本节运行时信任链。

### 10.4 执行记录

宿主在每次 run 的 summary 中记录各模块实际使用的 `plugin.id/version/sha256`（builtin 时记 `builtin`），保证事后可审计"哪个实现签了哪个账号"。

---

## 11. 安全要求汇总

宿主 MUST：

1. 不继承宿主环境变量启动插件，使用显式最小环境集合；
2. 秘密明文只在宿主进程内存中出现，秘密注入仅发生在 `http_json` 发出请求前的宿主侧；
3. 执行前校验 artifact SHA-256 与选择时持久化值一致；
4. 对插件输出做二次脱敏——覆盖范围包括 `tasks[].key/name/reason`、`logs[]`、流式 `log` 与 stderr 摘录——再落库或外发。`device_updates` **不属于**脱敏改写对象：它是账号状态写回而非输出产物，按 §8.3 校验、命中秘密形状即整个拒绝——改写后写入会不可逆污染 `device_json`，比拒绝更糟；
5. 校验 `network_hosts`、secret 引用、方法与大小限制，不自动跟随重定向；
6. 串行执行插件，实施超时与输出限制；
7. `set-cookie` 响应头脱敏后再传给插件。

脱敏名单的分层（MUST）：

- **一切落库/外发产物**：秘密名单（Cookie/SToken/Token/密钥等）；
- **用户面向产物**（运行记录可见部分、邮件、用户侧页面）：秘密名单 **+ 设备标识（`device.id`、`device.fp`）**；
- **管理员专属诊断产物**（调试 transcript、stderr 摘录）：至少应用秘密名单；设备标识按设计保留，这正是此类产物仅管理员可见的原因之一。

应用方式（MUST）：脱敏在**写入各产物时**按其受众名单分别应用，不对插件原始输出做一次性改写——同一份插件文本（如 `logs[]`）同时流向用户面向产物与管理员诊断产物时，两个产物中的形态可以不同。异常分类（guidance 匹配）在**运行时/写入路径**必须使用未改写的 `key`/`reason`/`reason_code`；**读取路径**（Web 指引渲染、调度器重试/调度通知等从已落库产物重新分类的场景）只能基于存储文本，属既定例外——该例外是有界的：合法分类输入本身不含秘密/设备标识形状，脱敏只在插件违规输出时才会改变文本，而那种情况下分类退化是可接受代价（复审 G2 的处置方式：限定条文作用范围，而非收缩脱敏覆盖）。

宿主 SHOULD：

1. 以独立空目录作为插件工作目录；
2. 对插件 stderr 单独截断保留，仅管理员可见。

宿主/部署 MUST NOT：

1. 提供 Web 上传插件包或远程自动更新插件的能力；
2. 在插件包原地修改后继续使用而不重新选择版本；
3. 把 `plugin_runtime` 错误解释为凭据或验证码语义；
4. 在所选实现失效时自动回退到其他实现。

插件 MUST：

1. 不在日志/结果/stderr 中输出秘密值、设备 ID 或完整凭据形状；
2. 不并发处理多个账号（每个进程只处理当前 job）；
3. 不隐式持久化状态到包目录（job 工作目录除外，且不保证跨 job 保留）。

---

## 12. 测试要求

契约实现（宿主侧与插件侧）的验收至少包括：

1. **宿主契约测试**：使用测试用 mock 插件（testhelper 构建的临时二进制）验证：run 消息形状、capability 请求-响应关联、policy 拒绝（越域/越权 secret/方法/含 userinfo 或 fragment 的 URL）、**不自动跟随重定向且 3xx 原样返回**、**串内插值替换的正确性与替换前 transcript 形态**、**`url`/`body` 中出现 `{{$secret:` 前缀按 `policy` 拒绝且不原样转发**、超时强杀、输出超限、非零退出、缺 result、协议违例（乱序/重复 id/未知 type）、hash 不匹配 fail closed、stderr 不落用户通知、**`device_updates` 命中秘密形状时整个写回被拒绝且不落入 `device_json`**。
2. **插件侧 harness**：`pluginapi` 提供 fake host（脚本化响应序列），插件的单元测试不需要真实网络与真实凭据。
3. **等价性夹具**：同一组 fake 协议响应（成功/已签到/1034/-100/网络错误/未知 retcode/未绑定角色 skipped）下，reference 插件输出与迁移前内置实现的 `tasks/status` 一致。
4. **秘密边界测试**：在 fake 模式下断言宿主与插件间全部消息、调试 transcript 与落库产物不含任何秘密明文、不含 `set-cookie` 明文值；用户面向产物不含设备标识。

---

## 13. v2 明确非目标

以下内容**不属于**本契约 v2，不得由实现悄悄引入：

1. 验证码 solver/打码 provider 集成（属产品延期范围，需单独评审）；`network_hosts` 不得包含打码服务商域名。
2. 扫码、换票、凭据刷新等认证/会话操作的插件化（保留在宿主内）。
3. `direct_network` capability（保留名）：插件直接持秘密自行联网的模式。契约保留该名字以便未来评估，v2 宿主不实现；插件申请时按 `policy` 拒绝。
4. 跨账号/并发执行、插件间通信、宿主主动回调插件之外的反向 RPC。
5. 国际服、云游戏、网页活动模块的插件化（沿用既有延期决策）。

---

## 附录 A：一次完整会话示例（BBS 签到，简化）

```text
→ {"type":"run","plugin_api":2,"job":{"kind":"bbs","scope":"all"},"account":{"id":7,"display_name":"示例","uid":"100000001","stuid":"100000001","mid":"example-mid"},"secret_refs":["cn_cookie","stoken"],"device":{"id":"<device-id>","name":"示例设备","model":"示例型号","fp":""},"task_config":{"enable":true,"checkin":true,"checkin_list":[5]},"profile":{"app_version":"2.117.0","salt_x6":"<salt>"},"limits":{"deadline_unix":1733725200,"max_capability_calls":200,"max_log_bytes":65536,"max_message_bytes":4194304,"max_stdout_bytes":4194304,"max_http_response_bytes":1048576},"meta":{"run_id":42,"trigger":"schedule","host":{"version":"0.4.0","api":2},"plugin":{"id":"bbs-mainline","version":"1.1.0","sha256":"<hex64>"}}}

← {"type":"capability_request","id":1,"capability":"http_json","params":{"method":"GET","url":"https://bbs-api.miyoushe.com/apihub/wapi/getUserMissionsState?point_sn=myb","headers":{"Cookie":"{{$secret:cn_cookie}}","x-rpc-app_version":"2.117.0"},"timeout_ms":20000}}

→ {"type":"capability_response","id":1,"ok":true,"result":{"status":200,"headers":{"content-type":["application/json"]},"body_text":"{\"retcode\":0,\"message\":\"OK\",\"data\":{\"can_get_points\":20}}","truncated":false}}

← {"type":"log","level":"info","message":"米游社：正在签到"}

← {"type":"capability_request","id":2,"capability":"http_json","params":{"method":"POST","url":"https://bbs-api.miyoushe.com/apihub/app/api/signIn","headers":{"cookie":"stuid=100000001;stoken={{$secret:stoken}};mid=example-mid;","DS":"1733721600,abcdef,<md5hex>","Content-Type":"application/json; charset=UTF-8"},"body":"{\"gids\":5}","timeout_ms":20000}}

→ {"type":"capability_response","id":2,"ok":true,"result":{"status":200,"headers":{},"body_text":"{\"retcode\":0,\"message\":\"OK\",\"data\":{}}","truncated":false}}

← {"type":"result","status":"success","tasks":[{"key":"mihoyobbs","name":"米游社社区签到","status":"success","reason":"","reason_code":"ok"}],"logs":["米游社：签到成功"]}

（插件进程以退出码 0 退出）
```

注：示例中 `<device-id>`、`<salt>`、`<md5hex>`、`<hex64>` 均为占位符；`task_config` 为 `mihoyobbs` 子树形态（见 §6.1）；第二条请求演示了复合 Cookie 的串内插值——`stuid`/`mid` 是插件可知的非秘密元数据故直接内联，只有 `stoken` 以标记引用。真实执行中宿主与插件消息内不应出现可识别的秘密值。示例 profile 仅示意结构：BBS reference 插件需自行携带全部签名材料（`salt_app`/`salt_web`/`salt_x6`、`app_id`、`app_version`、板块表等）——帖子任务链路的 DS 使用 `salt_app`、`x-rpc-verify_key` 使用 `app_id`，照抄本例的精简 profile 会在帖子任务上签名错误。

## 附录 B：`error.kind` 枚举（capability_response / plugin_runtime）

| kind | 含义 |
|---|---|
| `policy` | 违反契约策略：越域 URL、越权 secret、非法方法、URL 含 userinfo/fragment、未申请 capability。不产生网络流量。 |
| `network` | DNS/连接/TLS/读写等网络层失败。 |
| `timeout` | 单次请求超时或整体 deadline 到期。 |
| `limit` | 超过调用次数/大小限制。 |
| `internal` | 宿主内部错误。 |

## 附录 C：`error_type` 宿主侧强制映射表

宿主在调度、通知、指引三个维度对各类结果的强制语义。实现侧（`internal/sched`、`internal/notifier`、`internal/guidance`）必须与此表一致；新增 error_type 必须同步修订本表，否则视为契约违例。

| status / error_type | 自动重试 | 通知事件类型 | 指引语义 |
|---|---|---|---|
| `success` | 不适用 | `success`（受 notify_on_success 门控） | 无。 |
| `partial` / `failed`（error_type=failure 或空） | 是（按既有调度政策一轮一次） | `failure` | 按 `key + reason_code` 优先匹配 guidance registry，fallback 到既有通用指引。 |
| `captcha` | **否** | `captcha` | 官方 App 手动验证指引；明确重新扫码通常无效、不要连续重试。 |
| `credential_expired` | **否** | `credential_expired` | 重新扫码授权指引。 |
| `reauth_required` | **否** | `credential_expired`（复用凭据失效族，见 §9.3） | 专属指引："当前签到方案需要重新授权"，引导扫码重新授权。专属措辞的作用范围=Web 指引 + 邮件 action 建议段；邮件标题沿用凭据失效族文案（标题由事件类型决定），不做 reauth 专属标题。 |
| `plugin_runtime` | 是（同 failure 政策） | `failure` | 面向管理员：检查插件包存在性/hash/版本兼容/插件 stderr；**不**向用户输出技术细节。 |
