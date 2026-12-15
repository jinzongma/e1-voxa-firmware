.pragma library

function initial(mode) {
    return { mode: mode, page: mode === "external" ? "external" : "recIdle", overlay: null };
}

function copy(n) { return { mode: n.mode, page: n.page, overlay: n.overlay }; }

// 当前「按键表」用哪一行：配对 > 浮层 > 外接 > 录音中/已暂停 > 页面
function screenKey(nav, st) {
    if (st && st.pair) return "pairing";
    if (nav.overlay) return nav.overlay;
    if (nav.mode === "external") return "external";
    var rs = st && st.rec ? st.rec.state : "idle";
    if (rs === "recording") return "recording";
    if (rs === "paused") return "paused";
    return nav.page;
}

// 录音中或已暂停时不能切换模式（设计文档 5.4）
function canSwitchMode(st) {
    if (st && st.rec && (st.rec.state === "recording" || st.rec.state === "paused")) return false;
    return true;
}

function reduce(nav, act, st, arg) {
    var n = copy(nav), call = null;
    switch (act) {
    case "nav.list":
        n.page = "list"; break;
    case "nav.back":
        n.page = nav.page === "player" ? "list" : "recIdle";
        // 离开播放页时暂停播放（裁定 R16）
        if (nav.page === "player" && st && st.player && st.player.state === "playing") call = { "do": "player.pause" };
        break;
    case "player.open":
        n.page = "player"; call = { "do": "player.open", file: arg }; break;
    case "player.toggle":
        call = { "do": (st && st.player && st.player.state === "playing") ? "player.pause" : "player.play" }; break;
    case "menu.open":
        n.overlay = "menu"; call = { "do": "ui.overlay", open: true }; break;
    case "tiles.open":
        if (arg !== "left" && arg !== "right") return { nav: nav, call: null };
        n.overlay = arg === "left" ? "tilesLeft" : "tilesRight"; call = { "do": "ui.overlay", open: true }; break;
    case "power.menu":
        n.overlay = "power"; call = { "do": "ui.overlay", open: true }; break;
    case "overlay.close":
        n.overlay = null; call = { "do": "ui.overlay", open: false }; break;
    case "mode.switch":
        if (!canSwitchMode(st)) return { nav: nav, call: null };
        n = initial(nav.mode === "external" ? "recorder" : "external");
        call = { "do": "setMode", mode: n.mode }; break;
    case "rec.start": case "rec.pause": case "rec.resume": case "rec.stop": case "rec.mark":
    case "player.prevMark": case "pair.accept": case "pair.reject":
        call = { "do": act }; break;
    default:
        return { nav: nav, call: null };
    }
    // 状态没变时返回原对象（调用仍保留）
    if (n.mode === nav.mode && n.page === nav.page && n.overlay === nav.overlay) return { nav: nav, call: call };
    return { nav: n, call: call };
}

function syncMode(nav, mode) { return nav.mode === mode ? nav : initial(mode); }
