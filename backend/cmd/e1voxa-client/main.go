// e1voxa-client 在 Mac 上收 E1 的 Wi-Fi 推流並檢查（E1 接入 Voxa 設計 §11.3）：
// 取樣編號連續、取樣率對、解密全部成功；可以中途斷開 1 秒測續傳，也可以存成 WAV 聽音質。
//
//	go run ./cmd/e1voxa-client -addr 192.168.5.123:7710 -key <base64> -secs 60 -drop-at 20s -wav out.wav
package main

import (
	"encoding/base64"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"time"

	"e1d/internal/audio"
	"e1d/internal/stream"
)

type stats struct {
	rate, frames, samples, gaps, errors, resumes, pings, ends int
	next                                                      uint64
}

func to16(s []int32) []byte {
	b := make([]byte, 2*len(s))
	for i, v := range s {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(int16(v>>8)))
	}
	return b
}

func main() {
	addr := flag.String("addr", "", "E1 的 IP:7710")
	keyB64 := flag.String("key", "", "debug.voxaSession 回的金鑰（base64）")
	secs := flag.Int("secs", 60, "收幾秒")
	dropAt := flag.Duration("drop-at", 0, "收到這麼久時斷開 1 秒再續傳（0 = 不斷）")
	wavPath := flag.String("wav", "", "把收到的聲音存成 16 位元 WAV")
	flag.Parse()
	key, err := base64.StdEncoding.DecodeString(*keyB64)
	if err != nil || len(key) != 32 || *addr == "" {
		fmt.Fprintln(os.Stderr, "要給 -addr 和 32 位元組的 -key")
		os.Exit(2)
	}
	var st stats
	var w *audio.Writer
	start := time.Now()
	total := time.Duration(*secs) * time.Second
	dropped := false
	opener, err := stream.NewOpener(key) // 整個執行共用：重連後計數器被重設會被當成重放，算失敗
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for time.Since(start) < total {
		c, err := stream.DialWith(*addr, key, st.next, 3*time.Second, opener)
		if err != nil {
			fmt.Fprintln(os.Stderr, "連線：", err)
			os.Exit(1)
		}
		for {
			if !dropped && *dropAt > 0 && time.Since(start) >= *dropAt {
				dropped = true
				c.Close()
				fmt.Println("斷開 1 秒…")
				time.Sleep(time.Second)
				st.resumes++
				break
			}
			if time.Since(start) >= total {
				c.Close()
				break
			}
			h, pl, err := c.Next(3 * time.Second)
			if err != nil {
				st.errors++
				fmt.Fprintln(os.Stderr, "收：", err)
				c.Close()
				break
			}
			switch h.Type {
			case stream.TypeStart:
				rate, _, _, _ := stream.ParseStart(pl)
				st.rate = rate
				if st.next != 0 && h.Index != st.next {
					st.gaps++
					fmt.Printf("start 編號 %d，要 %d\n", h.Index, st.next)
				}
				st.next = h.Index
				if *wavPath != "" && w == nil {
					if w, err = audio.Create(*wavPath, audio.Format{Rate: rate, Channels: 1}); err != nil {
						fmt.Fprintln(os.Stderr, "WAV：", err)
					}
				}
			case stream.TypeAudio:
				if h.Index != st.next {
					st.gaps++
					fmt.Printf("跳號：%d，要 %d\n", h.Index, st.next)
				}
				s := stream.S24LE(pl)
				st.frames++
				st.samples += len(s)
				st.next = h.Index + uint64(len(s))
				if w != nil {
					w.Write(to16(s))
				}
			case stream.TypeEnd:
				st.ends++
			case stream.TypePing:
				st.pings++
			}
		}
	}
	if w != nil {
		w.Close()
	}
	sec := 0.0
	if st.rate > 0 {
		sec = float64(st.samples) / float64(st.rate)
	}
	fmt.Printf("取樣率 %d、%d 包聲音、%d 個取樣（%.1f 秒）、跳號 %d、錯誤 %d、續傳 %d、ping %d、end %d\n",
		st.rate, st.frames, st.samples, sec, st.gaps, st.errors, st.resumes, st.pings, st.ends)
	if st.gaps > 0 || st.errors > 0 || st.rate == 0 || st.samples == 0 {
		os.Exit(1)
	}
}
