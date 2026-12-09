"""生成 Go 实现用的兼容性测试向量。

这些输入全部是人造假数据；输出固定写入 testvectors/，用于锁定 Python
参照实现行为和已批准的 Go 语义扩展。重新生成前必须确认 Python 参照基线没有变化。
"""

from __future__ import annotations

import hashlib
import json
from pathlib import Path

from cryptography.fernet import Fernet, MultiFernet

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "testvectors"


def write(name: str, data: dict) -> None:
    OUT.mkdir(exist_ok=True)
    (OUT / name).write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def md5(text: str) -> str:
    return hashlib.md5(text.encode("utf-8")).hexdigest()


def stable_int(*parts: object) -> int:
    payload = "|".join(str(part) for part in parts).encode("utf-8")
    return int.from_bytes(hashlib.sha256(payload).digest()[:8], "big")


def assign_minute_slots(account_ids, *, slot_count, seed, earliest_index=0, occupied_slots=()):
    used = set(occupied_slots)
    ordered = sorted(account_ids, key=lambda account_id: (stable_int(seed, "order", account_id), account_id))
    assignments = {}
    overflow = []
    for account_id in ordered:
        preferred = stable_int(seed, "slot", account_id) % slot_count
        if preferred < earliest_index:
            candidates = list(range(earliest_index, slot_count))
        else:
            candidates = list(range(preferred, slot_count)) + list(range(earliest_index, preferred))
        chosen = next((candidate for candidate in candidates if candidate not in used), None)
        if chosen is None:
            overflow.append(account_id)
        else:
            assignments[account_id] = chosen
            used.add(chosen)
    return assignments, overflow, ordered


def fernet_vectors() -> None:
    key1 = Fernet.generate_key().decode()
    key2 = Fernet.generate_key().decode()
    plain = "ltoken_v2=FAKE_TOKEN;account_mid_v2=fake_mid;"
    first = MultiFernet([Fernet(key1), Fernet(key2)])
    old = MultiFernet([Fernet(key2)])
    token_new = first.encrypt(plain.encode()).decode()
    token_old = old.encrypt(plain.encode()).decode()
    write("fernet.json", {
        "source": "cryptography.fernet MultiFernet, Python reference fork d265ab8",
        "key_ring": [key1, key2],
        "plaintext": plain,
        "new_token_encrypted_with_first_key": token_new,
        "old_token_encrypted_with_second_key": token_old,
        "expect": {
            "new_token_decrypts_with_ring": plain,
            "old_token_decrypts_with_ring": plain,
            "new_token_fails_with_second_key_only": True,
            "format": "base64url(0x80 || uint64be timestamp || 16-byte iv || aes-cbc ciphertext || 32-byte hmac-sha256)",
        },
    })


def pbkdf2_vector() -> None:
    password = "correct horse battery staple"
    salt = bytes.fromhex("00112233445566778899aabbccddeeff")
    digest = hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 210000)
    write("pbkdf2.json", {
        "password": password,
        "salt_hex": salt.hex(),
        "iterations": 210000,
        "algorithm": "pbkdf2_sha256",
        "digest_hex": digest.hex(),
        "encoded": f"pbkdf2_sha256$210000${salt.hex()}${digest.hex()}",
    })


def cookie_vector() -> None:
    order = ["ltoken", "ltuid", "account_id", "cookie_token", "login_ticket", "ltoken_v2", "ltuid_v2", "ltmid_v2", "cookie_token_v2", "account_id_v2", "account_mid_v2"]
    aliases = [["ltoken_v2", "ltoken"], ["ltuid_v2", "ltuid"], ["account_id_v2", "account_id"], ["cookie_token_v2", "cookie_token"]]
    fields = {
        "cookie_token_v2": "ct2", "ltuid_v2": "12345", "ltoken_v2": "lt2",
        "login_ticket": "ticket", "zz_extra": "last", "account_mid_v2": "mid2",
    }
    for v2, v1 in aliases:
        if fields.get(v2):
            fields[v1] = fields[v2]
    ordered = [k for k in order if fields.get(k)] + [k for k in fields if k not in order and fields[k]]
    rendered = ";".join(f"{k}={fields[k]}" for k in ordered) + ";"
    write("cookie.json", {"cookie_order": order, "v2_to_v1_aliases": aliases, "input_fields": fields, "formatted": rendered})


def ds_vectors() -> None:
    salts = {
        "app": "9c7b896d7483e9070b27c55f1959c4d5",
        "web": "4751cb5557bfad5e249e58462c39fb0a",
        "x6": "t0qEgfub6cvueAPgR5m9aQWWVciEer7v",
        "passport": "JwYDpKvLj6MrMqqYU6jTKF17KNO2PXoS",
    }
    timestamp = "1765000000"
    nonce = "abc123"
    body = json.dumps({"dst_token_type": 2, "src_token": {"token": "FAKE_STOKEN", "token_type": 1}, "mid": "FAKE_MID"}, separators=(",", ":"))
    query = "a=1&b=2"
    write("ds.json", {
        "timestamp": timestamp,
        "nonce": nonce,
        "salts": salts,
        "web_or_app": {
            "app": f"{timestamp},{nonce},{md5('salt=' + salts['app'] + '&t=' + timestamp + '&r=' + nonce)}",
            "web": f"{timestamp},{nonce},{md5('salt=' + salts['web'] + '&t=' + timestamp + '&r=' + nonce)}",
        },
        "x6": {"query": query, "body": body, "ds": f"{timestamp},{nonce},{md5('salt=' + salts['x6'] + '&t=' + timestamp + '&r=' + nonce + '&b=' + body + '&q=' + query)}"},
        "passport": {"body": body, "query": "", "ds": f"{timestamp},{nonce},{md5('salt=' + salts['passport'] + '&t=' + timestamp + '&r=' + nonce + '&b=' + body + '&q=')}"},
    })
    write("passport_exchange.json", {
        "target": 2,
        "stoken": "FAKE_STOKEN",
        "mid": "FAKE_MID",
        "json_body_exact": body,
        "ds_header": f"{timestamp},{nonce},{md5('salt=' + salts['passport'] + '&t=' + timestamp + '&r=' + nonce + '&b=' + body + '&q=')}",
        "required_headers": {"x-rpc-app_id": "bll8iq97cem8", "x-rpc-client_type": "2", "x-rpc-app_version": "2.117.0", "x-rpc-game_biz": "bbs_cn", "x-rpc-sys_version": "12", "x-rpc-sdk_version": "2.44.0", "x-rpc-account_version": "2.44.0", "User-Agent": "okhttp/4.9.3"},
    })


def scheduler_vector() -> None:
    ids = [3, 1, 9, 4, 7]
    assignments, overflow, order = assign_minute_slots(ids, slot_count=90, seed="2026-12-07|first", earliest_index=5, occupied_slots=[10])
    write("scheduler.json", {
        "job_date": "2026-12-07", "wave": "first", "seed": "2026-12-07|first", "slot_count": 90,
        "earliest_index": 5, "occupied_slots": [10], "account_ids": ids,
        "pseudo_random_order": order, "assignments": {str(k): v for k, v in assignments.items()}, "overflow": overflow,
        "jitter_seconds": {str(i): 20 + stable_int("2026-12-07", "first", "jitter", i) % 20 for i in ids},
    })



def guidance_registry() -> dict:
    return json.loads((ROOT / "internal" / "guidance" / "registry.json").read_text(encoding="utf-8"))


def guidance_action(issue_key: str) -> str:
    registry = guidance_registry()
    issue = next(item for item in registry["issues"] if item["key"] == issue_key)
    return issue["action"]

def notification_vector() -> None:
    event = {"display_name": "测试账号", "masked_uid": "****1234", "event_type": "credential_expired", "module": "gamecheckin", "message": "[redacted]", "suggested_action": "重新扫码授权"}
    title, action = "自动签到失败：登录状态已失效", guidance_action("credential_expired")
    nl = "\n"
    user_subject = f"签到提醒：{event['display_name']} {title}"
    user_body = f"{event['display_name']} 的自动签到结果如下。" + nl + nl + f"账号：{event['display_name']}（{event['masked_uid']}）" + nl + f"结果：{title}" + nl + nl + f"建议你：{action}" + nl + nl + "如果你已经手动处理，可以忽略本邮件。" + nl + "本邮件不包含 Cookie、SToken、Token、完整请求头或内部错误细节。"
    admin_subject = f"管理员同步提醒：{event['display_name']} {event['event_type']}"
    admin_body = f"{event['display_name']} 的自动签到状态需要关注。" + nl + nl + f"账号：{event['display_name']}（{event['masked_uid']}）" + nl + f"用户可见结果：{title}" + nl + f"事件类型：{event['event_type']}" + nl + f"模块：{event['module']}" + nl + f"内部说明（已脱敏）：{event['message']}" + nl + nl + f"建议操作：{event['suggested_action']}" + nl + nl + "本邮件不包含 Cookie、SToken、Token 或完整请求头。"

    detail_lines = ["米游社社区签到：需要验证码（触发验证码，社区签到未完成）", "原神游戏签到：成功"]
    detail_block = "- " + "\n- ".join(detail_lines)
    detail_event = {"display_name": "测试账号", "masked_uid": "****1234", "event_type": "captcha", "module": "signin", "message": "[redacted]", "suggested_action": "在米游社 App 手动完成验证码后重试", "detail_lines": detail_lines, "detail_focus": "米游社社区签到"}
    detail_title, detail_action = "自动签到未完成：需要完成验证码", guidance_action("captcha_community")
    detail_user_subject = f"签到提醒：{detail_event['display_name']} {detail_title}（米游社社区签到）"
    detail_user_body = f"{detail_event['display_name']} 的自动签到结果如下。" + nl + nl + f"账号：{detail_event['display_name']}（{detail_event['masked_uid']}）" + nl + f"结果：{detail_title}" + nl + "结果明细：" + nl + detail_block + nl + nl + f"建议你：{detail_action}" + nl + nl + "如果你已经手动处理，可以忽略本邮件。" + nl + "本邮件不包含 Cookie、SToken、Token、完整请求头或内部错误细节。"
    detail_admin_subject = f"管理员同步提醒：{detail_event['display_name']} {detail_event['event_type']}（米游社社区签到）"
    detail_admin_body = f"{detail_event['display_name']} 的自动签到状态需要关注。" + nl + nl + f"账号：{detail_event['display_name']}（{detail_event['masked_uid']}）" + nl + f"用户可见结果：{detail_title}" + nl + "用户可见明细：" + nl + detail_block + nl + f"事件类型：{detail_event['event_type']}" + nl + f"模块：{detail_event['module']}" + nl + f"内部说明（已脱敏）：{detail_event['message']}" + nl + nl + f"建议操作：{detail_action}" + nl + nl + "本邮件不包含 Cookie、SToken、Token 或完整请求头。"
    write("notification.json", {
        "event": event,
        "user": {"subject": user_subject, "body": user_body},
        "admin": {"subject": admin_subject, "body": admin_body},
        "detail_event": detail_event,
        "detail_user": {"subject": detail_user_subject, "body": detail_user_body},
        "detail_admin": {"subject": detail_admin_subject, "body": detail_admin_body},
    })


def main() -> None:
    fernet_vectors(); pbkdf2_vector(); cookie_vector(); ds_vectors(); scheduler_vector(); notification_vector()
    print("generated testvectors/*.json")


if __name__ == "__main__":
    main()
