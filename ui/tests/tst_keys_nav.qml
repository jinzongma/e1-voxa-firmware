import QtQuick 2.9
import QtTest 1.2
import "../logic/keys.js" as K
import "../logic/nav.js" as N

TestCase {
    name: "KeysNav"

    function test_keyName() {
        compare(K.keyName(Qt.Key_1), "left")
        compare(K.keyName(Qt.Key_2), "middle")
        compare(K.keyName(Qt.Key_3), "right")
        compare(K.keyName(Qt.Key_6), "power")
        compare(K.keyName(Qt.Key_A), null)
    }

    function test_action_table_data() {
        return [
            { tag: "idle-right", s: "recIdle", k: "right", out: "rec.start" },
            { tag: "idle-left", s: "recIdle", k: "left", out: "nav.list" },
            { tag: "idle-middle", s: "recIdle", k: "middle", out: null },
            { tag: "rec-left", s: "recording", k: "left", out: "rec.mark" },
            { tag: "rec-middle", s: "recording", k: "middle", out: "rec.stop" },
            { tag: "rec-right", s: "recording", k: "right", out: "rec.pause" },
            { tag: "paused-right", s: "paused", k: "right", out: "rec.resume" },
            { tag: "paused-middle", s: "paused", k: "middle", out: "rec.stop" },
            { tag: "list-middle", s: "list", k: "middle", out: "nav.back" },
            { tag: "player-left", s: "player", k: "left", out: "player.prevMark" },
            { tag: "player-right", s: "player", k: "right", out: "player.toggle" },
            { tag: "player-middle", s: "player", k: "middle", out: "nav.back" },
            { tag: "external-left", s: "external", k: "left", out: null },
            { tag: "external-right", s: "external", k: "right", out: null },
            { tag: "menu-middle", s: "menu", k: "middle", out: "overlay.close" },
            { tag: "pair-right", s: "pairing", k: "right", out: "pair.accept" },
            { tag: "pair-left", s: "pairing", k: "left", out: "pair.reject" },
            { tag: "power-middle", s: "power", k: "middle", out: "overlay.close" },
            { tag: "tilesL-middle", s: "tilesLeft", k: "middle", out: "overlay.close" },
            { tag: "tilesR-middle", s: "tilesRight", k: "middle", out: "overlay.close" },
            { tag: "tilesR-left", s: "tilesRight", k: "left", out: null }
        ]
    }
    function test_action_table(d) { compare(K.action(d.s, d.k, "short"), d.out) }

    function test_long_presses() {
        compare(K.action("recIdle", "middle", "long"), "mode.switch")
        compare(K.action("tilesLeft", "middle", "long"), "mode.switch")
        compare(K.action("external", "middle", "long"), "mode.switch")
        compare(K.action("menu", "middle", "long"), "mode.switch")
        compare(K.action("recording", "middle", "long"), null)
        compare(K.action("paused", "middle", "long"), null)
        compare(K.action("pairing", "middle", "long"), null)
        compare(K.action("recIdle", "power", "long"), "power.menu")
        compare(K.action("recIdle", "power", "short"), "screen.toggle")
        compare(K.action("recIdle", "right", "long"), null)
    }

    function st(recState, extra) {
        var s = { mode: "recorder", rec: { state: recState }, player: null, pair: null }
        if (extra) for (var k in extra) s[k] = extra[k]
        return s
    }

    function test_screenKey() {
        var n = N.initial("recorder")
        compare(N.screenKey(n, st("idle")), "recIdle")
        compare(N.screenKey(n, st("recording")), "recording")
        compare(N.screenKey(n, st("paused")), "paused")
        compare(N.screenKey(N.initial("external"), st("idle")), "external")
        compare(N.screenKey({ mode: "recorder", page: "list", overlay: "menu" }, st("idle")), "menu")
        compare(N.screenKey(n, st("idle", { pair: { kind: "bt", host: "M", code: "1" } })), "pairing")
    }

    function test_reduce_navigation() {
        var n = N.initial("recorder")
        var r = N.reduce(n, "nav.list", st("idle")); compare(r.nav.page, "list"); compare(r.call, null)
        r = N.reduce(r.nav, "player.open", st("idle"), "a.wav")
        compare(r.nav.page, "player"); compare(r.call, { "do": "player.open", file: "a.wav" })
        r = N.reduce(r.nav, "nav.back", st("idle")); compare(r.nav.page, "list")
        r = N.reduce(r.nav, "nav.back", st("idle")); compare(r.nav.page, "recIdle")
    }
    function test_leaving_player_pauses_playback() {
        var n = { mode: "recorder", page: "player", overlay: null }
        var r = N.reduce(n, "nav.back", st("idle", { player: { state: "playing" } }))
        compare(r.nav.page, "list"); compare(r.call, { "do": "player.pause" })
        r = N.reduce(n, "nav.back", st("idle", { player: { state: "paused" } }))
        compare(r.nav.page, "list"); compare(r.call, null)
        r = N.reduce(n, "nav.back", st("idle"))
        compare(r.call, null)
        var list = { mode: "recorder", page: "list", overlay: null }
        r = N.reduce(list, "nav.back", st("idle", { player: { state: "playing" } }))   // 只有离开播放页才暂停
        compare(r.nav.page, "recIdle"); compare(r.call, null)
    }
    function test_reduce_overlays() {
        var r = N.reduce(N.initial("external"), "menu.open", st("idle"))
        compare(r.nav.overlay, "menu"); compare(r.call, { "do": "ui.overlay", open: true })
        r = N.reduce(r.nav, "overlay.close", st("idle"))
        compare(r.nav.overlay, null); compare(r.call, { "do": "ui.overlay", open: false })
        r = N.reduce(r.nav, "power.menu", st("idle")); compare(r.nav.overlay, "power")
    }
    function test_reduce_tiles() {
        var r = N.reduce(N.initial("external"), "tiles.open", st("idle"), "left")
        compare(r.nav.overlay, "tilesLeft"); compare(r.call, { "do": "ui.overlay", open: true })
        r = N.reduce(r.nav, "overlay.close", st("idle"))
        compare(r.nav.overlay, null); compare(r.call, { "do": "ui.overlay", open: false })
        compare(N.reduce(N.initial("external"), "tiles.open", st("idle"), "right").nav.overlay, "tilesRight")
        var same = N.initial("external")
        r = N.reduce(same, "tiles.open", st("idle"), "up")
        verify(r.nav === same); compare(r.call, null)
        compare(N.screenKey({ mode: "external", page: "external", overlay: "tilesLeft" }, st("idle")), "tilesLeft")
    }
    function test_reduce_mode_switch() {
        var r = N.reduce({ mode: "recorder", page: "list", overlay: "menu" }, "mode.switch", st("idle"))
        compare(r.nav, { mode: "external", page: "external", overlay: null })
        compare(r.call, { "do": "setMode", mode: "external" })
        r = N.reduce(r.nav, "mode.switch", st("idle"))
        compare(r.nav, { mode: "recorder", page: "recIdle", overlay: null })
    }
    function test_reduce_backend_calls() {
        var n = N.initial("recorder")
        compare(N.reduce(n, "rec.start", st("idle")).call, { "do": "rec.start" })
        compare(N.reduce(n, "pair.accept", st("idle")).call, { "do": "pair.accept" })
        compare(N.reduce(n, "player.toggle", st("idle", { player: { state: "playing" } })).call, { "do": "player.pause" })
        compare(N.reduce(n, "player.toggle", st("idle", { player: { state: "paused" } })).call, { "do": "player.play" })
        var same = N.reduce(n, "unknown.action", st("idle"))
        verify(same.nav === n); compare(same.call, null)
    }
    function test_reduce_identity_when_unchanged() {
        var n = N.initial("recorder")
        var r = N.reduce(n, "rec.start", st("idle"))
        verify(r.nav === n); compare(r.call, { "do": "rec.start" })
        r = N.reduce(n, "nav.back", st("idle"))
        verify(r.nav === n); compare(r.call, null)
        r = N.reduce(n, "overlay.close", st("idle"))
        verify(r.nav === n); compare(r.call, { "do": "ui.overlay", open: false })
    }
    function test_canSwitchMode() {
        compare(N.canSwitchMode(st("idle")), true)
        compare(N.canSwitchMode(st("recording")), false)
        compare(N.canSwitchMode(st("paused")), false)
        compare(N.canSwitchMode(null), true)
    }
    function test_mode_switch_blocked_while_recording() {
        var n = { mode: "recorder", page: "recIdle", overlay: "menu" }
        var r = N.reduce(n, "mode.switch", st("recording"))
        verify(r.nav === n); compare(r.call, null)
        r = N.reduce(n, "mode.switch", st("paused"))
        verify(r.nav === n); compare(r.call, null)
    }
    function test_syncMode() {
        var n = N.initial("recorder")
        verify(N.syncMode(n, "recorder") === n)
        compare(N.syncMode(n, "external").page, "external")
    }
}
