# Python → Go 重写调研报告

> 调研日期：2026-12-06
> 源项目：`stride-ground/MihoyoBBSTools`（社区版 fork，`Womsxd/MihoyoBBSTools` 的下游）
> 状态：调研结论，待用户决策是否按此实施
> 调研动机：服务器存储空间不足，Python 虚拟环境占用磁盘过多；目标形态为 Go 无依赖二进制后端 + 同目录原生 HTML/JS 前端

## 1. 结论摘要

**转化难度中等，没有硬技术障碍。**

- 前端已经是无构建链的原生 HTML/CSS/JS，**零改动直接复用**。
- 所有 Python 依赖在 Go 生态都有成熟的纯 Go 对应方案，二进制静态编译、交叉编译无忧。
- SQLite 数据库文件格式兼容，**现有数据零迁移**。
- 有效移植规模约 5,000 行 Python → 估计 4,000–6,000 行 Go。
- 真正的成本在：米哈游协议的真实环境验证（只能真机真账号测试）、测试套件重写、未来上游同步方式改变。
- 收益：磁盘占用缩至约 1/10、部署变成拷贝一个文件、顺带消除当前架构最大的安全隐患（临时明文 YAML 落盘）。

## 2. 磁盘占用问题量化

源项目服务器侧真实成本（2026-12-05 在 Windows 开发机实测 `.venv`，Linux 服务器量级相同）：

| 项目 | 大小 |
|---|---|
| `.venv` 虚拟环境 | 48 MB（实测） |
| Python 3.11+ 运行时（服务器需另外安装） | ~30–100 MB |
| uv/pip 缓存（uv 缓存的 Python 解释器单个 100+MB） | 100–300 MB |
| 若用 Docker，python slim 镜像+依赖解压后 | ~150–250 MB |

`.venv` 内占用前列：`cryptography` 11MB、`pydantic_core` 6MB、`pygments` 5.5MB（pytest 间接依赖）、`pydantic` 4MB、`pytz` 2MB、`fastapi` 1.9MB。

Go 目标形态：单个静态二进制**估计 15–25MB**（大头是纯 Go SQLite 驱动），加现有前端静态文件（~100KB）与 SQLite 数据库，**总共 ~25MB，服务器不需要安装任何运行时**。

注意：若只想应急缓解磁盘压力，先执行 `uv cache clean` / 清理 pip 缓存的成本几乎为零，可能立刻省下几百 MB（详见第 9 节替代方案）。

## 3. 源项目架构现状

仓库同时包含两层：

1. **legacy 签到 runtime**：上游遗留扁平 Python 模块（`main.py`、`gamecheckin.py`、`mihoyobbs.py`、`cloudgames.py` 等），依赖全局 `config.config` 单例，因此签到执行必须串行。
2. **社区版 Web 服务** `mhy_web/`：FastAPI 应用，提供管理员/用户两层登录、账号管理、Fernet 加密凭据存储、扫码登录、串行执行适配、SMTP 邮件通知、审计日志。Web 执行路径通过子进程 + 短期临时 YAML 调用 legacy runtime。

数据流要点：

- 凭据写入：UI/API 明文输入 → 立即 Fernet 加密 → SQLite 只存 `enc:v1:<fernet-token>` → API 只回显 `has_*` 状态。
- 签到执行：手动触发 → 单 worker 串行 → 解密到内存 → 组装 legacy config → 写短期临时 YAML（明文，数分钟生命周期）→ 子进程执行 → 结构化结果 → 回读被刷新的凭据重新加密 → 删临时目录 → 写运行记录 → 按事件发邮件。

## 4. 转化范围分析

### 4.1 代码规模盘点

| 部分 | 行数 | 说明 |
|---|---|---|
| `mhy_web/` Web 层 | ~3,100 | 26 个 API 端点 |
| legacy 签到 runtime（Web 路径实际使用部分） | ~2,000 | login/mihoyobbs/gamecheckin/cloudgames/hoyo_checkin/web_activity/tools/setting 等 |
| pytest 测试 | ~1,060 | 6 个测试文件 |
| 前端 `mhy_web/static/` | ~1,040 | **原生 HTML/CSS/JS，零改动复用** |

`mhy_web/` 模块明细（行数）：main 600、scheduler 445（**已写好但尚未接入**，自动调度在源项目仍是待决策项）、notifier 423、repository 434、runner 246、legacy_entry 34、schemas 250、db 221、qr_login 135、users 125、security 90、settings 78、auth 52。

legacy runtime 明细：login 328、mihoyobbs 302、gamecheckin 257、config 229、tools 187、setting 161（基本全是常数表）、main 157、hoyo_checkin 139、cloudgames 95、web_activity 93、os_cloudgames 52、loghelper 73、request 48、account 43、error 22、captcha 10（空桩，返回 None，无打码服务依赖）。

### 4.2 不需要移植的部分（范围缩减）

经调用链确认，以下模块在 Web 服务路径中**不被使用或可整体丢弃**：

| 模块 | 行数 | 丢弃理由 |
|---|---|---|
| `push.py` | 568 | 15+ 推送渠道（server酱/Telegram/钉钉/企业微信等）只在 CLI 入口 `task_run()` 调用；Web 路径通知走 `notifier.py` 的 SMTP 邮件。legacy 代码里 `log.push()` 只是消息收集器，与推送渠道无关 |
| `config.py` | 229 | YAML 全局配置 + 版本迁移逻辑是 legacy 兼容层；Go 版配置直接来自数据库账号记录，该层整体消失 |
| `dacapo_main.py` / `ql_main.py` / `main_multi.py` / `server.py` / `docker.py` / `index.py` / `qbot_get_openid.py` / `competition.py` | ~1,500+ | CLI/青龙面板/云函数/Docker 入口，Web 路径不使用 |
| `captcha.py` | 10 | 本来就是空桩 |
| PyYAML 依赖 | — | 临时 YAML 兼容层消失后不再需要 YAML |

**有效移植规模 ≈ 5,000 行 Python。**

### 4.3 API 端点清单（26 个，Go 侧需保持契约不变）

```
GET    /                                    静态页
GET    /admin                               静态页（管理员）
POST   /api/auth/login
POST   /api/auth/logout
GET    /api/auth/session
GET    /api/accounts
POST   /api/accounts/manual
GET    /api/accounts/{id}
PATCH  /api/accounts/{id}
DELETE /api/accounts/{id}
POST   /api/accounts/{id}/validate-credentials
POST   /api/accounts/{id}/run
GET    /api/accounts/{id}/runs
GET    /api/runs/{run_id}
POST   /api/auth/mihoyo/qr
GET    /api/auth/mihoyo/qr/{session_id}/status
GET    /api/auth/mihoyo/qr/{session_id}/image
GET    /api/admin/notification-events
GET    /api/admin/audit-logs
GET    /api/admin/users
POST   /api/admin/users
PATCH  /api/admin/users/{user_id}
GET    /api/settings/notifications
PATCH  /api/settings/notifications
POST   /api/settings/notifications/digest
POST   /api/settings/notifications/test
```

认证机制：session cookie（签名）+ CSRF 写保护头 `X-CSRF-Token`；角色分 admin/user 两层。

## 5. 依赖映射：Go 侧方案

| Python 依赖 | Go 替代 | 风险 |
|---|---|---|
| fastapi / uvicorn | 标准库 `net/http`（Go 1.22+ 路由模式足够） | 低 |
| pydantic | 手写 struct + 校验函数 | 低（繁琐但简单） |
| sqlite3 | `modernc.org/sqlite`（**纯 Go、无 CGO**） | 低 —— 数据库文件格式兼容，现有 `mhy.db` 拷贝即用 |
| cryptography Fernet | 标准库 `crypto/aes` + `crypto/hmac` 实现 Fernet 规范（~120 行） | **中 —— 必须字节级兼容**，需从 Python 侧生成测试向量锁定 |
| itsdangerous session | 标准库 HMAC 签名 cookie | 低（session 瞬态，无需兼容） |
| httpx | 标准库 `net/http` | 低 |
| segno（二维码 PNG） | `skip2/go-qrcode`（纯 Go，很小） | 低 |
| smtplib | `net/smtp` + `crypto/tls`（465 隐含 TLS 用 `tls.Dial`） | 低 |
| pytz | `time` + `time/tzdata`（嵌入时区数据，+450KB） | 低 |
| PBKDF2 密码哈希 | `golang.org/x/crypto/pbkdf2` | 低 —— 哈希串格式兼容，现有用户密码继续可用 |
| python-dotenv / email-validator / crontab | 几十行手写代码 / 不需要 | 低 |

关键决策点：

- **"无依赖二进制"与"使用第三方 Go 模块"不冲突**——Go 模块全部静态编译进二进制，部署产物就是一个文件。
- 真正要避开的是 CGO（破坏交叉编译），因此 SQLite 驱动必须选 `modernc.org/sqlite` 而非 `mattn/go-sqlite3`。
- 预期依赖极少：`modernc.org/sqlite`、`skip2/go-qrcode`、`golang.org/x/crypto`，其余全部标准库。

## 6. 模块难度评估

| 模块 | 难度 | 说明 |
|---|---|---|
| Web API 层（26 端点） | ★★☆☆☆ | 机械翻译，JSON 进 JSON 出 |
| DB / repository 层 | ★☆☆☆☆ | SQL 简单，schema 照搬 |
| Fernet 加密 | ★★★☆☆ | 逻辑小但必须字节兼容；Python 侧生成测试向量即可锁死正确性 |
| 扫码登录 + 换票 | ★★☆☆☆ | HTTP+JSON+MD5 签名，协议已在 Python 侧验证过 |
| **签到 runtime** | ★★★★☆ | **最大工作量与最大风险**。逻辑本身机械（HTTP 调用+重试+随机 sleep+cookie 刷新），但正确性只能对米哈游真实服务器验证——header、DS 签名、cookie 格式任何细微偏差都是 `retcode=-100`，调试成本高（源项目曾实际踩过 BBS 签到稳定 -100 的坑） |
| SMTP 通知 | ★☆☆☆☆ | 直译 |
| 调度器 | ★★☆☆☆ | 源项目已写好 445 行但**尚未接入主程序**；port 与否取决于是否决定启用自动调度 |
| runner 执行器 | ★☆☆☆☆ | **Go 里反而更简单**：签到逻辑进程内执行，不需要子进程+临时 YAML+输出解析；串行队列一个 channel 即可 |

### 移植陷阱备忘

1. **JSON key 序**：Go `encoding/json` 序列化 map 按 key 字典序排列，Python dict 保持插入序。对 DS 签名本身无害（签名覆盖实际发送字节，自洽即可），但所有请求体应使用 struct 而非 map 构造，保证字节内容可预测。
2. **Cookie 格式化顺序**：源项目有固定 `_COOKIE_ORDER` 和 V1/V2 字段别名同步逻辑（`sync_cookie_aliases`），必须忠实移植，这是米游社 App 注入 WebView 的真实行为。
3. **DS 签名变体**：存在三套——web salt（`get_ds`）、x6 salt（`get_ds2`，带 body/query）、passport salt（换票专用）。salt 与米游社版本号相互对应，移植时连同 `setting.py` 常数表整体搬运。
4. **uuid v3**：Go 标准库没有，需手卷（MD5 版，~15 行）。
5. **set-cookie 解析**：扫码确认后从响应头提取 cookie 并合并 tokens 数组的逻辑，注意 `_v2` 后缀命名规则。
6. **随机 sleep 节奏**：签到流程中的 `random.randint(2,8)` 等间隔是风控规避的一部分，不能省略。

## 7. 重写带来的额外收益

1. **消除明文 YAML 落盘**：当前架构最大安全妥协（源项目核心不变量 #3 的痛点）在 Go 版自然消失——配置内存组装，凭据只在内存短时解密，无任何明文落盘环节。
2. **消除串行执行约束**：legacy runtime 因全局 `config.config` 单例被迫串行（不变量 #9）。Go 版自然是显式 per-account context 传参，架构上支持并行（策略上仍可保持串行/错峰）。
3. **部署极致简化**：Windows 开发机 `GOOS=linux GOARCH=amd64 go build` 交叉编译 → scp 二进制 + `static/` + `.env` 上服务器即完成部署。无需 Python/pip/uv/venv/Docker。
4. **内存占用下降**：uvicorn 进程 RSS 通常 60–120MB，Go 约 10–25MB。

## 8. 成本与风险（诚实清单）

1. **上游同步成本（最重要的战略代价）**：上游 `Womsxd/MihoyoBBSTools` 是 Python 项目。转 Go 后上游更新（salt 轮换、版本号、新游戏、API 变动）需手工翻译而非 git merge。缓解因素：fork 已深度分化（Web 层本就是自研）；上游更新频率低；绝大多数更新只是 `setting.py` 常数，Go 里改常数同样 trivial。
2. **真实账号验证不可避免**：扫码登录、签到全流程只能用真实米哈游账号验证。建议过渡期保留 Python 版作为对照实现。
3. **测试重写**：1,060 行 pytest → Go test，机械但占工作量。
4. **一次性工作量**：约 5,000 行代码翻译。代码本身大部分机械，真正耗时的是协议保真和真实环境验证。量级上属"小型重写项目"，不是一个下午能完成，但也绝非大工程。

## 9. 替代方案对比

| 方案 | 磁盘占用 | 一次性成本 | 说明 |
|---|---|---|---|
| **A. Go 重写（本报告主体）** | **~25MB** | 高 | 最彻底解决，附带安全与架构收益 |
| B. PyInstaller/Nuitka 冻结单文件 | ~40–60MB | 很低 | 无需服务器装 Python，但体积压缩不够狠；FastAPI+cryptography 打包偶尔有坑 |
| C. 精简 Python 部署（`uv cache clean`、`pip --no-cache-dir`、multi-stage Docker） | ~100–150MB | 极低 | **应急首选**：uv/pip 缓存往往比 venv 本身还大，先清缓存可能立刻省几百 MB |

结论：如果磁盘压力紧急，先做一次 C 几乎零成本。Go 重写的合理性建立在"长期运维收益 + 安全架构收益 + 磁盘极致压缩"三者之上，而不只是省磁盘。

## 10. 建议实施路径（若决定推进）

总原则：**保持 API 契约与 SQLite schema 完全不变**——前端零改动、数据库拷贝即用、迁移风险最小化。

1. **阶段 0 — 测试向量准备**：用 Python 版生成 Fernet 加解密测试向量（含 key ring 多密钥场景）、PBKDF2 哈希样例、cookie 格式化样例、DS 签名样例，作为 Go 侧的可执行规格。
2. **阶段 1 — 地基**：Go 项目骨架；Fernet 加解密（对测试向量）；SQLite 层（schema 照搬）；静态文件服务。
3. **阶段 2 — Web API**：26 个端点 + session/CSRF + 用户/账号/审计/设置。可对照源项目 `test_web_api.py`（398 行）逐条移植测试。
4. **阶段 3 — 扫码登录**：QR 创建/查询/确认 + V2 换票 + cookie 补全。对照 `test_qr_login.py`。
5. **阶段 4 — 签到 runtime**（最大块）：login/cookie 刷新 → 米游社社区任务 → 国服游戏签到 → 国际服 → 云游戏 → 网页活动。进程内执行 + 串行队列。
6. **阶段 5 — 通知与调度**：SMTP 邮件路由、每日摘要；自动调度器（若决定启用）。
7. **阶段 6 — 并行验证**：Python 版与 Go 版并行跑，API 响应对比；最终用真实账号各跑一次扫码+签到验收。
8. **阶段 7 — 切换部署**：交叉编译 → 拷贝二进制/static/.env/数据库 → 退役 Python 环境。

现有 pytest 套件是现成的可执行规格书，建议测试先行移植以锁住行为差异。

## 11. 开放问题（决策前需明确）

1. 服务器 OS/架构（假定 linux/amd64？影响交叉编译目标）。
2. 是否启用自动调度（影响 scheduler 是否移植）。
3. 国际服/云游戏/网页活动是否都有真实使用（用不到的可延后移植，进一步缩减范围）。
4. 上游同步策略：转 Go 后是继续跟踪上游，还是以当前功能集为冻结基线独立演进。
5. 部署方式：systemd / supervisor / 裸 nohup，是否需要反向代理 HTTPS（现状要求生产环境 HTTPS 反代）。

## 12. 参考事实快照

- Python 依赖清单（pyproject.toml）：httpx、crontab、PyYAML、pytz、fastapi==0.165.0、uvicorn==0.54.0、cryptography、itsdangerous、python-dotenv、email-validator、segno；dev: pytest。
- SQLite schema：`schema_meta`、`web_users`、`accounts`、`run_records`、`notification_settings`、`login_sessions`、`audit_logs`、`notification_events`、`schedule_jobs`。
- 米游社协议关键常数集中在 `setting.py`：三套 DS salt、app_id `bll8iq97cem8`、BBS 版本 2.117.0、passport 版本 2.44.0、各游戏 act_id、国服/国际服 API 端点。
- 扫码登录两个通道：`flow=app`（HYPContainer，UA `HYPContainer/1.3.3.182`，client_type 3）与 `flow=app_bbs`（推荐，UA `okhttp/4.9.3`，client_type 2，含 SToken）。
