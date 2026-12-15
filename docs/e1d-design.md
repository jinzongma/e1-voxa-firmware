# E1 設備後台（e1d）設計 · 第一期：藍牙觸控板／鍵盤 + 錄音筆核心

日期：2026-11-14
上游文件：`docs/superpowers/specs/2026-11-13-e1-ui-design.md`（下稱「UI 規格」）。本文件實作 UI 規格第 7 章的後台那一半；兩者衝突時，介面約定（§7.2–7.4）以 UI 規格為準，其餘以本文件為準。

> 文件用繁體中文書寫。設備螢幕和藍牙名稱上的字串照 UI 規格用簡體，本文件引用時原樣保留，例如「E1 触控板」「已连接」。

## 1. 目標與範圍

讓 E1 不靠電腦上的假後台就能真正使用：

- **外接模式**：Mac 在藍牙清單裡看到「E1 触控板」，配對後 E1 就是一個 BLE 觸控板加鍵盤；右鍵充當 Typeless 聽寫熱鍵。
- **錄音筆模式**：能錄音、打標記、看列表、從機身喇叭回放、調音量。

**這一期做**：後台常駐程式 e1d、UI 規格 §7 的 HTTP 介面、BLE HID（滑鼠 + 鍵盤 + 電池）、觸控手勢轉滑鼠、左右鍵、藍牙配對、錄音、列表、喇叭回放、音量、背光、馬達、電量、Wi-Fi 名稱、開機啟動。

**這一期不做（下一期）**：Wi-Fi 麥克風推流、電腦 App（虛擬麥克風、App 配對、在 App 裡改按鍵、透過藍牙設定 Wi-Fi）。所以這一期 `mic` 永遠是關閉，`conn.app` 永遠是 `none`，`pair.kind` 只會是 `bt`。

## 2. 已確定的決定

| 問題 | 決定 |
|---|---|
| 拆分順序 | 藍牙觸控板優先，錄音筆核心一起做；Wi-Fi 麥克風和電腦 App 是下一期 |
| 要支援的電腦 | 只保證 macOS |
| 右鍵（錄音鍵）在外接模式 | 直通成聽寫熱鍵：按下送按下、放開送放開。先試 Fn，macOS 不認就改送 F18 |
| 實作語言 | Go，交叉編譯成 linux/arm64 靜態執行檔；Mac 上用 Homebrew 安裝 Go |
| 輕點延遲 | 輕點延後 250ms 才送出單擊，以支援「輕點後按住拖動」 |
| 舊錄音 | 原廠 `tempUser` 資料夾裡的錄音不列出 |

## 3. 運行環境（2026-11-14 實測）

| 項目 | 實測結果 |
|---|---|
| 分區 | `/` 是 squashfs，唯讀；`/oem` 可寫，剩 43MB；`/userdata` 是 ext2，可寫；`/mnt/sdcard` 剩 25GB |
| 記憶體 | 500MB，無 swap |
| 預設播放裝置 | `default` → `softvol` → `dmix` → `hw:7,0,0`（虛擬音效卡 Loopback）。原廠程式再從虛擬卡轉到喇叭；換掉原廠程式後聲音出不來，這就是「回放沒聲音」的原因 |
| 喇叭 | `plug:real_playback`（`dshare` → `hw:0,0`，48kHz 雙聲道）。播放時 codec 驅動會自動把功放 GPIO `spk-ctl`（gpio-5）拉高，實測有聲音 |
| 麥克風 | PDM `hw:2,0`：S16/S24/S32，2–8 聲道，8k–192kHz；之前 Wi-Fi 推流用第 0 聲道、放大 4 倍、100Hz 高通，實測可用 |
| 藍牙晶片 | RTL8723DS，UART H5 接在 `/dev/ttyS4`；支援 LE |
| 藍牙軟體 | BlueZ 5.50；adapter 上有 `GattManager1` 和 `LEAdvertisingManager1`（實測）。新啟動器沒有跑原廠的 `SogouInitBT.sh`，所以開機後藍牙完全沒啟動 |
| 配對資料目錄 | `/var/lib` 在唯讀分區上，`/var/lib/bluetooth` 不存在，BlueZ 存不了配對資料 |
| 觸控 | `/dev/input/event0`，MT 協定 B，2 個 slot，座標 0–320，跟像素一一對應 |
| 按鍵 | `/dev/input/event3`：碼 2 左、3 中、4 右；電源在 `event1` 碼 7 |
| 馬達 | 往 `/proc/motor_time` 寫毫秒數，再往 `/proc/motor_vibr` 寫 1（實測會震） |
| 背光 | `/sys/class/backlight/backlight/brightness`，0–255 |
| 電量 | `/sys/class/power_supply/battery/capacity`、`status`（`Charging`／`Full`／`Discharging`） |
| Wi-Fi | `wpa_cli -i wlan0 status` 裡的 `ssid=` |
| 時間 | 系統時間靠 Wi-Fi NTP 校正（`watch_ntpd.sh`）；硬體時鐘停在 2019 年 |
| 可用工具 | `arecord`、`aplay`、`rtk_hciattach`、`bluetoothd`、`hciconfig`、`flock`、`wpa_cli`、`hwclock`；`dbus-daemon` 已在跑；busybox 沒有 `timeout`、`pkill`、`nc` |
| Mac | 沒有 Go，需要用 Homebrew 安裝 |

## 4. 架構

### 4.1 總覽

```
            ┌───────────── E1 ─────────────────────────┐
 觸控 event0 ──┬──→ Qt 介面（只負責畫面和導航）           │
 按鍵 event3 ──┤        ↑↓ HTTP 127.0.0.1:7700           │
              └──→ e1d（Go 單一執行檔）                  │
                    ├ 觸控 → 手勢 → 滑鼠報告 ────────────┼──→ BLE ──→ Mac
                    ├ 左右鍵 → 滑鼠／鍵盤報告 ───────────┤   （經 bluetoothd，D-Bus）
                    ├ 錄音 ← arecord（hw:2,0）           │
                    ├ 回放 → aplay（plug:real_playback）  │
                    └ 背光、馬達、電量、Wi-Fi 名稱、時間  │
            └──────────────────────────────────────────┘
```

e1d 和 Qt 都讀同一個觸控和按鍵裝置（evdev 允許多個讀者，雙方都不 grab）。UI 規格 §7.1 規定了誰負責哪個輸入，本文件第 6 章照做。

### 4.2 檔案位置

| 路徑 | 內容 |
|---|---|
| `/oem/e1d/e1d` | 後台執行檔 |
| `/oem/e1d/e1d-run.sh` | 守護腳本（見 §10.2） |
| `/oem/e1d/config.json` | 設定（見 §8.7），不存在就用預設值 |
| `/oem/e1d/settings.json` | 自動記住的模式和音量 |
| `/oem/e1d/tiles.json` | 捷徑頁的 12 個名字（螢幕捷徑頁設計 `2026-11-25-e1-screen-tiles-design.md` §6.2） |
| `/userdata/e1/varlib/` | 掛到 `/var/lib` 上的可寫目錄，BlueZ 的配對資料存在裡面的 `bluetooth/` |
| `/mnt/sdcard/E1/` | 錄音檔和標記檔 |
| `/tmp/e1d.log` | 日誌，超過 1MB 就把舊的改名成 `.1` |

### 4.3 程式結構

原始碼放在 repo 的 `backend/`，Go module 名稱是 `e1d`。唯一的外部依賴是 `github.com/godbus/dbus/v5`（純 Go）。

| 套件 | 職責 | 依賴硬體 | Mac 上能測 |
|---|---|---|---|
| `cmd/e1d` | 組裝各模組、處理訊號 | — | — |
| `internal/state` | 唯一的狀態物件、版本號、長輪詢等待、提示計時 | 否 | ✅ |
| `internal/api` | `/state`、`/action` 的 HTTP 處理和操作分派 | 否 | ✅ |
| `internal/config` | 讀 `config.json`、`settings.json`，補預設值 | 否 | ✅ |
| `internal/gesture` | 手勢判定、指針加速（純函式狀態機） | 否 | ✅ |
| `internal/touch` | evdev MT-B 解析成觸控幀；裝置讀取 | 讀取部分 | 解析 ✅ |
| `internal/keys` | evdev 按鍵解析；左右鍵到 HID 動作的對應 | 讀取部分 | 對應 ✅ |
| `internal/hid` | HID 報告描述元、報告編碼、移動量累積和節流 | 否 | ✅ |
| `internal/bt` | 藍牙啟動、BlueZ D-Bus（adapter、廣播、GATT、配對代理） | 是 | 只能在 E1 |
| `internal/audio` | WAV 讀寫、錄音、標記、列表、回放、音量 | `arecord`／`aplay` | 檔案和計算 ✅ |
| `internal/hw` | 背光、馬達、電量、Wi-Fi 名稱、硬體時鐘 | sysfs／proc | 用假目錄 ✅ |

模組之間只透過介面溝通：`gesture` 不知道藍牙存在，只輸出「移動、按鍵、捲動」事件；`hid` 把事件編碼成報告；`bt` 只負責把報告送出去。

## 5. 藍牙

### 5.1 啟動順序

e1d 啟動時執行。任何一步失敗都記到日誌，5 秒後從頭重試；這段期間 `conn.bt` 是 `none`，其他功能照常。

1. 如果 D-Bus 上已經有 `org.bluez`，而且 `hci0` 是 UP（例如 e1d 剛崩潰重啟），就直接沿用，跳到第 5 步。
2. 照原廠腳本重置晶片：`echo 0 > /sys/class/rfkill/rfkill0/state`，等 1 秒，再寫 1，等 1 秒；`hci_uart` 模組沒載入就 `insmod /usr/lib/modules/hci_uart.ko`。
3. 啟動 `rtk_hciattach -n -s 115200 /dev/ttyS4 rtk_h5`（e1d 的子程序），等 `hci0` 出現，最多等 15 秒；然後 `hciconfig hci0 up`。
4. 啟動 `/usr/libexec/bluetooth/bluetoothd -n -P input,hog,network`（e1d 的子程序）。關掉這三個外掛，是因為它們是「主機端」功能，E1 是被連的一方，用不到。
5. 透過 D-Bus 設定 adapter：`Alias` = 「E1 触控板」、`Powered` = true、`Pairable` = true、`PairableTimeout` = 0、`Discoverable` = false。最後一項關掉傳統藍牙的可被搜尋，Mac 只會看到 BLE 廣播，不會多出一個連不上的同名設備。
6. 註冊配對代理（§5.4）、GATT 應用（§5.3）、廣播（§5.2）。

e1d 收到 SIGTERM 時要結束 `bluetoothd` 和 `rtk_hciattach`；崩潰時它們會留下來，由第 1 步沿用。

### 5.2 廣播

| 欄位 | 值 |
|---|---|
| Type | `peripheral` |
| LocalName | 「E1 触控板」（UTF-8 12 位元組；連同旗標、UUID、外觀共 25 位元組，在 31 位元組上限內） |
| Appearance | `0x03C2`（滑鼠） |
| ServiceUUIDs | `0x1812`（HID） |

只在沒有已連線的設備時廣播；有設備連上就取消廣播，斷線後重新註冊。一次只連一台 Mac。

### 5.3 GATT 服務

| 服務 | 特徵 | UUID | 旗標 | 內容 |
|---|---|---|---|---|
| HID `0x1812` | Protocol Mode | `0x2A4E` | read, write-without-response | 固定 `0x01`（報告模式） |
| | HID Information | `0x2A4A` | read | `11 01 00 02`（HID 1.11、無國家碼、可正常連線） |
| | HID Control Point | `0x2A4C` | write-without-response | 接受寫入，不做處理 |
| | Report Map | `0x2A4B` | encrypt-read | §5.5 的描述元 |
| | Report（滑鼠） | `0x2A4D` | encrypt-read, notify | 描述元 Report Reference `0x2908` = `01 01` |
| | Report（鍵盤） | `0x2A4D` | encrypt-read, notify | Report Reference = `02 01` |
| | Report（Fn 實驗） | `0x2A4D` | encrypt-read, notify | Report Reference = `03 01` |
| 電池 `0x180F` | Battery Level | `0x2A19` | read, notify | 電量百分比 |
| 設備資訊 `0x180A` | Manufacturer Name | `0x2A29` | read | `E1` |
| | PnP ID | `0x2A50` | read | `02 6B 1D 10 0E 00 01`（USB VID 0x1D6B、PID 0x0E10、版本 1.00） |

Report Map 設成 encrypt-read，Mac 讀它時就會觸發配對。送報告的方法是對該特徵的 D-Bus 物件發出 `Value` 的 PropertiesChanged；送之前不檢查 `Notifying`，因為 BlueZ 只會把通知轉給有訂閱的一方（已配對的 Mac 回連時，BlueZ 不一定會再呼叫一次 `StartNotify`）。

**描述元一次定好，之後不改**：Mac 會快取 GATT 結構，描述元一改就得在 Mac 上移除設備再重新配對。所以 Fn 實驗用的報告 3 永遠留著，不管實驗結果如何。

### 5.4 配對

- 配對代理的能力宣告為 `DisplayYesNo`，Mac 端會走 LE Secure Connections 的數字比對。
- `RequestConfirmation(device, passkey)`：把狀態設成 `pair = {"kind":"bt", "host":<設備 Alias，沒有就用「电脑」>, "code":<6 位數字，不足補 0>}`，然後等待：
  - `pair.accept` → 回覆成功；
  - `pair.reject`、30 秒沒有操作、或 BlueZ 呼叫 `Cancel` → 回覆 `org.bluez.Error.Rejected`；
  - 無論結果如何，`pair` 都改回 null。
- `RequestAuthorization`（Mac 選了不比對數字的方式）和 `AuthorizeService`：直接同意，不顯示配對頁。
- 設備的 `Paired` 變成 true 後，把它設成 `Trusted`，並發出「已连接」提示，顯示 0.8 秒。
- 配對請求來時如果螢幕是暗的，由介面負責點亮（UI 規格 §5.5）。

### 5.5 HID 報告

報告值不含 Report ID（HOGP 由特徵區分報告）。

| 報告 | 位元組 | 欄位 |
|---|---|---|
| 1 滑鼠 | 7 | `buttons`（bit0 左、bit1 右、bit2 中）、`x` int16 LE、`y` int16 LE、`wheel` int8、`pan` int8（Consumer AC Pan） |
| 2 鍵盤 | 8 | `modifiers`（bit0–7 = E0–E7）、保留、6 個按鍵碼 |
| 3 Fn 實驗 | 1 | bit0 = Apple Vendor Top Case（page `0x00FF`）usage `0x0003`；bit1 = Consumer page usage `0x029D`；其餘補 0 |

描述元：報告 1 是 Generic Desktop／Mouse 應用集合，內含 Pointer 物理集合；X、Y 的邏輯範圍是 −32767 到 32767；wheel 和 pan 是 −127 到 127。報告 2 是 Generic Desktop／Keyboard，按鍵碼範圍 0–255，不宣告 LED 輸出報告。報告 3 是兩個 1 位元的變數欄位加 6 位元填充。

**送出節奏**
- 指針移動量累積起來，每 15ms 檢查一次，有非零的量才送；單次超過 int16 的部分留到下一次送。
- 按鍵狀態一改變就立刻送：先送出累積中的移動，再送按鍵。
- 捲動同理，單次限制在 ±127，超出的留到下一次。

### 5.6 連線狀態

- `conn.bt`：有**已配對**的設備連線中時是 `connected`（只連線、還沒配對完成的不算）；沒有連線但 BlueZ 裡有配對過的設備時是 `paired`；兩者都沒有時是 `none`。
- `conn.btHost`：連線中或配對過的設備名稱；Alias 是空的、或只是位址（BlueZ 對沒有名字的設備會用 `XX-XX-XX-XX-XX-XX` 當 Alias）時用「电脑」；沒有設備就是空字串。
- 從 `connected` 變成其他狀態時，發出「蓝牙已断开」提示，並送出「全部放開」（如果還連著的話）。
- 監聽 `Device1` 的 PropertiesChanged（`Connected`、`Paired`）和 `InterfacesAdded`／`InterfacesRemoved` 來更新狀態。

### 5.7 Fn 實驗（藍牙打通後的第一個驗證）

macOS 不一定接受非 Apple 設備送來的 Fn。實驗步驟：

1. 用除錯操作 `debug.key {"usage": <候選>, "holdMs": 2000}`，依序送三個候選：`fn`（報告 3 bit0）、`globe`（報告 3 bit1）、`f18`（鍵盤 usage `0x6D`）。
2. 每個候選都看 Typeless 有沒有開始聽寫（Typeless 維持原本的 Fn 熱鍵設定；測 F18 前先把 Typeless 的熱鍵改成 F18）。
3. 把第一個有效的候選寫進 `config.json` 的預設右鍵，結果記到驗收文件。三個都無效就停下來回報。

不會假冒 Apple 的廠商編號。如果 Fn 只對 Apple 設備有效，就接受改用 F18。

## 6. 觸控與按鍵

### 6.1 什麼時候送給 Mac

下面四個條件同時成立，觸控和左右鍵才會變成 HID 報告：

1. 後台自己的 `mode` 是 `external`（UI 規格 §7.4：切換過渡期間以後台的 `mode` 為準）；
2. `conn.bt` 是 `connected`；
3. 沒有浮層，也就是最後一次 `ui.overlay` 的 `open` 是 false，或還沒收到過；
4. 不是喚醒的那一下（§6.4）。

任一條件從成立變成不成立時：手勢狀態機重置、送出「全部放開」（滑鼠按鍵和鍵盤按鍵都放開），之後的輸入直接丟掉，直到條件再次成立而且所有手指都已抬起。

### 6.2 觸控解碼

- 依 MT-B 協定追蹤 `ABS_MT_SLOT`、`ABS_MT_TRACKING_ID`（−1 表示抬起）、`ABS_MT_POSITION_X/Y`。
- 每個 `SYN_REPORT` 產生一幀：`{時間（取事件時間戳）, 觸點列表[{id, x, y}]}`。
- 座標直接當像素用（範圍 0–320），圓心是 (160, 160)。

### 6.3 手勢判定

參數全部來自 UI 規格 §5.1、§6；設定檔可改的會標示出來。

**區域**：用觸控起點判定，離圓心 ≤ 100 是內圈，> 100 是外圈（包含四個角）。

| 手勢 | 判定 | 送出 |
|---|---|---|
| 邊緣觀望 | 起點 y < 24（頂部）、x < 24 或 x > 296（左右邊條，螢幕捷徑頁設計 §6.1） | 先等 250ms，什麼都不送。期間如果介面開了浮層，這次觸控作廢（§6.1）；否則 250ms 後照起點區域處理，並以當下位置作為新的起點 |
| 單指移動 | 起點在內圈，離起點的總位移超過 8px 才開始 | 每幀位移 × g(v) × `pointerSpeed`，四捨五入後的小數留到下一幀。手指滑出內圈仍繼續追蹤，直到抬起 |
| 輕點 | 按下到抬起不到 200ms，總位移不到 8px | 先記為「待定輕點」。抬起後 250ms 內沒有新的觸控，才送出左鍵單擊（按下加放開） |
| 雙擊 | 待定輕點期間又來一次輕點 | 第二次抬起時立刻連送兩次單擊 |
| 輕點後拖動 | 待定輕點期間再次按下，位移超過 8px | 送出左鍵按下，接著照單指移動送位移；抬起時送左鍵放開。待定的那次單擊不送 |
| 雙指輕點 | 兩指都落下後，兩指都在 250ms 內抬起，各自位移不到 8px | 右鍵單擊 |
| 雙指捲動 | 兩指離各自起點的位移都超過 8px，而且方向相同（位移向量內積 > 0） | 兩指平均位移每 `twoFingerStepPx`（預設 10）像素捲一格：垂直走 `wheel`，水平走 `pan` |
| 外圈畫圈 | 起點在外圈 | 用觸點相對圓心的角度變化計算：每 15° 一格；倍率 m = 1 + 2 × clamp((ω − 3) / 9, 0, 1)，ω 是每 60Hz 幀轉過的度數，所以 m 在 1–3 之間 |

**加速**：v = 這一幀的位移長度 ÷（距上一幀的時間 ÷ 16.67ms），也就是換算成「像素／60Hz 幀」；g(v) = 1.5 + 4.5 × clamp((v − 1) / 9, 0, 1)。

**捲動方向**（以使用者看到的結果定義，驗收時在 Mac 上核對）：在 macOS 預設的「自然捲動」開啟時，雙指捲動的內容跟著手指走，跟 Mac 觸控板一樣；外圈順時針是往下捲（看到下方的內容）。`scrollInvert`、`ringInvert` 可以各自反轉。

**第二指出現時**：單指移動停止，未送出的小數丟掉；如果單指已經進入拖動，先送左鍵放開。雙指手勢結束後，要所有手指都抬起才開始下一個手勢。

### 6.4 按鍵

- 讀 `event3`：碼 2 是左、碼 4 是右；值 1 是按下、0 是放開、2（自動重複）忽略。中鍵（碼 3）和電源鍵歸介面處理，後台不理會。
- 只在 §6.1 的條件成立時處理。左右鍵都是**直通**：按下送出對應動作的按下，放開送出放開。

| 鍵 | 預設動作 | 顯示名（`keys`） |
|---|---|---|
| 左 | 滑鼠右鍵 | 「右键」 |
| 右 | Fn 實驗的結果（`fn`、`globe` 或 `f18`） | 「听写」 |

**喚醒的那一下**：螢幕亮度（最後一次 `screen.brightness` 的值）是 0 時：
- 左鍵或右鍵按下 → 這次按下和對應的放開都不送；
- 觸控落下 → 從這一幀到所有手指抬起為止都不送。

點亮螢幕由介面負責，介面也會收到同一個事件。

## 7. 錄音與回放

### 7.1 錄音

**管線**：`arecord -q -D hw:2,0 -c 8 -f S32_LE -r <recRate> -t raw` 的標準輸出用管道接到 e1d → 取第 `micChannel` 聲道（預設 0）→ 乘以 `micGain`（預設 4）→ 二階 Butterworth 高通，截止頻率 `highpassHz`（預設 100）→ 轉成 S16，超出範圍的值壓在上下限 → 寫入 WAV。

**檔案**
- 格式：PCM 16 位元、單聲道、`recRate`（預設 48000，可設 16000）。
- 檔名：`/mnt/sdcard/E1/YYYYMMDD-HHMMSS.wav`，用開始錄音時的時間；同一秒已有檔案就加 `-2`、`-3`。資料夾不存在就建立。
- 標記：同名 `.json`，內容是 `{"marks":[12.5,300.1]}`（秒，保留 1 位小數）。每打一個標記就用「寫暫存檔再改名」的方式整個重寫。
- 每 5 秒把 WAV 檔頭的長度欄位更新成目前的長度並 fsync；停止時再更新一次並 fsync。

**狀態**
- `rec.start`：只在 `idle` 時有效。先停掉回放，再啟動 `arecord`，狀態改成 `recording`，`elapsed` 和 `marks` 歸零。
- `rec.pause`／`rec.resume`：`arecord` 不停，暫停期間讀到的資料直接丟掉，`elapsed` 不增加。
- `rec.mark`：`recording` 或 `paused` 時有效，記下目前的 `elapsed`。
- `rec.stop`：`recording` 或 `paused` 時有效。結束 `arecord`、寫完檔頭和標記、狀態回到 `idle`，發出「已保存」提示。
- `elapsed` = 已寫入的取樣數 ÷ 取樣率。

**自動停止並保存**

| 情況 | 檢查頻率 | 處理 | 提示 | 緊急 |
|---|---|---|---|---|
| 剩餘空間不到 1 小時 | 錄音中每 5 秒 | 每段錄音只提示一次 | 存储快满了 | 是 |
| 剩餘空間不到 30 秒 | 錄音中每 5 秒 | 停止並保存 | 存储已满，录音已保存 | 是 |
| 電量從 ≥10% 降到 <10% | 每 30 秒 | 提示一次 | 电量低 | 是 |
| 電量 <3% 且正在錄音 | 每 30 秒 | 停止並保存 | 电量低，录音已保存 | 是 |
| `arecord` 意外結束 | 立即 | 保存已錄的部分 | 录音出错，已保存 | 否 |

`rec.freeHours` = `/mnt/sdcard` 剩餘空間 ÷（`recRate` × 2 × 3600），取整數；開機時算一次，之後每 60 秒或停止錄音時重算。

### 7.2 列表

- `list` 掃描 `/mnt/sdcard/E1/*.wav`，依檔名由新到舊排序。
- `dur` =（檔案大小 − 44）÷（取樣率 × 聲道數 × 2），取整數秒。用檔案大小而不是檔頭，所以斷電時最後那幾秒也算得到。
- `marks` = 同名 `.json` 裡的標記數，檔案不存在或壞掉就算 0。
- 檔頭不是 PCM 16 位元的 WAV 就跳過。

### 7.3 回放

**管線**：e1d 讀 WAV → 乘以音量增益 → 單聲道複製成雙聲道 → 寫入 `aplay -q -D plug:real_playback -t raw -f S16_LE -c 2 -r <檔案取樣率>` 的 stdin。

**節奏**：每次寫 20ms 的資料，而且最多比實際時間超前 100ms。所以調音量、暫停、跳轉都能在大約 0.1 秒內生效。

**位置**：`pos` = 這次開始播放的位置 + 開始播放後經過的實際時間，上限是已寫出的資料長度。

| 操作 | 行為 |
|---|---|
| `player.open {file}` | 找不到檔案回 `{"ok":false,"error":"no such file"}`；格式不支援回 `"unsupported"`。成功就停掉原本的播放，設定 `player = {file, state:"playing", pos:0, dur, marks}` 並從頭播放 |
| `player.play` | 已經在播放就什麼都不做；否則從 `pos` 啟動 `aplay`，`pos` 已經到結尾就從 0 開始 |
| `player.pause` | 結束 `aplay`，`pos` 停在當下 |
| `player.seek {pos}` | 限制在 0 到 `dur` 之間；播放中就從新位置重開 `aplay` |
| `player.prevMark` | 跳到 `pos − 1` 秒以前的最後一個標記；沒有就後退 10 秒（最少到 0） |
| 播到結尾 | 等 `aplay` 播完，狀態改成 `paused`，`pos = dur` |

- **音量**：`volume` = 0 是靜音；其他值的增益是 10^(−40 × (1 − volume) ÷ 20)，也就是 −40dB 到 0dB，跟原廠的 softvol 一樣。預設 0.6。
- **會停掉回放的情況**：`rec.start`、`setMode` 切到外接、`player.open` 另一個檔案。切到外接時 `player` 保留，狀態改成 `paused`。

### 7.4 更新頻率

錄音或播放進行中，每秒更新 10 次 `rec.elapsed` 或 `player.pos`（值有變就加版本號）。

## 8. 狀態與介面

### 8.1 狀態

照 UI 規格 §7.2，多一個 `toastUrgent`。這一期各欄位的實際值：

```json
{
  "v": 1731586822,
  "mode": "external",
  "mic": {"state": "off", "level": 0, "elapsed": 0},
  "rec": {"state": "idle", "elapsed": 0, "marks": 0, "freeHours": 186},
  "player": null,
  "conn": {"bt": "connected", "btHost": "MacBook Pro", "app": "none", "appHost": "", "wifi": "Xiaomi"},
  "pair": null,
  "battery": {"pct": 51, "charging": false},
  "volume": 0.6,
  "keys": {"left": "右键", "right": "听写"},
  "toast": null,
  "toastUrgent": false
}
```

- `battery.charging` 在 `status` 是 `Charging` 或 `Full` 時為 true。
- `conn.wifi` 沒連 Wi-Fi 時是空字串。
- `keys` 來自 `config.json` 裡左右鍵的 `label`。

### 8.2 版本號

- 開機時 `v` = 目前的 Unix 秒數。這樣後台重啟後，版本號不會碰巧跟介面手上的舊值相同。
- 所有修改都在同一把鎖裡進行。修改後把狀態序列化，跟上一次的結果比較，不同才 `v` + 1 並喚醒所有等待中的長輪詢。所以沒起作用的操作和只有副作用的操作（`ui.overlay`、`screen.brightness`、`haptic.tick`、`list`、`debug.*`）自然不會加版本號，符合 UI 規格 §7.4。

### 8.3 HTTP

- 只聽 `127.0.0.1:7700`。
- `GET /state?since=<v>`：`since` 等於目前的 `v` 時最多掛 1 秒，期間版本號變了就立刻回；其他情況（包括沒帶 `since`）立刻回目前的狀態。回應是 `application/json`。
- `POST /action`：請求體是 `{"do":"<名稱>", ...參數}`，回應是 `{"ok":true|false, ...}`，失敗時帶 `error`。JSON 解析失敗、或必要參數缺少或型別錯誤（例如 `setVolume` 沒有數字的 `value`）回 `"bad request"`；不認得的名稱回 `"unknown action"`。

### 8.4 操作

| 名稱 | 行為 | 失敗時的 `error` |
|---|---|---|
| `setMode {mode}` | `mode` 必須是 `external` 或 `recorder`。錄音中或暫停中拒絕。切到外接時暫停回放；切換時送出「全部放開」並重置手勢；`mic` 歸零 | `bad mode`、`recording` |
| `setVolume {value}` | 限制在 0–1 | — |
| `rec.*` | 見 §7.1；狀態不符時回 ok:true 但什麼都不做 | `start failed`（`rec.start` 開不了檔案或 `arecord` 時） |
| `player.*` | 見 §7.3 | `no such file`、`unsupported` |
| `list` | 見 §7.2，回 `{"ok":true,"items":[...]}` | — |
| `pair.accept`／`pair.reject` | 見 §5.4；沒有配對請求時什麼都不做 | — |
| `power.off`／`power.reboot` | 錄音中先停止並保存（發出「已保存」）；送出「全部放開」；`sync`；1 秒後執行 `poweroff`／`reboot` | — |
| `ui.overlay {open}` | 更新 §6.1 第 3 個條件 | — |
| `screen.brightness {value}` | 限制在 0–255 後寫入背光，並記住，供 §6.4 判斷 | — |
| `haptic.tick` | 馬達震 40ms；寫入失敗就忽略 | — |
| `tile.run {page, index}` | 外接模式、Voxa 會話有效、那格名字不是空的：送 `tile` 事件給 Voxa（螢幕捷徑頁設計 §5.2、§6.3） | `invalid`、`mode`、`session`、`empty` |
| `debug.key {usage, holdMs}` | Fn 實驗用：按下 `usage`，`holdMs` 毫秒後放開。藍牙沒連上時回失敗 | `not connected`、`bad usage` |

### 8.5 提示

- 設定提示時同時設定 `toast`、`toastUrgent` 和到期時間；新的提示直接蓋掉舊的。
- 預設顯示 3 秒，「已连接」0.8 秒。到期後 `toast` 改回 null、`toastUrgent` 改回 false（這也算狀態改變）。
- 緊急提示只有 §7.1 表格裡標「是」的四條。

### 8.6 記住的設定

`mode` 和 `volume` 改變後 1 秒寫入 `/oem/e1d/settings.json`（寫暫存檔再改名）。開機時讀回；檔案不存在或壞掉就用 `external` 和 0.6。

### 8.7 設定檔 `config.json`

```json
{
  "keys": {
    "left":  {"label": "右键", "type": "mouse", "button": "right"},
    "right": {"label": "听写", "type": "key", "usage": "fn", "mods": []}
  },
  "pointerSpeed": 1.0,
  "scrollInvert": false,
  "ringInvert": false,
  "twoFingerStepPx": 10,
  "recRate": 48000,
  "micChannel": 0,
  "micGain": 4,
  "highpassHz": 100
}
```

- `type: "mouse"` 的 `button` 可以是 `left`、`right`、`middle`。
- `type: "key"` 的 `usage` 可以是 `fn`、`globe`、`f1`–`f24`、`a`–`z`、`0`–`9`、`space`、`enter`、`esc`、`tab`；`mods` 可以包含 `ctrl`、`shift`、`alt`、`cmd`（左側）和 `ralt`（右 Option）。
- 上面的值就是程式內建的預設值；Fn 實驗之後，`right.usage` 的預設值改成實驗結果。
- 檔案缺欄位就補預設值；整個檔案壞掉就全部用預設值，並記到日誌。設定只在啟動時讀取。

## 9. 硬體

| 項目 | 做法 | 頻率 |
|---|---|---|
| 背光 | 寫入 `/sys/class/backlight/backlight/brightness` | 收到 `screen.brightness` 時 |
| 馬達 | 往 `/proc/motor_time` 寫 `40`，再往 `/proc/motor_vibr` 寫 `1` | 收到 `haptic.tick` 時 |
| 電量 | 讀 `capacity` 和 `status`；有變化就更新狀態和藍牙電池特徵 | 每 30 秒 |
| Wi-Fi 名稱 | `wpa_cli -i wlan0 status` 裡的 `ssid=` | 每 30 秒 |
| 硬體時鐘 | 系統時間的年份 ≥ 2026 時執行 `hwclock -w`，讓下次沒網路開機時的時間仍然大致正確 | 啟動後一次，之後每小時 |

所有 sysfs／proc 路徑都集中定義成可替換的根目錄，測試時指向假目錄。

## 10. 啟動、部署、恢復原廠

### 10.1 啟動腳本（修改 `device/ui-launcher.sh`，安裝成 `/oem/SogouLunch.sh`）

- 啟動 qmlscene 之前，先執行 `/oem/e1d/e1d-run.sh start`。這個指令會立刻返回，守護迴圈在背景跑。
- 回退原廠介面的那一段（連續崩潰 3 次）在 `exec` 原廠程式之前，先執行 `/oem/e1d/e1d-run.sh stop`，避免原廠程式跟 e1d 搶音訊和藍牙。

這樣就回答了 UI 規格 §9「不改系統分區怎麼替換原廠程式」：沿用現有的 `/oem/SogouLunch.sh` 掛鉤，系統分區一個字都不改。

### 10.2 守護腳本 `e1d-run.sh`

- `start`：用 `flock -n /tmp/e1d.lock` 保證只有一份守護迴圈。迴圈內容：準備 `/var/lib`（見下）→ 執行 `/oem/e1d/e1d` → 結束後等 1 秒再重啟。守護迴圈的 PID 寫在 `/tmp/e1d-run.pid`。
- `stop`：結束守護迴圈和 e1d（e1d 收到 SIGTERM 時會自己結束 `bluetoothd`、`rtk_hciattach`、`arecord`、`aplay`），保險起見再 `killall bluetoothd rtk_hciattach`。
- **準備 `/var/lib`**：`/userdata/e1/varlib` 不存在就建立它，內容包括：從 `/var/lib/alsa` 複製過來的 `alsa/`、符號連結 `dbus → /tmp/dbus`、符號連結 `misc → /tmp`、空目錄 `bluetooth/`（權限 700）。然後如果 `/proc/mounts` 裡還沒有 `/var/lib`，就 `mount --bind /userdata/e1/varlib /var/lib`。

介面崩潰重開時，啟動腳本會再呼叫一次 `start`，但 `flock` 會讓它直接返回，不會重複啟動後台。

### 10.3 工具腳本（放在 repo 的 `tools/`）

| 腳本 | 作用 |
|---|---|
| `e1d-build.sh` | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"`，輸出 `backend/out/e1d` |
| `e1d-deploy.sh` | 建置後用 adb 推送 `e1d`、`e1d-run.sh`、新的啟動腳本；`config.json` 只在設備上不存在時才推；最後重啟守護迴圈 |
| `ui-deploy.sh` | 預設的後台位址改成 `http://127.0.0.1:7700`（真後台）；`--backend URL` 照舊可以指向 Mac 上的假後台 |
| `ui-restore.sh` | 除了刪掉 `/oem/SogouLunch.sh`，也執行 `e1d-run.sh stop` |

恢復原廠的方式不變：刪掉 `/oem/SogouLunch.sh`，下次開機就是原廠介面，e1d 不會啟動。

### 10.4 介面要配合改的地方

只有兩處：
1. `App.qml` 把狀態裡的 `toastUrgent` 接到 `Toast` 的 `urgent` 屬性（UI 規格 §7.4 留到這一期）。
2. 假後台 `tools/mock_backend.py` 補上 `toastUrgent` 欄位，保持兩個後台的狀態格式一致。

### 10.5 資源預算

- 執行檔大約 8MB（`/oem` 剩 43MB）。
- 常駐記憶體低於 30MB。
- 觸控持續輸入時、錄音時，e1d 的 CPU 用量都低於 10%（用 `top` 量）。

## 11. 錯誤處理與日誌

- **各自降級**：藍牙、音訊、硬體三塊各自處理錯誤，一塊失敗不影響其他塊。HTTP 介面永遠可用。
- **子程序**：`rtk_hciattach`、`bluetoothd` 意外結束時，走 §5.1 從頭重試；`arecord` 見 §7.1；`aplay` 意外結束時，回放狀態改成 `paused`。
- **不卡鍵**：藍牙斷線、切換模式、浮層打開、e1d 收到 SIGTERM 時，都先送出「全部放開」。
- **不崩潰**：每個背景 goroutine 都有 recover，攔到 panic 就記日誌並重啟那個模組；真的崩潰了，由守護腳本在 1 秒後重啟。
- **日誌**：一行一件事，格式是「時間 模組 訊息」。啟動、藍牙狀態變化、配對、每個 `/action`（`debug.*` 除外的參數照記）、錄音開始和結束、錯誤都要記。

## 12. 測試與驗收

### 12.1 Mac 上的 Go 單元測試（`cd backend && go test ./...`）

- `gesture`：§6.3 表格的每一行至少一個案例，用合成的觸控幀和時間，包括：剛好 8px、剛好 200ms 和 250ms 的邊界、待定輕點的三種結局（逾時單擊、雙擊、拖動）、第二指出現、頂部觀望、外圈角度跨越 ±180°、加速曲線的端點。
- `hid`：描述元的位元組跟預期值一致；報告編碼；移動量累積、int16 溢出時留到下一次、捲動限制在 ±127。
- `state`、`api`：版本號規則（沒起作用的操作不加版本號）、長輪詢的三種情況、提示到期、每個操作的回應。
- `audio`：WAV 寫入後讀回、檔頭定期更新、用檔案大小算時長、標記檔、列表排序、音量曲線、`prevMark`、高通濾波器的頻率響應（100Hz 處約 −3dB）。
- `config`：缺欄位、壞檔案、未知的 usage。
- `keys`：直通、喚醒那一下被吞掉、只在條件成立時處理。
- `hw`：用假目錄測背光、馬達、電量、Wi-Fi 名稱解析。

### 12.2 介面契約測試

把 `tests/test_mock_backend.py` 裡跟介面約定有關的測試抽成 `tests/test_backend_contract.py`，用環境變數 `E1_BACKEND_URL` 指定要測哪個後台：
- 沒有設定時，自己啟動假後台來測（現在就有的行為）；
- 設定成 `http://127.0.0.1:7700` 並先執行 `adb forward tcp:7700 tcp:7700`，就是測真後台。

模擬用的 `sim.*` 操作只在假後台上測。

### 12.3 E1 上的整合測試（`tools/e1d-itest.sh`）

用 adb 在設備上執行，透過 HTTP 介面操作：
1. 錄 5 秒並打 1 個標記：檔案存在、檔頭是 48kHz 單聲道 16 位元、時長 5±0.3 秒、`.json` 裡有 1 個標記。
2. 播放這個檔案：播放中 `spk-ctl`（gpio-5）是高電位，暫停後變回低電位。
3. `screen.brightness 100` 之後背光值是 100；`haptic.tick` 回 `ok:true`（`/proc/motor_*` 讀回來永遠是 0，有沒有震由人感覺確認）。
4. 藍牙啟動完成後（日誌出現 `bt ready`），`hciconfig hci0` 顯示 `UP RUNNING`，`bluetoothctl show` 的 Alias 是「E1 触控板」；`/state` 的 `conn.wifi` 等於 `wpa_cli status` 裡的 SSID。

### 12.4 手動驗收（在你的 Mac 上）

| # | 項目 |
|---|---|
| 1 | 系統設定 → 藍牙裡看得到「E1 触控板」；點連接後，E1 顯示 6 位數字（或 Mac 直接配對成功），按右鍵確認後顯示「已连接」 |
| 2 | 指針移動有加速；滑出內圈仍跟手；輕點是單擊、連點兩下是雙擊、輕點後按住能拖動視窗 |
| 3 | 雙指輕點是右鍵；雙指上下左右捲動的方向符合 §6.3；外圈順時針往下捲，轉快捲得快 |
| 4 | 左鍵是滑鼠右鍵；右鍵按住時 Typeless 開始聽寫，放開時結束 |
| 5 | 打開下拉選單、配對頁、電源選單、切換模式時，指針不會動 |
| 6 | 螢幕熄滅時，第一下按鍵或觸控只點亮螢幕 |
| 7 | 重開 E1 之後，Mac 自動回連；Mac 的藍牙選單看得到 E1 的電量 |
| 8 | 錄音 1 分鐘並打 2 個標記；列表顯示正確的時長和標記數；從喇叭回放；調音量、拖進度、跳到上一個標記都正常 |
| 9 | 錄音 20 秒後執行 `adb shell reboot -f` 模擬突然斷電；重開後錄音檔還在、能播放，最多少最後 5 秒 |
| 10 | 觸控持續輸入時、錄音時，`top` 裡 e1d 的 CPU 用量都低於 10% |

結果記到 `docs/superpowers/plans/2026-11-14-e1-backend-acceptance.md`，包括 Fn 實驗的結果。

## 13. 風險

| 風險 | 影響 | 應對 |
|---|---|---|
| macOS 對 BLE 鍵鼠選擇不比對數字的配對方式 | E1 不顯示配對碼 | 可接受，§5.4 已處理 |
| macOS 不接受非 Apple 設備的 Fn | 右鍵不能直接觸發 Typeless 的 Fn 熱鍵 | 改送 F18，把 Typeless 的熱鍵改成 F18（§5.7） |
| Mac 快取 GATT 結構 | 描述元改了要重新配對 | 描述元一次定好，包含報告 3（§5.3） |
| 藍牙和 Wi-Fi 共用 2.4GHz 天線 | 指針偶爾頓一下 | 15ms 節流；如果實測明顯，再研究連線參數 |
| 喇叭功放開關時有「啵」聲 | 暫停和拖進度時有雜音 | 改成 `aplay` 一直開著，暫停時餵靜音 |
| 沒網路又沒電導致硬體時鐘也失準 | 錄音檔名的日期錯誤 | §9 定期寫回硬體時鐘；檔名只用來排序和顯示，日期錯不影響播放 |
| 觸控晶片只有 2 個 slot | 不能做三指手勢 | UI 規格已排除三指手勢 |
| `real_playback` 被其他程式佔用 | 回放失敗 | 新系統裡沒有其他程式用它；失敗時回放狀態改成 `paused` 並記日誌 |

## 14. 下一期

- Wi-Fi 麥克風推流和電腦 App：虛擬麥克風、App 配對（`pair.kind = "app"`）、`mic` 的 on／ptt 語意和電平、在 App 裡改左右鍵和指針速度（透過藍牙寫入 `config.json` 再讓 e1d 重新載入）、透過藍牙設定 Wi-Fi。
- 屆時右鍵改回 UI 規格 §5.1 的「麥克風」語意（短按開關、長按按住說話、按下和放開時可另送快捷鍵），本期的直通行為變成其中「另送快捷鍵」的特例。
