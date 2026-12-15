#!/usr/bin/env python3
"""把 E1 当前屏幕截成 PNG。

E1 的原厂界面和新界面都是直接用 DRM 显示（扫描输出是 RGB565 的 dumb buffer），
/dev/fb0 里是全 0，截不到东西。所以默认（--source drm）会往设备上推一个很小的取图程序
（源码 tools/e1grab.s，机器码内嵌在 GRAB_TEXT_HEX），它依次做：openat /dev/dri/card0、
DRM_IOCTL_MODE_GETCRTC(0xc06864a1, crtc 60)、DRM_IOCTL_MODE_GETFB(0xc01c64ad)、
DRM_IOCTL_MODE_MAP_DUMB(0xc01064b3)、mmap(PROT_READ, MAP_SHARED, 0x32000 字节)、write(1, ...)，
读出当前扫描输出的那块缓冲区。只读，不改显示状态；失败时退出码 = 步骤号。

    python3 tools/fbshot.py shot.png                 # 默认：DRM，RGB565
    python3 tools/fbshot.py shot.png --source fb0    # 旧方式：读 /dev/fb0（4 字节/像素）
    python3 tools/fbshot.py shot.png --source fb0 --order rgba
"""
import argparse
import re
import struct
import subprocess
import sys
import tempfile
import zlib
from pathlib import Path

W = H = 320

# 取图程序的机器码 = tools/e1grab.s 的 .text（无重定位）。重新生成：
#   clang -target aarch64-linux-gnu -c tools/e1grab.s -o /tmp/e1grab.o
#   python3 -c "import sys; sys.path.insert(0,'tools'); import fbshot; print(fbshot.extract_text(open('/tmp/e1grab.o','rb').read()).hex())"
# 把输出粘进下面的 GRAB_TEXT_HEX。tests/test_fbshot.py 会重新汇编并比对，两者不一致测试就失败。
GRAB_TEXT_HEX = (
    "ff0304d1350080d2600c8092c1080010420080d2030080d2080780d2010000d41f0000f1ab070054f30300aae1030091"
    "020480d23f8400f8420400f1c1ffff54550080d280078052e00f00b9e00313aa21948cd2010db8f2e2030091a80380d2"
    "010000d4a00500b5750080d2e01340b9e08300b9e00313aaa1958cd28103b8f2e2030291a80380d2010000d4600400b5"
    "950080d2e09b40b9e0c300b9e00313aa61968cd20102b8f2e2030391a80380d2010000d4200300b5b50080d2e56740f9"
    "000080d2010084d26100a0f2220080d2230080d2e40313aac81b80d2010000d41f0440b1a8010054e10300aad50080d2"
    "200080d2020084d26200a0f2080880d2010000d41f0000f18d000054000080d2a80b80d2010000d4e00315aaa80b80d2"
    "010000d42f6465762f6472692f636172643000"
)


GRAB_ERRORS = {
    1: "打开 /dev/dri/card0 失败（设备上没有 DRM 节点，或权限不够）",
    2: "DRM GETCRTC 失败：这台设备上 CRTC id 60 无效（用 modetest 查实际的 CRTC id，改 tools/e1grab.s 后重新生成）",
    3: "DRM GETFB 失败：当前 CRTC 没有扫描输出的 framebuffer（屏幕可能关了）",
    4: "DRM MAP_DUMB 失败：这块 framebuffer 不是 dumb buffer",
    5: "mmap 扫描输出缓冲区失败",
    6: "写标准输出失败（/tmp 满了？）",
}


def grab_error(rc):
    if rc in GRAB_ERRORS:
        return "取图程序在步骤 %d 失败：%s" % (rc, GRAB_ERRORS[rc])
    return "取图程序异常退出，退出码 %s" % rc


def parse_rc(text):
    m = re.search(r"RC=(\d+)", text)
    return int(m.group(1)) if m else None


def extract_text(obj):
    """从 ELF64 目标文件里取出 .text 节。"""
    shoff = struct.unpack_from("<Q", obj, 0x28)[0]
    entsize, num, strndx = struct.unpack_from("<HHH", obj, 0x3A)
    secs = [struct.unpack_from("<IIQQQQ", obj, shoff + i * entsize) for i in range(num)]
    stro = secs[strndx][4]
    for name, _ty, _fl, _ad, off, size in secs:
        n = obj[stro + name:obj.index(b"\0", stro + name)]
        if n == b".text":
            return obj[off:off + size]
    raise ValueError("no .text")


def grab_elf():
    t = bytes.fromhex(GRAB_TEXT_HEX)
    base, hdr = 0x400000, 64 + 56
    eh = b"\x7fELF" + bytes([2, 1, 1, 0]) + bytes(8) + struct.pack(
        "<HHIQQQIHHHHHH", 2, 183, 1, base + hdr, 64, 0, 0, 64, 56, 1, 0, 0, 0)
    # PT_LOAD，flags = PF_R | PF_X（5）：程序只写栈，代码段不需要可写
    ph = struct.pack("<IIQQQQQQ", 1, 5, 0, base, base, hdr + len(t), hdr + len(t), 0x1000)
    return eh + ph + t


def to_png(raw, w, h, order="bgra"):
    ri, gi, bi = (2, 1, 0) if order == "bgra" else (0, 1, 2)
    rows = bytearray()
    for y in range(h):
        rows.append(0)
        if order == "rgb565":
            line = raw[y * w * 2:(y + 1) * w * 2]
            for x in range(w):
                v = line[x * 2] | (line[x * 2 + 1] << 8)
                r, g, b = (v >> 11) & 31, (v >> 5) & 63, v & 31
                rows += bytes(((r << 3) | (r >> 2), (g << 2) | (g >> 4), (b << 3) | (b >> 2)))
            continue
        line = raw[y * w * 4:(y + 1) * w * 4]
        for x in range(w):
            px = line[x * 4:x * 4 + 4]
            rows += bytes((px[ri], px[gi], px[bi]))

    def chunk(tag, data):
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    return (b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(bytes(rows), 6))
            + chunk(b"IEND", b""))


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("out", nargs="?", default="fbshot.png")
    p.add_argument("--source", choices=["drm", "fb0"], default="drm")
    p.add_argument("--order", choices=["bgra", "rgba"], default="bgra", help="仅 --source fb0 时有效")
    a = p.parse_args()
    try:
        with tempfile.TemporaryDirectory() as d:
            local = Path(d) / "fb.raw"
            if a.source == "drm":
                tool = Path(d) / "e1grab"
                tool.write_bytes(grab_elf())
                subprocess.run(["adb", "push", str(tool), "/tmp/e1grab"], check=True, capture_output=True)
                # 老 adbd 不传递退出码，所以自己打印 RC=
                r = subprocess.run(["adb", "shell", "chmod 755 /tmp/e1grab; /tmp/e1grab > /tmp/fb.raw; echo RC=$?"],
                                   check=True, capture_output=True, text=True)
                rc = parse_rc(r.stdout)
                if rc != 0:
                    sys.exit(grab_error(rc) if rc is not None else "取图程序没有返回退出码：" + r.stdout.strip())
                order, need = "rgb565", W * H * 2
            else:
                subprocess.run(["adb", "shell", "dd if=/dev/fb0 of=/tmp/fb.raw bs=1280 count=320 2>/dev/null"], check=True)
                order, need = a.order, W * H * 4
            subprocess.run(["adb", "pull", "/tmp/fb.raw", str(local)], check=True, capture_output=True)
            raw = local.read_bytes()
    finally:
        subprocess.run(["adb", "shell", "rm -f /tmp/fb.raw /tmp/e1grab"], check=False)
    if len(raw) < need:
        sys.exit("只截到 %d 字节，应为 %d" % (len(raw), need))
    Path(a.out).write_bytes(to_png(raw, W, H, order))
    print("已保存", a.out)


if __name__ == "__main__":
    main()
