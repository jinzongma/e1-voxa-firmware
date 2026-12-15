#!/usr/bin/env bash
# E1 接入 Voxa 的真機整合測試（設計 §11.3）。E1 接著 USB，Mac 和 E1 在同一個 Wi-Fi，e1d 是 feat/e1d-voxa 的版本。
# 跑之前先結束 Voxa（或在 Voxa 裡切到別的遙控器）：除錯會話會取代 Voxa 的會話。
# 用法：tools/e1d-voxa-itest.sh [推流秒數，預設 60]
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
secs="${1:-60}"
tmp="${TMPDIR:-/tmp}"
ADB=(adb); [ -n "${ADB_SERIAL:-}" ] && ADB=(adb -s "$ADB_SERIAL")
sh_() { "${ADB[@]}" shell "$*" 2>&1 | tr -d '\r'; }
"${ADB[@]}" forward tcp:17700 tcp:7700 >/dev/null
act() { curl -s -X POST -d "$1" http://127.0.0.1:17700/action; }
# 不管怎麼結束（失敗、Ctrl-C）都把除錯會話關掉，免得左右鍵一直送給不存在的 Voxa（最終審查 I3）
relay=""
cleanup() { act '{"do":"debug.voxaMic","state":"off"}' >/dev/null 2>&1 || true; act '{"do":"debug.voxaSession","end":true}' >/dev/null 2>&1 || true; [ -n "$relay" ] && kill "$relay" 2>/dev/null || true; }
trap cleanup EXIT
field() { python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }
pass=0; fail=0
ok() { echo "✅ $*"; pass=$((pass + 1)); }
bad() { echo "❌ $*"; fail=$((fail + 1)); }

echo "== 建置收流程式"
(cd "$here/backend" && go build -o "$tmp/e1voxa-client" ./cmd/e1voxa-client)

echo "== 1. Wi-Fi（最多等 30 秒）"
ip=""; st=""
for _ in $(seq 30); do
  st="$(sh_ 'wpa_cli -i wlan0 status')"
  ip="$(sh_ 'ip -4 addr show wlan0' | awk '/inet /{split($2, a, "/"); print a[1]}')"
  if grep -q '^wpa_state=COMPLETED' <<<"$st" && [ -n "$ip" ]; then break; fi
  sleep 1
done
ssid="$(sed -n 's/^ssid=//p' <<<"$st")"
want="$(curl -s http://127.0.0.1:17700/state | field "['conn']['wifi']")"
# wpa_cli 把非 ASCII 的 SSID 印成 \xNN，/state 是解開後的；ASCII 的名字兩邊一樣
if [ -n "$ip" ] && [ "$ssid" = "$want" ]; then ok "Wi-Fi 已連上 $ssid，IP $ip"; else bad "Wi-Fi：ip=$ip wpa_cli ssid=$ssid conn.wifi=$want"; fi

echo "== 2、3. 推流 ${secs} 秒，第 20 秒斷開 1 秒續傳"
key="$(act '{"do":"debug.voxaSession"}' | field "['key']")"
act '{"do":"debug.voxaMic","state":"on"}' >/dev/null
# 經 python 轉接（tools/lan-relay.py）：E1 → Mac 這段照樣走 Wi-Fi，只是避開 macOS「本地網路」權限擋 Go 程式
python3 -I "$here/tools/lan-relay.py" "$ip" 7710 & relay=$!
sleep 0.5
"$tmp/e1voxa-client" -addr 127.0.0.1:17710 -key "$key" -secs "$secs" -drop-at 20s -wav "$tmp/e1voxa-itest.wav" &
client=$!

echo "== 4. 推流時 e1d 的 CPU（佔全機的百分比，和 top 一樣；量 5 秒）"
sleep 10
cpu="$("${ADB[@]}" shell 'p=$(pidof e1d); t() { awk "{print \$14+\$15}" /proc/$p/stat; }; s() { awk "NR==1{n=0; for(i=2;i<=NF;i++) n+=\$i; print n}" /proc/stat; }; a=$(t); x=$(s); sleep 5; b=$(t); y=$(s); echo $(( 100 * (b - a) / (y - x) ))' | tr -d '\r')"
if wait "$client"; then ok "推流 ${secs} 秒：取樣連續、取樣率對、解密全部成功、續傳後仍連續"; else bad "推流有跳號或錯誤（看上面 e1voxa-client 的輸出）"; fi
if [ "${cpu:-999}" -lt 15 ]; then ok "e1d CPU ${cpu}%"; else bad "e1d CPU ${cpu}%，要低於 15%"; fi

act '{"do":"debug.voxaMic","state":"off"}' >/dev/null
act '{"do":"debug.voxaSession","end":true}' >/dev/null
echo "通過 $pass 項，失敗 $fail 項。錄到的聲音：$tmp/e1voxa-itest.wav"
[ "$fail" -eq 0 ]
