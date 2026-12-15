import struct
import sys
import unittest
import zlib
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "tools"))
import fbshot  # noqa: E402


def decode_png_rgb(png):
    assert png[:8] == b"\x89PNG\r\n\x1a\n"
    pos, idat, w, h = 8, b"", 0, 0
    while pos < len(png):
        n = struct.unpack(">I", png[pos:pos + 4])[0]
        t, d = png[pos + 4:pos + 8], png[pos + 8:pos + 8 + n]
        if t == b"IHDR":
            w, h = struct.unpack(">II", d[:8])
        elif t == b"IDAT":
            idat += d
        pos += 12 + n
    raw = zlib.decompress(idat)
    stride = 1 + w * 3
    return w, h, [raw[y * stride + 1:(y + 1) * stride] for y in range(h)]


class FbShotTests(unittest.TestCase):
    def test_bgra(self):
        raw = bytes([26, 107, 255, 255,  30, 28, 28, 255,
                     0, 0, 0, 255,       247, 242, 242, 255])
        w, h, rows = decode_png_rgb(fbshot.to_png(raw, 2, 2, "bgra"))
        self.assertEqual((w, h), (2, 2))
        self.assertEqual(tuple(rows[0][0:3]), (255, 107, 26))
        self.assertEqual(tuple(rows[0][3:6]), (28, 28, 30))
        self.assertEqual(tuple(rows[1][3:6]), (242, 242, 247))

    def test_rgba(self):
        raw = bytes([255, 107, 26, 255] * 4)
        _, _, rows = decode_png_rgb(fbshot.to_png(raw, 2, 2, "rgba"))
        self.assertEqual(tuple(rows[1][0:3]), (255, 107, 26))

    def test_rgb565(self):
        # 橙色 #FF6B1A 的 RGB565 = 0xFB63（小端字节 63 FB），纯白 0xFFFF，纯黑 0x0000
        raw = bytes([0x63, 0xFB, 0xFF, 0xFF, 0x00, 0x00, 0x00, 0x00])
        _, _, rows = decode_png_rgb(fbshot.to_png(raw, 2, 2, "rgb565"))
        self.assertEqual(tuple(rows[0][0:3]), (255, 109, 24))
        self.assertEqual(tuple(rows[0][3:6]), (255, 255, 255))
        self.assertEqual(tuple(rows[1][0:3]), (0, 0, 0))

    def test_grab_elf_header(self):
        elf = fbshot.grab_elf()
        self.assertEqual(elf[:4], b"\x7fELF")
        self.assertEqual(elf[18], 183)  # EM_AARCH64
        p_type, p_flags = struct.unpack_from("<II", elf, 64)
        self.assertEqual(p_type, 1)      # PT_LOAD
        self.assertEqual(p_flags, 5)     # PF_R | PF_X：代码段不可写（只用栈）

    # ---- 取图程序：不需要汇编器，直接解码内嵌机器码来固定它的行为 ----
    @staticmethod
    def _words():
        t = bytes.fromhex(fbshot.GRAB_TEXT_HEX)
        return [int.from_bytes(t[i:i + 4], "little") for i in range(0, len(t) - 15, 4)]

    def test_grab_syscall_numbers(self):
        # movz x8, #N = 0xD2800008 | N << 5
        found = {(w >> 5) & 0xFFFF for w in self._words() if w & 0xFFE0001F == 0xD2800008}
        self.assertEqual(found, {56, 29, 222, 64, 93})  # openat ioctl mmap write exit

    def test_grab_ioctl_constants(self):
        w = self._words()
        pairs = set()
        for a, b in zip(w, w[1:]):
            # movz x1, #lo ; movk x1, #hi, lsl 16
            if a & 0xFFE0001F == 0xD2800001 and b & 0xFFE0001F == 0xF2A00001:
                pairs.add((((b >> 5) & 0xFFFF) << 16) | ((a >> 5) & 0xFFFF))
        # 三个 ioctl 请求码，加上 mmap/write 的长度 0x32000（640*320）
        self.assertEqual(pairs, {0xC06864A1, 0xC01C64AD, 0xC01064B3, 0x32000})

    def test_grab_is_read_only_mmap(self):
        # mmap 的 prot=PROT_READ(1)、flags=MAP_SHARED(1)：mov x2,#1 ; mov x3,#1
        w = self._words()
        self.assertIn(0xD2800022, w)
        self.assertIn(0xD2800023, w)
        self.assertNotIn(b"/dev/mem", bytes.fromhex(fbshot.GRAB_TEXT_HEX))
        self.assertIn(b"/dev/dri/card0\0", bytes.fromhex(fbshot.GRAB_TEXT_HEX))

    def test_grab_matches_source_if_assembler(self):
        import shutil
        import subprocess
        import tempfile
        clang = shutil.which("clang")
        src = Path(__file__).resolve().parent.parent / "tools" / "e1grab.s"
        if not clang:
            self.skipTest("no clang")
        with tempfile.TemporaryDirectory() as d:
            obj = Path(d) / "g.o"
            r = subprocess.run([clang, "-target", "aarch64-linux-gnu", "-c", str(src), "-o", str(obj)],
                               capture_output=True)
            if r.returncode != 0:
                self.skipTest("clang cannot target aarch64-linux")
            self.assertEqual(fbshot.extract_text(obj.read_bytes()).hex(), fbshot.GRAB_TEXT_HEX)

    def test_exit_code_messages(self):
        self.assertIn("GETCRTC", fbshot.grab_error(2))
        self.assertIn("60", fbshot.grab_error(2))
        self.assertIn("/dev/dri/card0", fbshot.grab_error(1))
        for step in range(1, 7):
            self.assertIn("步骤 %d" % step, fbshot.grab_error(step))
        self.assertIn("999", fbshot.grab_error(999))

    def test_parse_rc(self):
        self.assertEqual(fbshot.parse_rc("noise\r\nRC=2\r\n"), 2)
        self.assertEqual(fbshot.parse_rc("RC=0\n"), 0)
        self.assertIsNone(fbshot.parse_rc("nothing"))


if __name__ == "__main__":
    unittest.main()
