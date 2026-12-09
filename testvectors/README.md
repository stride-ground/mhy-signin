# 测试向量

本目录固定阶段 0 的兼容性测试向量。输入均为人造假数据，不包含真实账号凭据或服务器秘密。

## 来源基线

- Python 参照 fork：`stride-ground/MihoyoBBSTools` `master` 短 SHA `d265ab8`
- legacy runtime 参照：上游短 SHA `33a012d` 加 fork 的显式 execution-context 改动
- 生成脚本：`scripts/generate_test_vectors.py`

## 文件映射

| 测试编号 | 文件 | 锁定内容 |
|---|---|---|
| T-0001/T-0002 | `fernet.json` | 单密钥/key ring 解密兼容、第一 key 加密语义 |
| T-0003 | `pbkdf2.json` | `pbkdf2_sha256$210000$salt_hex$digest_hex` |
| T-0004 | `cookie.json` | V2→V1 alias 同步、固定顺序、末尾分号 |
| T-0005 | `ds.json` | app/web/x6/passport DS 签名 |
| T-0006 | `passport_exchange.json` | exchange JSON body 字节、DS header、固定 headers |
| T-0007 | `scheduler.json` | 分钟格伪随机顺序、唯一分配、秒级 jitter |
| T-0008 | `notification.json` | 用户简版/管理员详版文案、任务级结果明细及秘密排除声明 |

其中 `notification.json` 的 `detail_*` 段落锁定 Go 独立演进后的任务级结果明细文案，不是 Python legacy runtime 的兼容输入。

## 使用规则

1. Go 测试应把这些 JSON 当作只读输入，不得在执行中重写。
2. 修改生成脚本、算法或 Python 参照基线时，必须重新审查 diff 并在 commit/PR 中说明为什么向量变化。
3. Fernet key 和 token 是测试材料，不得用于任何真实环境。
4. 后续加入真实协议验证时，真实响应不得入库；只提取可公开的脱敏结构断言。
