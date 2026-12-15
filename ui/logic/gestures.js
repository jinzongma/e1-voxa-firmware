.pragma library
.import "theme.js" as T
.import "ring.js" as R

// 下拉判定（设计文档 5.1）：起点 y < 24；250ms 内向下超过 46px 且竖直位移大于水平位移
function pullDown(start, cur) {
    if (start.y >= T.topStrip) return "no";
    var dx = cur.x - start.x, dy = cur.y - start.y, dt = cur.t - start.t;
    if (dt <= 250 && dy > 46 && dy > Math.abs(dx)) return "yes";
    if (dt > 250) return "no";
    if (Math.abs(dx) > 46 && Math.abs(dx) >= dy) return "no";
    return "pending";
}

// 左右邊緣滑出捷徑頁（螢幕捷徑頁設計 §3.1）：起點 x < 24 或 x > 296；250ms 內往內移動超過 46px，且橫向位移大於縱向。
function sideSwipe(start, cur) {
    var side = start.x < T.sideStrip ? "left" : (start.x > T.size - T.sideStrip ? "right" : "");
    if (side === "") return "no";
    var dx = cur.x - start.x, dy = cur.y - start.y, dt = cur.t - start.t;
    var inward = side === "left" ? dx : -dx;
    if (dt <= 250 && inward > 46 && inward > Math.abs(dy)) return side;
    if (dt > 250) return "no";
    if (Math.abs(dy) > 46 && Math.abs(dy) >= inward) return "no";
    return "pending";
}

// 邊條上的一次觸摸是什麼：先看下拉，再看捷徑頁（sides 為 false 時不看，例如錄音筆模式）。
// 角落同時在頂部和側邊，兩個條件互斥，所以先後順序不影響結果。
function edgeGesture(start, cur, sides) {
    var down = pullDown(start, cur);
    if (down === "yes") return "menu";
    var side = sides ? sideSwipe(start, cur) : "no";
    if (side === "left" || side === "right") return side;
    return (down === "pending" || side === "pending") ? "pending" : "no";
}

// 播放器：沿外圈从 fromDeg 拖到 toDeg，转一整圈 = 整段录音
function scrub(pos, dur, fromDeg, toDeg) {
    if (!(dur > 0)) return 0;
    return R.clamp(pos + R.angleDelta(fromDeg, toDeg) / 360 * dur, 0, dur);
}

// 播放器：内圈上下滑调音量
function volumeAfterSwipe(vol, dy) { return R.clamp(vol - dy / 200, 0, 1); }
