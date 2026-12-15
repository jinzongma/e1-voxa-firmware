import sys
import time
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "tools"))
import mock_backend as mb  # noqa: E402


class StateTests(unittest.TestCase):
    def setUp(self):
        self.m = mb.MockState()

    def test_version_bumps_on_action(self):
        v = self.m.snapshot()["v"]
        self.m.apply({"do": "setVolume", "value": 0.3})
        s = self.m.snapshot()
        self.assertEqual(s["v"], v + 1)
        self.assertAlmostEqual(s["volume"], 0.3)

    def test_recording_flow(self):
        m = self.m
        m.apply({"do": "rec.start"}); m.tick(2.0); m.apply({"do": "rec.mark"})
        m.apply({"do": "rec.pause"}); m.tick(5.0)
        s = m.snapshot()
        self.assertEqual(s["rec"]["state"], "paused")
        self.assertAlmostEqual(s["rec"]["elapsed"], 2.0)
        self.assertEqual(s["rec"]["marks"], 1)
        m.apply({"do": "rec.resume"}); m.tick(1.0); m.apply({"do": "rec.stop"})
        s = m.snapshot()
        self.assertEqual(s["rec"]["state"], "idle")
        self.assertEqual(s["toast"], "已保存")
        first = m.apply({"do": "list"})["items"][0]
        self.assertEqual(first["dur"], 3)
        self.assertEqual(first["marks"], 1)

    def test_pause_when_idle_is_noop(self):
        self.assertTrue(self.m.apply({"do": "rec.pause"})["ok"])
        self.assertEqual(self.m.snapshot()["rec"]["state"], "idle")

    def test_unknown_action(self):
        self.assertFalse(self.m.apply({"do": "nope"})["ok"])

    def test_player(self):
        m = self.m
        item = m.apply({"do": "list"})["items"][3]          # dur 1491，3 个标记
        m.apply({"do": "player.open", "file": item["file"]})
        m.tick(30.0); m.apply({"do": "player.pause"})
        p = m.snapshot()["player"]
        self.assertEqual(p["state"], "paused")
        self.assertAlmostEqual(p["pos"], 30.0)
        self.assertEqual(len(p["marks"]), 3)
        m.apply({"do": "player.seek", "pos": 1e9})
        self.assertEqual(m.snapshot()["player"]["pos"], p["dur"])
        m.apply({"do": "player.seek", "pos": 25}); m.apply({"do": "player.prevMark"})
        self.assertAlmostEqual(m.snapshot()["player"]["pos"], 15.0)   # 前面没有标记 → 后退 10 秒
        self.assertFalse(m.apply({"do": "player.open", "file": "none.wav"})["ok"])

    def test_pairing(self):
        m = self.m
        m.apply({"do": "sim.conn", "bt": "none"})
        m.apply({"do": "sim.pair", "kind": "bt", "code": "482913"})
        self.assertEqual(m.snapshot()["pair"]["code"], "482913")
        m.apply({"do": "pair.accept"})
        s = m.snapshot()
        self.assertIsNone(s["pair"])
        self.assertEqual(s["conn"]["bt"], "connected")

    def test_mic_level_when_on(self):
        m = self.m
        m.apply({"do": "sim.mic", "state": "on"}); m.tick(0.5)
        s = m.snapshot()
        self.assertGreater(s["mic"]["elapsed"], 0.4)
        self.assertTrue(0 <= s["mic"]["level"] <= 1)
        self.assertFalse(m.apply({"do": "sim.mic", "state": "loud"})["ok"])

    def test_set_mode_validates(self):
        self.assertFalse(self.m.apply({"do": "setMode", "mode": "x"})["ok"])
        self.m.apply({"do": "setMode", "mode": "external"})
        self.assertEqual(self.m.snapshot()["mode"], "external")

    def test_ui_side_effects_recorded(self):
        m = self.m
        m.apply({"do": "ui.overlay", "open": True}); self.assertTrue(m.overlay)
        m.apply({"do": "screen.brightness", "value": 26}); self.assertEqual(m.brightness, 26)
        m.apply({"do": "haptic.tick"}); self.assertEqual(m.haptics, 1)

    def test_side_effect_and_noop_actions_do_not_bump_version(self):
        # 版本号只在状态真的变了时才加，否则长轮询会被提前唤醒、多一次往返
        m = self.m
        v = m.snapshot()["v"]
        for a in ({"do": "ui.overlay", "open": True}, {"do": "screen.brightness", "value": 26},
                  {"do": "haptic.tick"}, {"do": "list"}, {"do": "rec.pause"}, {"do": "rec.stop"},
                  {"do": "player.pause"}, {"do": "setVolume", "value": 0.6},
                  {"do": "setMode", "mode": "recorder"}, {"do": "pair.reject"}):
            self.assertTrue(m.apply(a)["ok"], a)
        self.assertEqual(m.snapshot()["v"], v)
        m.apply({"do": "setVolume", "value": 0.4})
        self.assertEqual(m.snapshot()["v"], v + 1)

    def test_set_mode_refused_while_recording(self):
        m = self.m
        m.apply({"do": "rec.start"})
        v = m.snapshot()["v"]
        self.assertEqual(m.apply({"do": "setMode", "mode": "external"}), {"ok": False, "error": "recording"})
        m.apply({"do": "rec.pause"})
        self.assertEqual(m.apply({"do": "setMode", "mode": "external"}), {"ok": False, "error": "recording"})
        s = m.snapshot()
        self.assertEqual(s["mode"], "recorder")
        self.assertEqual(s["v"], v + 1)          # 只有 rec.pause 改了状态
        m.apply({"do": "rec.stop"})
        self.assertTrue(m.apply({"do": "setMode", "mode": "external"})["ok"])
        self.assertEqual(m.snapshot()["mode"], "external")

    def test_toast_expires(self):
        m = self.m
        m.apply({"do": "sim.toast", "text": "电量低"})
        self.assertEqual(m.snapshot()["toast"], "电量低")
        m._toast_until = time.time() - 1
        m.tick(0.1)
        self.assertIsNone(m.snapshot()["toast"])

    def test_toast_urgent_flag(self):
        m = self.m
        m.apply({"do": "sim.toast", "text": "电量低", "urgent": True})
        s = m.snapshot()
        self.assertEqual((s["toast"], s["toastUrgent"]), ("电量低", True))
        m._toast_until = time.time() - 1
        m.tick(0.1)
        s = m.snapshot()
        self.assertEqual((s["toast"], s["toastUrgent"]), (None, False))


if __name__ == "__main__":
    unittest.main()
