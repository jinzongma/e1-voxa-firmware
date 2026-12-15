
import QtQuick 2.9
import QtQuick.Window 2.2
import "logic/theme.js" as T
import "logic/keys.js" as K
import "logic/nav.js" as N
import "logic/gestures.js" as G
import "logic/config.js" as Cfg
import "components"
import "screens"
import "overlays"

Item {
    id: app
    width: T.size; height: T.size
    focus: true

    property alias backend: be
    property bool pollBackend: true
    property int idleExternalMs: 10000
    property int idleRecorderMs: 30000
    property var nav: N.initial("recorder")
    property string pendingMode: ""
    property bool hadPair: false
    property var listItems: []
    property bool screenOn: true
    property bool dimmed: false
    property bool modeHolding: false
    property bool modeConsumed: false
    property bool holdOverlaySent: false
    property bool holdShown: false        // 按住超过 150ms 才显示切换浮层（设计文档 5.4：不到 150ms 算短按）
    property real modeSwitchProgress: 0
    property string held: ""
    property bool fontsReady: false
    property bool showFps: Cfg.showFps
    property bool offline: false          // 超过 2 秒没连上后台
    readonly property string screen: N.screenKey(nav, be.st)
    readonly property string basePage: nav.mode === "external" ? "external"
        : ((be.st.rec && (be.st.rec.state === "recording" || be.st.rec.state === "paused")) ? "session" : nav.page)

    Backend { id: be; polling: app.pollBackend }

    // ---- 字体：先加载，再创建页面（页面在创建时读取 T.fonts）----
    FontLoader { id: hosNum; source: "fonts/HarmonyOS_Sans_SC_Medium.ttf" }
    FontLoader { id: hosText; source: "fonts/HarmonyOS_Sans_SC_Regular.ttf" }
    FontLoader { id: din; source: "file:///usr/share/fonts/DIN-Medium.otf" }
    Component.onCompleted: {
        T.fonts.num = hosNum.status === FontLoader.Ready ? hosNum.name : (din.status === FontLoader.Ready ? din.name : "");
        T.fonts.text = hosText.status === FontLoader.Ready ? hosText.name : "";
        fontsReady = true;
        idleTimer.restart();
        // 界面（重新）启动：把亮度和「没有浮层」告诉后台，防止上一次运行留下的状态
        applyBrightness();
        be.act("ui.overlay", { open: false });
    }

    // ---- 动作分发 ----
    function dispatch(a, arg) {
        if (!a) return;
        if (a === "screen.toggle") { setScreenOn(!screenOn); return; }
        var oldMode = nav.mode;
        var r = N.reduce(nav, a, be.st, arg);
        if (r.nav !== nav) nav = r.nav;
        if (r.call) {
            var params = {}, c = r.call;
            for (var k in c) if (k !== "do") params[k] = c[k];
            be.act(c["do"], params);
        }
        if (a === "mode.switch" && nav.mode !== oldMode) {
            pendingMode = nav.mode;
            pendingTimer.restart();
            holdOverlaySent = false;
            be.act("ui.overlay", { open: false });
            be.act("haptic.tick", {});
            modeFade.restart();
        }
        if (a === "nav.list") be.act("list", {});
    }

    Connections {
        target: be
        onStChanged: {
            // 新来的配对请求要让人看见：熄屏就点亮，变暗就恢复（放在等模式确认的提前返回之前）
            var hasPair = !!be.st.pair;
            if (hasPair && !app.hadPair) { if (!app.screenOn) app.setScreenOn(true); else app.noteActivity(); }
            app.hadPair = hasPair;
            if (app.pendingMode !== "") {
                if (be.st.mode !== app.pendingMode) return;   // 后台还没确认切换
                app.pendingMode = "";
                pendingTimer.stop();
            }
            var n = N.syncMode(app.nav, be.st.mode);
            if (n !== app.nav) {
                // 后台改了模式（比如电脑 App 切换）：丢掉的浮层要告诉后台；变暗和熄屏计时按新模式重来
                var hadOverlay = app.nav.overlay !== null;
                app.nav = n;
                if (hadOverlay) be.act("ui.overlay", { open: false });
                if (app.screenOn) app.noteActivity();
            }
        }
        onOnlineChanged: if (be.online) app.offline = false
        onActionDone: {
            if (name === "list" && result && result.items) app.listItems = result.items;
            if (name === "setMode" && (!result || result.ok !== true)) app.recoverMode();
        }
    }
    // 后台没有确认模式切换（拒绝、失败或超时）：放弃等待，按后台状态重新同步
    function recoverMode() {
        if (pendingMode === "") return;
        pendingMode = "";
        pendingTimer.stop();
        var n = N.syncMode(nav, be.st.mode);
        if (n !== nav) nav = n;
    }
    Timer { id: pendingTimer; interval: 2000; onTriggered: app.recoverMode() }

    // ---- 熄屏 / 变暗（设计文档 5.1、5.2）----
    function applyBrightness() { be.act("screen.brightness", { value: !screenOn ? 0 : (dimmed ? T.brightDim : T.brightNormal) }); }
    function setScreenOn(on) { screenOn = on; dimmed = false; applyBrightness(); if (on) idleTimer.restart(); }
    function noteActivity() { if (dimmed) { dimmed = false; applyBrightness(); } idleTimer.restart(); }
    function wakeIfNeeded() { if (screenOn) return false; setScreenOn(true); return true; }
    Timer {
        id: idleTimer
        interval: app.nav.mode === "external" ? app.idleExternalMs : app.idleRecorderMs
        onTriggered: {
            if (app.nav.mode === "external") { app.dimmed = true; app.applyBrightness(); }
            else app.setScreenOn(false);
        }
    }

    // ---- 按键 ----
    Keys.onPressed: {
        if (event.isAutoRepeat) { event.accepted = true; return; }
        var k = K.keyName(event.key);
        if (!k) return;
        event.accepted = true;
        if (wakeIfNeeded()) { held = "swallow:" + k; return; }   // 唤醒的那一下不触发功能
        noteActivity();
        if (k === "middle") { held = "middle"; startModeHold(); return; }
        if (k === "power") { held = "power"; powerTimer.restart(); return; }
        dispatch(K.action(screen, k, "short"));
    }
    Keys.onReleased: {
        if (event.isAutoRepeat) { event.accepted = true; return; }
        var k = K.keyName(event.key);
        if (!k) return;
        event.accepted = true;
        if (held === "swallow:" + k) { held = ""; return; }
        if (k === "middle" && held === "middle") {
            held = "";
            if (!endModeHold()) dispatch(K.action(screen, "middle", "short"));
        } else if (k === "power" && held === "power") {
            held = "";
            if (powerTimer.running) { powerTimer.stop(); dispatch(K.action(screen, "power", "short")); }
        }
    }
    Timer { id: powerTimer; interval: 800; onTriggered: app.dispatch(K.action(app.screen, "power", "long")) }

    // ---- 长按中键切换模式（设计文档 5.4）----
    function startModeHold() {
        modeConsumed = false;
        if (K.action(screen, "middle", "long") !== "mode.switch" || !N.canSwitchMode(be.st)) return;
        modeHolding = true;
        cancelAnim.stop(); holdAnim.stop();
        holdShown = false;                   // 新的一次按住：是否算长按重新计时
        modeSwitchProgress = 0;
        holdAnim.start();
        holdOverlayTimer.restart();
    }
    // 超过短按阈值才显示浮层、通知后台「浮层打开」；已有浮层时不重复通知
    Timer {
        id: holdOverlayTimer; interval: 150
        onTriggered: {
            if (!app.modeHolding) return;
            app.holdShown = true;
            if (app.nav.overlay === null && !app.holdOverlaySent) {
                app.holdOverlaySent = true;
                be.act("ui.overlay", { open: true });
            }
        }
    }
    // 返回 true 表示这次松手已经被长按处理掉，不再当作短按
    function endModeHold() {
        if (modeConsumed) { modeConsumed = false; return true; }
        if (!modeHolding) return false;
        modeHolding = false;
        var heldLong = holdShown;
        holdAnim.stop();
        holdOverlayTimer.stop();
        if (holdShown) cancelAnim.start();   // 弧线 150ms 退回，结束后 holdShown 清零
        else modeSwitchProgress = 0;
        if (holdOverlaySent && nav.overlay === null) be.act("ui.overlay", { open: false });
        holdOverlaySent = false;
        return heldLong;
    }
    NumberAnimation {
        id: holdAnim
        target: app; property: "modeSwitchProgress"; from: 0; to: 1; duration: 1000
        onStopped: {
            if (app.modeHolding && app.modeSwitchProgress >= 1) {
                app.modeHolding = false;
                app.modeConsumed = true;
                app.holdShown = false;
                app.modeSwitchProgress = 0;
                app.dispatch("mode.switch");
                if (app.holdOverlaySent) {   // 切换被拒绝：dispatch 没有关闭浮层，这里补上
                    app.holdOverlaySent = false;
                    if (app.nav.overlay === null) be.act("ui.overlay", { open: false });
                }
            }
        }
    }
    NumberAnimation {
        id: cancelAnim; target: app; property: "modeSwitchProgress"; to: 0; duration: 150
        onStopped: if (!app.modeHolding) app.holdShown = false
    }
    SequentialAnimation {
        id: modeFade
        ScriptAction { script: modeBadge.text = (app.nav.mode === "external" ? "外接" : "录音") }
        ParallelAnimation {
            NumberAnimation { target: content; property: "opacity"; from: 0; to: 1; duration: 250 }
            SequentialAnimation {
                PropertyAction { target: modeBadge; property: "scale"; value: 2 }
                PropertyAction { target: modeBadge; property: "visible"; value: true }
                PauseAnimation { duration: 300 }
                NumberAnimation { target: modeBadge; property: "scale"; to: 1; duration: 200 }
                PropertyAction { target: modeBadge; property: "visible"; value: false }
            }
        }
    }

    // ---- 页面和浮层（字体就绪后再创建）----
    Loader {
        id: content
        anchors.fill: parent
        active: app.fontsReady
        sourceComponent: Component {
            Item {
                width: T.size; height: T.size
                External { objectName: "scr_external"; visible: app.basePage === "external"; st: be.st; onTouched: app.noteActivity() }
                RecIdle { objectName: "scr_recIdle"; visible: app.basePage === "recIdle"; st: be.st }
                RecSession { objectName: "scr_session"; visible: app.basePage === "session"; st: be.st }
                RecList {
                    objectName: "scr_list"; visible: app.basePage === "list"; items: app.listItems
                    onOpen: app.dispatch("player.open", file)
                    onTouched: app.noteActivity()
                }
                Player {
                    objectName: "scr_player"; visible: app.basePage === "player"; st: be.st
                    onAct: be.act(name, params)
                    onTouched: app.noteActivity()
                }
                PullDownMenu {
                    objectName: "ovl_menu"; st: be.st; open: app.nav.overlay === "menu"
                    onAct: be.act(name, params)
                    onNav: app.dispatch(name)
                    onTouched: app.noteActivity()
                }
                TilesPage {
                    objectName: "ovl_tilesLeft"; side: "left"; st: be.st; open: app.nav.overlay === "tilesLeft"
                    onAct: be.act(name, params)
                    onNav: app.dispatch(name)
                    onTouched: app.noteActivity()
                }
                TilesPage {
                    objectName: "ovl_tilesRight"; side: "right"; st: be.st; open: app.nav.overlay === "tilesRight"
                    onAct: be.act(name, params)
                    onNav: app.dispatch(name)
                    onTouched: app.noteActivity()
                }
                // 在菜单之后声明：从菜单里长按中键也能看到进度弧
                ModeSwitch {
                    objectName: "ovl_modeSwitch"
                    visible: app.holdShown
                    progress: app.modeSwitchProgress
                    targetLabel: app.nav.mode === "external" ? "录音笔" : "外接"
                }
                PowerMenu {
                    objectName: "ovl_power"; visible: app.nav.overlay === "power"
                    onAct: { app.dispatch("overlay.close"); be.act(name, params); }
                }
                Pairing { objectName: "ovl_pairing"; visible: !!be.st.pair; pair: be.st.pair; onAct: be.act(name, params) }
                Toast { objectName: "toast"; y: T.size - height; text: be.st.toast ? be.st.toast : ""; urgent: !!be.st.toastUrgent }
            }
        }
    }

    // ---- 螢幕邊緣：頂部下拉選單、左右滑出捷徑頁（UI 規格 5.1 / 5.3、螢幕捷徑頁設計 3.1）----
    // 角落同時在兩條裡；不管哪一條接到，G.edgeGesture 都先判斷下拉、再判斷捷徑頁。
    // 從左右邊條開始畫圈時，這一次不畫白弧（和從頂部開始一樣），e1d 觀望 250ms 後照常捲動。
    readonly property bool edgeReady: app.nav.overlay === null && !be.st.pair && !app.modeHolding
    function edgeGesture(name) { dispatch(name === "menu" ? "menu.open" : "tiles.open", name); }
    EdgeStrip {
        x: 0; y: 0; width: T.size; height: T.topStrip; z: 5
        enabled: app.edgeReady; sides: app.nav.mode === "external"
        onTouched: app.noteActivity()
        onGesture: app.edgeGesture(name)
    }
    EdgeStrip {
        objectName: "edgeLeft"
        x: 0; y: 0; width: T.sideStrip; height: T.size; z: 5
        enabled: app.edgeReady && app.nav.mode === "external"; sides: true
        onTouched: app.noteActivity()
        onGesture: app.edgeGesture(name)
    }
    EdgeStrip {
        objectName: "edgeRight"
        x: T.size - T.sideStrip; y: 0; width: T.sideStrip; height: T.size; z: 5
        enabled: app.edgeReady && app.nav.mode === "external"; sides: true
        onTouched: app.noteActivity()
        onGesture: app.edgeGesture(name)
    }

    // 盖在最上面的触摸观察层：任何触摸都算一次操作（设计文档 5.1、5.2）。
    // 亮屏时不接受按下（accepted = false），按下照常落到下面的控件；熄屏时接受，这一下只用来点亮。
    MouseArea {
        objectName: "touchObserver"
        anchors.fill: parent; z: 100
        onPressed: {
            if (!app.screenOn) { app.setScreenOn(true); return; }
            app.noteActivity();
            mouse.accepted = false;
        }
        onDoubleClicked: {}   // 熄屏点亮的那一下也可能被合成为双击（见 components/Tap.qml）
    }

    // 后台断开超过 2 秒：顶部正中一行灰字（不压圆环；菜单打开时让给胶囊）
    Timer { interval: 2000; running: !be.online; onTriggered: app.offline = true }
    Text {
        objectName: "offlineHint"
        anchors.horizontalCenter: parent.horizontalCenter; y: -3; z: 150
        visible: app.offline && app.nav.overlay !== "menu"
        text: "未连接后台"; color: T.muted
        font.pixelSize: T.px.small; font.family: T.fonts.text
    }

    Text {
        id: modeBadge
        x: T.cornerX; y: T.cornerY; z: 50
        visible: false; transformOrigin: Item.TopLeft
        color: T.muted; font.pixelSize: T.px.small; font.family: T.fonts.text
    }

    // 调试：帧率（config.js 里 showFps = true 时显示），放在底部正中，不压胶囊和圆环里的内容
    Text {
        id: fpsText
        objectName: "fps"
        visible: app.showFps; z: 200
        anchors.horizontalCenter: parent.horizontalCenter; anchors.bottom: parent.bottom
        property int frames: 0
        property int fps: 0
        text: fps + " fps"; color: T.accent; font.pixelSize: T.px.small
        // Window 附加属性要挂在 Item 上：写在 Connections 里时附加到的是 Connections，永远是 null
        Connections { target: app.showFps ? fpsText.Window.window : null; onFrameSwapped: fpsText.frames++ }
        Timer {
            interval: 1000; repeat: true; running: app.showFps
            // --fps 部署时同时写进日志（设备上是 /tmp/e1ui.log），方便和注入的操作对时间；测试里不写
            onTriggered: {
                fpsText.fps = fpsText.frames; fpsText.frames = 0;
                if (Cfg.showFps) console.log("fps", fpsText.fps, app.screen);
            }
        }
    }
}
