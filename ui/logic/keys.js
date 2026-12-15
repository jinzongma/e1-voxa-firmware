.pragma library
// Qt 键值：Linux 键码 2/3/4/7 经 QT_QPA_EVDEV_KEYBOARD_PARAMETERS 接入后变成 Qt.Key_1/2/3/6
var QT_LEFT = 0x31, QT_MIDDLE = 0x32, QT_RIGHT = 0x33, QT_POWER = 0x36;

function keyName(qtKey) {
    if (qtKey === QT_LEFT) return "left";
    if (qtKey === QT_MIDDLE) return "middle";
    if (qtKey === QT_RIGHT) return "right";
    if (qtKey === QT_POWER) return "power";
    return null;
}

// 短按动作表（设计文档 5.1、5.2、5.3、5.5、5.6）；外接模式的左右键归后台处理
var TABLE = {
    external:  { left: null,              middle: null,            right: null },
    recIdle:   { left: "nav.list",        middle: null,            right: "rec.start" },
    recording: { left: "rec.mark",        middle: "rec.stop",      right: "rec.pause" },
    paused:    { left: "rec.mark",        middle: "rec.stop",      right: "rec.resume" },
    list:      { left: null,              middle: "nav.back",      right: null },
    player:    { left: "player.prevMark", middle: "nav.back",      right: "player.toggle" },
    menu:      { left: null,              middle: "overlay.close", right: null },
    pairing:   { left: "pair.reject",     middle: "pair.reject",   right: "pair.accept" },
    power:     { left: null,              middle: "overlay.close", right: null },
    tilesLeft:  { left: null,              middle: "overlay.close", right: null },
    tilesRight: { left: null,              middle: "overlay.close", right: null }
};

// 这些页面上长按中键不切换模式（设计文档 5.4）
var NO_MODE_SWITCH = { recording: true, paused: true, pairing: true, power: true };

function action(screen, key, kind) {
    if (key === "power") return kind === "long" ? "power.menu" : "screen.toggle";
    if (key === "middle" && kind === "long") return NO_MODE_SWITCH[screen] ? null : "mode.switch";
    if (kind !== "short") return null;
    var row = TABLE[screen];
    return row ? row[key] : null;
}
