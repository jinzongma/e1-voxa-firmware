# E1 × Voxa 固件

给搜狗 E1 录音笔换上的新界面和后台程序（e1d）。装好以后，E1 可以当 Mac 的蓝牙触控板和按键，也可以配合 [Voxa](https://github.com/jinzongma/apple-tv-remote-for-mac) 当 Wi-Fi 麦克风；原来的录音、回放照样能用。

Required Notice: Copyright 2026 jinzongma (https://github.com/jinzongma/e1-voxa-firmware)

> 本项目和搜狗没有关系，也不包含搜狗原厂固件的任何文件。它只往 E1 可写的 `/oem` 分区里加文件，不改系统分区；运行 `./uninstall.sh` 就能回到原厂界面。刷机和改装有风险，请自行判断。

## 能做什么

- **外接模式**：E1 以「E1 触控板」的名字连上 Mac（蓝牙 HID），触摸屏当触控板用，两个前面板按键可以自定义（默认左键 = 鼠标右键，右键 = 听写），并向 Mac 报告电量。
- **配合 Voxa**：按住按键，E1 的麦克风通过 Wi-Fi 把声音传给电脑上的 Voxa。在外接模式下从屏幕左右边缘往里滑，可以打开捷径页，点一格就由 Voxa 在电脑上执行对应的操作。
- **录音模式**：录音、打标记、录音列表、用机身喇叭回放，还有音量、背光、振动和电量显示。

后台的 HTTP 接口、手势、蓝牙和音频设计见 [docs/e1d-design.md](docs/e1d-design.md)。

## 搭配 Voxa

- 下载 Voxa：[jinzongma/apple-tv-remote-for-mac · Releases](https://github.com/jinzongma/apple-tv-remote-for-mac/releases/latest)。2.3.0 Build 102 起支持搜狗 E1，在 Voxa 的「设备设置 → 遥控器」里选 E1。
- 用 Wi-Fi 麦克风时，E1 和电脑要在同一个局域网里。
- 捷径页里的内容由 Voxa 推送，要用支持捷径页的 Voxa 版本。别的 Voxa 版本照样能用，只是没有捷径页。

## 安装

先在 E1 上打开 adb（原厂固件 1.0.2）：

1. 进入「本机设置 → 通用设置 → 关于本机」。
2. 连续点击「SN 号码」3 次，紧接着连续点击「MAC 地址」10 次，会进入隐藏的开发者页面。
3. 在开发者页面选择「基本设置」，打开「ADB」开关，等「正在设置」的提示消失。
4. 重启 E1，再用能传数据的 USB 线连上电脑。

然后在电脑上装好 adb（[Android SDK Platform Tools](https://developer.android.com/tools/releases/platform-tools)），运行 `adb devices`，能看到 E1 就可以了。

到 [Releases](https://github.com/jinzongma/e1-voxa-firmware/releases/latest) 下载 `e1-voxa-firmware-<版本>-arm64.tar.gz`，然后：

```bash
tar -xzf e1-voxa-firmware-0.1.0-arm64.tar.gz
cd e1-voxa-firmware-0.1.0-arm64
./install.sh
```

电脑上接了好几台 adb 设备时，用 `ADB_SERIAL=<E1 的序列号> ./install.sh` 指定 E1。安装脚本会先核对文件，再把 e1d 装到 `/oem/e1d`、把界面装到 `/oem/e1ui`，然后切换到新界面。`/oem/e1d/config.json` 已经存在时不会被覆盖。

装好以后，在 Mac 的「系统设置 → 蓝牙」里连接「E1 触控板」。E1 屏幕上出现配对数字时，核对和 Mac 上的一致，再按 E1 最右边的按键确认。

## 恢复原厂界面

```bash
./uninstall.sh            # 回到原厂界面，保留 /oem/e1d、/oem/e1ui，以后可以直接再装
./uninstall.sh --purge    # 另外删掉 /oem/e1d、/oem/e1ui
```

录音文件和蓝牙配对资料都不会被删除。

## 已知问题

- E1 重启后，Voxa 偶尔一直写入失败（日志里是 `Writing is not permitted`）。原因是 e1d 每次开机注册蓝牙服务的顺序不固定，Mac 还在用旧的缓存。在 Mac 上忘记「E1 触控板」再重新配对可以恢复。
- 偶尔出现 Mac 显示配对成功、E1 却没存下密钥的情况，E1 重启后就要重新配对。

## 从源码编译

需要 Go 1.27 或更新的版本。

```bash
tools/e1d-build.sh             # 编译 e1d（linux/arm64 静态执行档），输出 backend/out/e1d
tools/package.sh 0.1.0         # 打出发布用的固件包，输出到 dist/
```

开发时可以直接部署到连着的 E1：`tools/e1d-deploy.sh` 部署后台，`tools/ui-deploy.sh` 部署界面（`--mock` 可以改连电脑上的 `tools/mock_backend.py`）。

测试：

```bash
(cd backend && go test ./...)
python3 -m unittest discover -s tests
tools/ui-test.sh               # 在 E1 上跑 QML 界面测试
```

界面会优先使用放在 `ui/fonts/` 下的 HarmonyOS Sans SC（Medium、Regular）字体。本仓库不附带字体；没有字体时使用 E1 自带的字体。

## 版本来源

0.1.0 来自原开发仓库的提交 `2e76461`（2026-11-25，捷径页版），也是作者的 E1 最近一次确认在运行的版本。发布包里的 e1d 就是用这个提交编译的，sha256 为 `fbde35db5db047376a11a23b91c99328d13575d2f7fdc1de8dfb597a5e026b44`。本仓库的源码和这个提交只有两处不同：测试数据里的一个 Wi-Fi 名称换成了 `Office`；设计文档放到了 `docs/e1d-design.md`。两处都不影响编译出来的程序。

## 许可

本项目以 [PolyForm Noncommercial License 1.0.0](LICENSE.md) 发布，只允许非商业用途。转发本项目的任何部分时，请同时附上许可条款和 `NOTICE` 里的 `Required Notice:` 一行。

发布的 e1d 执行档里包含第三方代码：[godbus/dbus](https://github.com/godbus/dbus)（BSD-2-Clause）和 Go 标准库（BSD-3-Clause），它们各自按原来的许可发布，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
