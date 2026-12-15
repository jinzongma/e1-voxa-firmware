// e1d 是 E1 的設備後台（設計文件 docs/e1d-design.md）。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"e1d/internal/api"
	"e1d/internal/audio"
	"e1d/internal/bt"
	"e1d/internal/config"
	"e1d/internal/core"
	"e1d/internal/evdev"
	"e1d/internal/hid"
	"e1d/internal/hw"
	"e1d/internal/keys"
	"e1d/internal/logx"
	"e1d/internal/state"
	"e1d/internal/stream"
	"e1d/internal/tiles"
	"e1d/internal/touch"
	"e1d/internal/wifi"
)

const (
	cfgPath      = "/oem/e1d/config.json"
	settingsPath = "/oem/e1d/settings.json"
	tilesPath    = "/oem/e1d/tiles.json"
	logPath      = "/tmp/e1d.log"
	recDir       = "/mnt/sdcard/E1"
	listenAddr   = "127.0.0.1:7700"
	audioAddr    = "0.0.0.0:7710"
	btName       = "E1 触控板"
	touchDev     = "/dev/input/event0"
	keyDev       = "/dev/input/event3"
)

var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "印出版本後結束")
	flag.Parse()
	if *showVersion {
		fmt.Println("e1d", version)
		return
	}
	// E1 重開機後 adbd 是 udev 帶起來的，環境裡沒有 PATH；經 adb 啟動的 e1d 會找不到 rtk_hciattach 等指令
	if os.Getenv("PATH") == "" {
		os.Setenv("PATH", "/sbin:/usr/sbin:/bin:/usr/bin")
	}

	if w, err := logx.Open(logPath, 1<<20); err == nil {
		log.SetOutput(w)
	}
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	logf := func(format string, args ...any) { log.Printf(format, args...) }
	logf("main: 啟動 e1d %s", version)

	cfg, err := config.Load(cfgPath)
	if err != nil {
		logf("%v", err)
	}
	tl, err := tiles.Load(tilesPath)
	if err != nil {
		logf("%v，12 格當成空的", err)
	}
	settings := config.LoadSettings(settingsPath)
	saver := config.NewSaver(settingsPath, time.Second, func(err error) { logf("settings: %v", err) })

	// 先佔住埠：已經有一份 e1d 在跑時直接結束（e1d-run.sh 的 flock 是第一道保險，這是第二道）
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		logf("main: 無法監聽 %s：%v", listenAddr, err)
		os.Exit(1)
	}

	store := state.New(core.InitialState(cfg, settings, time.Now()))
	lib := audio.Library{Dir: recDir}
	wm := wifi.NewManager(wifi.Exec, logf)
	streamer := stream.New(audio.ArecordCaptureLowLatency, core.StreamConfig(cfg), logf)

	var c *core.Core // 下面的回呼只會在 c 建好、各模組開始跑之後才被呼叫
	btsvc := bt.New(bt.Options{
		Name: btName,
		Logf: logf,
		Events: bt.Events{
			Conn: func(st, host string) { c.OnBTConn(st, host) },
			Pair: func(r *bt.PairRequest) {
				if r == nil {
					c.OnBTPair(nil, "", "") // 不能把 nil 的 *bt.PairRequest 直接當介面傳，那會變成非 nil 的介面
				} else {
					c.OnBTPair(r, r.Host, r.Code)
				}
			},
			Paired: func(host string) { c.OnBTPaired(host) },
		},
		Voxa: bt.VoxaHandlers{
			Info:       func() []byte { return c.VoxaInfo() },
			Config:     func() []byte { return c.VoxaConfig() },
			Wifi:       func() []byte { return c.VoxaWifi() },
			Cmd:        func(b []byte) error { return c.OnVoxaCmd(b) },
			Subscribed: func(on bool) { c.OnVoxaSubscribe(on) },
		},
	})
	out := hid.NewOut(btsvc)
	rec := audio.NewRecorder(audio.ArecordCapture, lib,
		audio.RecorderConfig{Rate: cfg.RecRate, Channel: cfg.MicChannel, Gain: cfg.MicGain, HighpassHz: cfg.HighpassHz},
		func(file string, err error) { c.OnRecError(file, err) })
	player := audio.NewPlayer(audio.AplaySink, func() { c.SyncAudio() })
	c = core.New(core.Deps{
		Store: store, Cfg: cfg, HW: hw.New("/"), Rec: rec, Player: player, Lib: lib, HID: out,
		SaveSettings: saver.Save, Power: power, OnBattery: btsvc.SetBattery, Now: time.Now, Logf: logf,
		Stream: streamer, Wifi: wm, Voxa: btsvc, Version: version,
		SaveConfig: func(n config.Config) error { return config.Save(cfgPath, n) },
		Tiles:      tl, SaveTiles: func(t tiles.Tiles) error { return tiles.Save(tilesPath, t) },
	}, settings)
	streamer.OnLevel = func(peak, elapsed float64) { c.OnMicLevel(peak, elapsed) }

	ctx, cancel := context.WithCancel(context.Background())
	logx.Go("bt", func() { btsvc.Run(ctx) })
	logx.Go("hid", func() { out.Run(ctx, 15*time.Millisecond) })
	logx.Go("core", func() { c.Run(ctx) })
	logx.Go("touch", func() {
		var p touch.Parser
		evdev.Loop(ctx, touchDev, func(ev evdev.Event) {
			if f, ok := p.Feed(ev); ok {
				f.T = c.Clock()
				c.OnTouch(f)
			}
		}, logf)
	})
	logx.Go("keys", func() {
		evdev.Loop(ctx, keyDev, func(ev evdev.Event) {
			if e, ok := keys.Parse(ev); ok {
				c.OnKey(e)
			}
		}, logf)
	})
	if aln, err := net.Listen("tcp", audioAddr); err != nil {
		logf("main: 無法監聽 %s：%v（沒有聲音推流）", audioAddr, err)
	} else {
		logx.Go("stream", func() { streamer.Serve(ctx, aln) })
	}
	if cfg.WifiEnabled {
		logx.Go("wifi", func() { wm.Run(ctx, 5*time.Second, c.OnWifi) })
	} else {
		logf("main: wifiEnabled 為 false，不啟動 Wi-Fi")
	}
	srv := &http.Server{Handler: api.Handler(store, c)}
	logx.Go("http", func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logf("http: %v", err)
		}
	})

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	logf("main: 收到 %v，結束", <-sig)
	c.Shutdown()
	saver.Flush()
	btsvc.Stop()
	cancel()
	srv.Close()
}

// power 在關機或重啟前先把檔案系統寫回，等 1 秒讓介面顯示「已保存」（設計文件 §8.4）。
func power(cmd string) {
	syscall.Sync()
	time.Sleep(time.Second)
	if err := exec.Command(cmd).Run(); err != nil {
		log.Printf("power: %s：%v", cmd, err)
	}
}
