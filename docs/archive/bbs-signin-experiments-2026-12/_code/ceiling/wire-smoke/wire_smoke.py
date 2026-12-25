"""插件协议线级 smoke：模拟宿主与插件二进制对话。
喂 run message → 应答 capability_request → 收 result，验证协议合规与行为形状。
"""
import json, subprocess, sys, threading

def build_run(profile_path, device, interaction=None):
    profile = json.load(open(profile_path, encoding='utf-8'))
    msg = {
        "type": "run", "plugin_api": 2,
        "job": {"kind": "bbs", "scope": "all"},
        "account": {"id": 1, "display_name": "wire测试", "uid": "1", "stuid": "100", "mid": "mid"},
        "secret_refs": ["cn_cookie", "stoken"],
        "device": device,
        "task_config": {"enable": True, "checkin": True, "checkin_list": [5], "read": False, "like": False, "share": False},
        "profile": profile,
        "limits": {"deadline_unix": 0, "max_capability_calls": 100, "max_log_bytes": 65536, "max_message_bytes": 1048576, "max_stdout_bytes": 65536, "max_http_response_bytes": 262144},
        "meta": {"run_id": 1, "trigger": "manual", "host": {"version": "wire-smoke", "api": 2}, "plugin": {"id": "x", "version": "0.1.0"}},
    }
    if interaction is not None:
        msg["interaction"] = interaction
    return msg

MISSIONS = json.dumps({"retcode": 0, "message": "OK", "data": {"can_get_points": 10, "already_received_points": 0, "total_points": 100, "states": [
    {"mission_id": 58, "is_get_award": False}, {"mission_id": 59, "is_get_award": True},
    {"mission_id": 60, "is_get_award": True}, {"mission_id": 61, "is_get_award": True}]}})

def make_answerer():
    state = {"signed": False}
    def answer(url):
        if "getFp" in url or "device-fp" in url:
            return {"retcode": 0, "message": "OK", "data": {"code": "200", "device_fp": "abcdef0123456"}}
        if "getUserMissionsState" in url or "/tasks" in url:
            return json.loads(MISSIONS)
        if "querySignInStatus" in url:
            return {"retcode": 0, "data": {"is_signed": state["signed"]}}
        if "signIn" in url:
            state["signed"] = True
            return {"retcode": 0, "message": "OK", "data": {}}
        return {"retcode": 0, "message": "OK", "data": {"list": []}}
    return answer

def smoke(binpath, profile_path, device, label, expect, interaction=None, answerer_override=None):
    run = build_run(profile_path, device, interaction)
    proc = subprocess.Popen([binpath], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    lines, calls, capreqs = [], [], []
    def reader():
        for raw in proc.stdout:
            lines.append(raw)
            try:
                msg = json.loads(raw)
            except Exception:
                continue
            if msg.get("type") == "capability_request":
                calls.append(msg["params"]["url"])
                capreqs.append(msg["params"])
                body = answerer(msg["params"]["url"])
                resp = {"type": "capability_response", "id": msg["id"], "ok": True,
                        "result": {"status": 200, "headers": {}, "body_text": json.dumps(body)}}
                proc.stdin.write((json.dumps(resp) + "\n").encode())
                proc.stdin.flush()
    answerer = answerer_override or make_answerer()
    t = threading.Thread(target=reader, daemon=True)
    t.start()
    proc.stdin.write((json.dumps(run) + "\n").encode())
    proc.stdin.flush()
    try:
        proc.wait(timeout=30)
    except subprocess.TimeoutExpired:
        proc.kill()
        print(f"[{label}] TIMEOUT — 协议卡死"); return False
    result = None
    for raw in lines:
        try:
            msg = json.loads(raw)
            if msg.get("type") == "result":
                result = msg
        except Exception:
            pass
    if result is None:
        err = proc.stderr.read().decode(errors="replace")[:300]
        print(f"[{label}] NO RESULT — stderr: {err}"); return False
    ok = True
    for key, check in expect.items():
        if key == "status" and result.get("status") != check:
            print(f"[{label}] status={result.get('status')} want {check}"); ok = False
        if key == "device_keys":
            missing = [k for k in check if k not in (result.get("device_updates") or {})]
            if missing:
                print(f"[{label}] device_updates missing {missing}"); ok = False
        if key == "no_device" and result.get("device_updates"):
            print(f"[{label}] unexpected device_updates {result['device_updates']}"); ok = False
        if key == "fp_called":
            hit = any("getFp" in u or "device-fp" in u for u in calls)
            if hit != check:
                print(f"[{label}] fp called={hit} want {check}"); ok = False
        if key == "status_query":
            hit = any("querySignInStatus" in u for u in calls)
            if hit != check:
                print(f"[{label}] status query={hit} want {check}"); ok = False
    print(f"[{label}] {'PASS' if ok else 'FAIL'} status={result.get('status')} caps={len(calls)}")
    smoke.last = (result, capreqs)
    return ok

def make_recovery_answerer(phase):
    """phase1：signIn 恒 1034 + createVerification 出 v3 挑战；phase2：verify 出业务 challenge + signIn 写通过。"""
    def answer(url):
        if "getFp" in url or "device-fp" in url:
            return {"retcode": 0, "message": "OK", "data": {"code": "200", "device_fp": "abcdef0123456"}}
        if "createVerification" in url:
            return {"retcode": 0, "message": "OK", "data": {"gt": "wire-gt", "challenge": "wire-challenge", "new_captcha": True}}
        if "verifyVerification" in url:
            return {"retcode": 0, "message": "OK", "data": {"challenge": "wire-business-challenge"}}
        if "querySignInStatus" in url:
            return {"retcode": 0, "data": {"is_signed": phase == 2}}
        if "getUserMissionsState" in url or "/tasks" in url:
            signed = phase == 2
            return {"retcode": 0, "message": "OK", "data": {"can_get_points": 0 if signed else 10, "already_received_points": 20, "total_points": 100,
                    "states": [{"mission_id": 58, "is_get_award": signed}]}}
        if "signIn" in url:
            if phase == 1:
                return {"retcode": 1034, "message": "captcha", "data": {}}
            return {"retcode": 0, "message": "OK", "data": {}}
        return {"retcode": 0, "message": "OK", "data": {"list": []}}
    return answer


def smoke_recovery(binpath, profile_path, device, label):
    """两阶段恢复线级验证：phase1 出挑战材料 → phase2 verify+带 x-rpc-challenge 重试成功。"""
    ok = True
    p1 = smoke(binpath, profile_path, dict(device), label + "-p1", {"status": "captcha"},
               interaction={"kind": "geetest_recovery", "phase": 1},
               answerer_override=make_recovery_answerer(1))
    result, _ = smoke.last
    inter = (result or {}).get("interaction") or {}
    if inter.get("kind") != "geetest" or inter.get("version") != "v3":
        print(f"[{label}-p1] interaction material wrong: {inter}"); ok = False
    chall = inter.get("challenge") or {}
    if chall.get("gt") != "wire-gt" or chall.get("challenge") != "wire-challenge":
        print(f"[{label}-p1] challenge fields wrong: {chall}"); ok = False
    ok = ok and p1
    resolution = {"geetest_challenge": "wire-challenge", "geetest_validate": "wire-validate", "geetest_seccode": "wire-validate|jordan"}
    echo = dict(chall)
    echo["version"] = "v3"
    p2 = smoke(binpath, profile_path, dict(device), label + "-p2", {"status": "success"},
               interaction={"kind": "geetest_recovery", "phase": 2, "challenge": echo, "resolution": resolution},
               answerer_override=make_recovery_answerer(2))
    result2, capreqs2 = smoke.last
    sign = [r for r in capreqs2 if "signIn" in r.get("url", "")]
    if not sign or sign[-1].get("headers", {}).get("x-rpc-challenge") != "wire-business-challenge":
        print(f"[{label}-p2] signIn retry missing x-rpc-challenge: {[r.get('headers', {}) for r in sign]}"); ok = False
    verify = [r for r in capreqs2 if "verifyVerification" in r.get("url", "")]
    if not verify or "wire-validate" not in (verify[-1].get("body") or ""):
        print(f"[{label}-p2] verify body missing validate: {[r.get('body') for r in verify]}"); ok = False
    if (result2 or {}).get("write_evidence") != "write_confirmed":
        print(f"[{label}-p2] write_evidence={((result2 or {}).get('write_evidence'))} want write_confirmed"); ok = False
    ok = ok and p2
    return ok


if __name__ == "__main__":
    mi6 = {"id": "", "name": "Xiaomi MI 6", "model": "Mi 6", "fp": ""}
    results = [
        smoke(sys.argv[1], "plugins/bbs-exp-a/profile.json", dict(mi6), "exp-a",
              {"status": "success", "device_keys": ["id", "fp", "brand", "os_version"], "fp_called": True}),
        smoke(sys.argv[2], "plugins/bbs-exp-b/profile.json", dict(mi6), "exp-b",
              {"status": "success", "device_keys": ["id"], "fp_called": False, "status_query": True}),
        smoke(sys.argv[3], "plugins/bbs-exp-observe/profile.json", dict(mi6), "exp-observe",
              {"status": "success", "no_device": True, "fp_called": False, "status_query": False}),
    ]
    results += [
        smoke_recovery(sys.argv[1], "plugins/bbs-exp-a/profile.json", mi6, "exp-a-recovery"),
        smoke_recovery(sys.argv[2], "plugins/bbs-exp-b/profile.json", mi6, "exp-b-recovery"),
        smoke_recovery(sys.argv[3], "plugins/bbs-exp-observe/profile.json", mi6, "exp-observe-recovery"),
    ]
    sys.exit(0 if all(results) else 1)
