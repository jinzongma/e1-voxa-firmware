"""兩個後台（假後台 tools/mock_backend.py、真後台 e1d）都要通過的介面契約測試（設計文件 §12.2）。

    python3 -m unittest tests.test_backend_contract                 # 測假後台（自動在本機啟動）
    adb forward tcp:7700 tcp:7700
    E1_BACKEND_URL=http://127.0.0.1:7700 python3 -m unittest tests.test_backend_contract   # 測 E1 上的 e1d

注意：測真後台時會真的錄一段約 0.5 秒的音（留在 /mnt/sdcard/E1/），馬達也會震一下；結束時模式和音量會改回原本的。
"""
import json
import os
import sys
import threading
import time
import unittest
import urllib.error
import urllib.request
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "tools"))
import mock_backend as mb  # noqa: E402

URL = os.environ.get("E1_BACKEND_URL")
_srv = None


def setUpModule():
    global URL, _srv
    if URL:
        return
    _srv = mb.serve("127.0.0.1", 0, mb.MockState(), tick_hz=50)
    threading.Thread(target=_srv.serve_forever, daemon=True).start()
    URL = "http://127.0.0.1:%d" % _srv.server_address[1]


def tearDownModule():
    if _srv:
        _srv.shutdown()
        _srv.server_close()


def get(path):
    return json.load(urllib.request.urlopen(URL + path, timeout=5))


def post(body):
    req = urllib.request.Request(URL + "/action", data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json"})
    try:
        return json.load(urllib.request.urlopen(req, timeout=5))
    except urllib.error.HTTPError as e:
        return json.load(e)


class Contract(unittest.TestCase):
    def setUp(self):
        # 上一個測試的提示（例如「已保存」）到期時會加版本號，先等它消失
        deadline = time.time() + 4
        while get("/state")["toast"] is not None and time.time() < deadline:
            time.sleep(0.2)
        s = get("/state")
        self.mode0, self.volume0 = s["mode"], s["volume"]

    def tearDown(self):
        post({"do": "rec.stop"})
        post({"do": "setMode", "mode": self.mode0})
        post({"do": "setVolume", "value": self.volume0})

    def test_state_shape(self):
        s = get("/state")
        for k in ("v", "mode", "mic", "rec", "player", "conn", "pair", "battery", "volume", "keys", "toast", "toastUrgent"):
            self.assertIn(k, s)
        self.assertIn(s["mode"], ("external", "recorder"))
        for k in ("state", "elapsed", "marks", "freeHours"):
            self.assertIn(k, s["rec"])
        for k in ("bt", "btHost", "app", "appHost", "wifi"):
            self.assertIn(k, s["conn"])
        for k in ("state", "level", "elapsed"):
            self.assertIn(k, s["mic"])
        self.assertIsInstance(s["toastUrgent"], bool)

    def test_long_poll_waits_when_nothing_changes(self):
        v = get("/state")["v"]
        t0 = time.time()
        s = get("/state?since=%d" % v)
        self.assertGreater(time.time() - t0, 0.8)
        self.assertEqual(s["v"], v)

    def test_mismatched_since_returns_at_once(self):
        v = get("/state")["v"]
        t0 = time.time()
        get("/state?since=%d" % (v - 1))
        self.assertLess(time.time() - t0, 0.5)

    def test_side_effect_actions_do_not_bump_version(self):
        v = get("/state")["v"]
        for a in ({"do": "ui.overlay", "open": False}, {"do": "screen.brightness", "value": 165},
                  {"do": "haptic.tick"}, {"do": "list"}):
            self.assertTrue(post(a)["ok"], a)
        self.assertEqual(get("/state")["v"], v)

    def test_list_items(self):
        r = post({"do": "list"})
        self.assertTrue(r["ok"])
        self.assertIsInstance(r["items"], list)
        for it in r["items"]:
            self.assertEqual(set(it), {"file", "dur", "marks"})

    def test_unknown_action(self):
        r = post({"do": "nope"})
        self.assertFalse(r["ok"])
        self.assertTrue(r["error"].startswith("unknown action"))

    def test_bad_mode(self):
        self.assertFalse(post({"do": "setMode", "mode": "x"})["ok"])

    def test_volume_clamped(self):
        post({"do": "setVolume", "value": 1.7})
        self.assertEqual(get("/state")["volume"], 1.0)

    def test_set_mode_refused_while_recording(self):
        self.assertTrue(post({"do": "setMode", "mode": "recorder"})["ok"])
        self.assertTrue(post({"do": "rec.start"})["ok"])
        self.assertEqual(post({"do": "setMode", "mode": "external"}), {"ok": False, "error": "recording"})
        time.sleep(0.5)
        self.assertTrue(post({"do": "rec.stop"})["ok"])
        s = get("/state")
        self.assertEqual(s["rec"]["state"], "idle")
        self.assertEqual(s["toast"], "已保存")
        self.assertTrue(post({"do": "setMode", "mode": "external"})["ok"])
        self.assertEqual(get("/state")["mode"], "external")


if __name__ == "__main__":
    unittest.main()
