#!/usr/bin/env python3
"""E1 假后台：在电脑上模拟设备后台的 /state 和 /action（设计文档第 7 节）。

    python3 tools/mock_backend.py            # 监听 0.0.0.0:7700
    curl -s -X POST localhost:7700/action -d '{"do":"sim.mic","state":"ptt"}'

只用于调试的模拟动作（真后台没有）：
    sim.mic      state=off|on|ptt
    sim.pair     kind=bt|app（null 取消） host=电脑名 code=配对码
    sim.conn     bt=connected|none  app=connected|none
    sim.toast    text=提示文字 urgent=true|false
    sim.battery  pct=电量
"""
import argparse
import copy
import json
import math
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse


def fake_recordings(now=None):
    now = now or time.time()
    out = []
    for i in range(24):
        t = time.localtime(now - i * 9 * 3600 - 1800)
        out.append({"file": time.strftime("%Y%m%d-%H%M%S", t) + ".wav",
                    "dur": 300 + (i * 397) % 3000, "marks": i % 4})
    return out


class MockState:
    def __init__(self):
        self.lock = threading.Condition()
        self.recordings = fake_recordings()
        self.s = {
            "v": 1, "mode": "recorder",
            "mic": {"state": "off", "level": 0.0, "elapsed": 0.0},
            "rec": {"state": "idle", "elapsed": 0.0, "marks": 0, "freeHours": 186},
            "player": None,
            "conn": {"bt": "connected", "btHost": "MacBook Pro",
                     "app": "connected", "appHost": "MacBook Pro", "wifi": "Xiaomi"},
            "pair": None,
            "battery": {"pct": 51, "charging": False},
            "volume": 0.6,
            "keys": {"left": "右键", "right": "麦克风"},
            "toast": None,
            "toastUrgent": False,
        }
        self.overlay = False
        self.brightness = 165
        self.haptics = 0
        self._marks = []
        self._toast_until = 0.0

    # ---- 读取 ----
    def snapshot(self):
        with self.lock:
            return copy.deepcopy(self.s)

    def wait_newer(self, since, timeout=1.0):
        with self.lock:
            if self.s["v"] <= since:
                self.lock.wait(timeout)
            return copy.deepcopy(self.s)

    # ---- 修改 ----
    def _bump(self):
        self.s["v"] += 1
        self.lock.notify_all()

    def _toast(self, text, urgent=False):
        self.s["toast"] = text
        self.s["toastUrgent"] = urgent
        self._toast_until = time.time() + 3

    def apply(self, a):
        name = str(a.get("do"))
        handler = getattr(self, "_do_" + name.replace(".", "_"), None)
        if handler is None:
            return {"ok": False, "error": "unknown action: %s" % name}
        with self.lock:
            before = copy.deepcopy(self.s)
            res = handler(a) or {"ok": True}
            # 只在状态真的变了时加版本号：只有副作用的动作（ui.overlay、screen.brightness、
            # haptic.tick、list）和没起作用的动作不能把长轮询提前唤醒
            if res.get("ok") and self.s != before:
                self._bump()
            return res

    def tick(self, dt):
        with self.lock:
            s, changed = self.s, False
            if s["rec"]["state"] == "recording":
                s["rec"]["elapsed"] += dt
                changed = True
            if s["mic"]["state"] != "off":
                now = time.time()
                s["mic"]["elapsed"] += dt
                s["mic"]["level"] = round(min(1.0, max(0.0, 0.4 + 0.3 * math.sin(now * 3.1) + 0.15 * math.sin(now * 7.7))), 3)
                changed = True
            p = s["player"]
            if p and p["state"] == "playing":
                p["pos"] = min(p["dur"], p["pos"] + dt)
                if p["pos"] >= p["dur"]:
                    p["state"] = "paused"
                changed = True
            if s["toast"] and time.time() > self._toast_until:
                s["toast"] = None
                s["toastUrgent"] = False
                changed = True
            if changed:
                self._bump()

    # ---- 动作（名称里的 . 换成 _）----
    def _do_setMode(self, a):
        if a.get("mode") not in ("external", "recorder"):
            return {"ok": False, "error": "bad mode"}
        if self.s["rec"]["state"] != "idle":      # 录音中、暂停中不能切换模式（设计文档 5.4）
            return {"ok": False, "error": "recording"}
        self.s["mode"] = a["mode"]
        self.s["mic"] = {"state": "off", "level": 0.0, "elapsed": 0.0}

    def _do_setVolume(self, a):
        self.s["volume"] = max(0.0, min(1.0, float(a.get("value", 0))))

    def _do_rec_start(self, a):
        if self.s["rec"]["state"] == "idle":
            self.s["rec"].update(state="recording", elapsed=0.0, marks=0)
            self._marks = []

    def _do_rec_pause(self, a):
        if self.s["rec"]["state"] == "recording":
            self.s["rec"]["state"] = "paused"

    def _do_rec_resume(self, a):
        if self.s["rec"]["state"] == "paused":
            self.s["rec"]["state"] = "recording"

    def _do_rec_mark(self, a):
        if self.s["rec"]["state"] != "idle":
            self._marks.append(self.s["rec"]["elapsed"])
            self.s["rec"]["marks"] = len(self._marks)

    def _do_rec_stop(self, a):
        r = self.s["rec"]
        if r["state"] == "idle":
            return None
        fn = time.strftime("%Y%m%d-%H%M%S") + ".wav"
        self.recordings.insert(0, {"file": fn, "dur": int(round(r["elapsed"])), "marks": len(self._marks)})
        r.update(state="idle", elapsed=0.0, marks=0)
        self._toast("已保存")
        return None

    def _do_list(self, a):
        return {"ok": True, "items": copy.deepcopy(self.recordings)}

    def _do_player_open(self, a):
        item = next((r for r in self.recordings if r["file"] == a.get("file")), None)
        if item is None:
            return {"ok": False, "error": "no such file"}
        n = item["marks"]
        marks = [round(item["dur"] * (k + 1) / (n + 1), 1) for k in range(n)]
        self.s["player"] = {"file": item["file"], "state": "playing", "pos": 0.0,
                            "dur": float(item["dur"]), "marks": marks}
        return None

    def _do_player_play(self, a):
        if self.s["player"]:
            self.s["player"]["state"] = "playing"

    def _do_player_pause(self, a):
        if self.s["player"]:
            self.s["player"]["state"] = "paused"

    def _do_player_seek(self, a):
        p = self.s["player"]
        if p:
            p["pos"] = max(0.0, min(p["dur"], float(a.get("pos", 0))))

    def _do_player_prevMark(self, a):
        p = self.s["player"]
        if p:
            earlier = [m for m in p["marks"] if m < p["pos"] - 1]
            p["pos"] = earlier[-1] if earlier else max(0.0, p["pos"] - 10)

    def _do_pair_accept(self, a):
        pr = self.s["pair"]
        if pr:
            self.s["conn"]["bt" if pr["kind"] == "bt" else "app"] = "connected"
        self.s["pair"] = None

    def _do_pair_reject(self, a):
        self.s["pair"] = None

    def _do_power_off(self, a):
        self._toast("模拟：关机")

    def _do_power_reboot(self, a):
        self._toast("模拟：重启")

    def _do_ui_overlay(self, a):
        self.overlay = bool(a.get("open"))

    def _do_screen_brightness(self, a):
        self.brightness = max(0, min(255, int(a.get("value", 0))))

    def _do_haptic_tick(self, a):
        self.haptics += 1

    def _do_sim_mic(self, a):
        st = a.get("state", "off")
        if st not in ("off", "on", "ptt"):
            return {"ok": False, "error": "bad state"}
        self.s["mic"]["state"] = st
        if st == "off":
            self.s["mic"].update(level=0.0, elapsed=0.0)
        return None

    def _do_sim_pair(self, a):
        k = a.get("kind")
        if k is None:
            self.s["pair"] = None
        else:
            self.s["pair"] = {"kind": k, "host": a.get("host", "MacBook Pro"),
                              "code": str(a.get("code", "482913" if k == "bt" else "7205"))}

    def _do_sim_conn(self, a):
        for k in ("bt", "app"):
            if k in a:
                self.s["conn"][k] = a[k]

    def _do_sim_toast(self, a):
        self._toast(a.get("text", ""), bool(a.get("urgent", False)))

    def _do_sim_battery(self, a):
        self.s["battery"]["pct"] = int(a.get("pct", 51))


def make_handler(state):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def _send(self, obj, code=200):
            body = json.dumps(obj, ensure_ascii=False).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            u = urlparse(self.path)
            if u.path != "/state":
                return self._send({"error": "not found"}, 404)
            since = int(parse_qs(u.query).get("since", ["0"])[0])
            return self._send(state.wait_newer(since))

        def do_POST(self):
            if urlparse(self.path).path != "/action":
                return self._send({"error": "not found"}, 404)
            n = int(self.headers.get("Content-Length", 0))
            try:
                a = json.loads(self.rfile.read(n) or b"{}")
            except ValueError:
                return self._send({"ok": False, "error": "bad json"}, 400)
            return self._send(state.apply(a))
    return Handler


def serve(host, port, state, tick_hz=15):
    srv = ThreadingHTTPServer((host, port), make_handler(state))
    srv.daemon_threads = True

    def ticker():
        while True:
            time.sleep(1.0 / tick_hz)
            state.tick(1.0 / tick_hz)
    threading.Thread(target=ticker, daemon=True).start()
    return srv


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--host", default="0.0.0.0")
    p.add_argument("--port", type=int, default=7700)
    a = p.parse_args()
    srv = serve(a.host, a.port, MockState())
    print("mock backend listening on %s:%d" % (a.host, a.port), flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
