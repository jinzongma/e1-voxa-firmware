import QtQuick 2.9
import "logic/config.js" as Cfg

QtObject {
    id: be
    property string baseUrl: Cfg.backendUrl
    property bool polling: true
    property bool online: false
    property int version: -1
    // 长轮询最多挂 1 秒。3 秒还没回音，多半是半开的 TCP 连接（换 Wi-Fi、电脑睡眠），放弃这次请求
    property int pollTimeoutMs: 3000
    property int timeouts: 0
    property var inflight: null
    property var log: []
    property var st: ({
        v: 0, mode: "recorder",
        mic: { state: "off", level: 0, elapsed: 0 },
        rec: { state: "idle", elapsed: 0, marks: 0, freeHours: 0 },
        player: null,
        conn: { bt: "none", btHost: "", app: "none", appHost: "", wifi: "" },
        pair: null,
        battery: { pct: 0, charging: false },
        volume: 0.5,
        keys: { left: "右键", right: "麦克风" },
        toast: null
    })
    signal actionDone(string name, var result)

    // 同一时间只有一个长轮询在途，所以版本号变小只可能是后台重启了，也照样接受
    function applyState(obj) {
        if (!obj || typeof obj.v !== "number" || obj.v === version) return false;
        version = obj.v;
        st = obj;
        online = true;
        return true;
    }

    function buildBody(name, params) {
        var body = {};
        if (params) for (var k in params) body[k] = params[k];
        body["do"] = name;
        return JSON.stringify(body);
    }

    function act(name, params) {
        var l = log.slice(-19);
        l.push({ name: name, params: params || {} });
        log = l;
        var x = new XMLHttpRequest();
        x.onreadystatechange = function() {
            if (x.readyState !== XMLHttpRequest.DONE || !be) return;   // be 为 null：对象已销毁
            var res = null;
            try { res = JSON.parse(x.responseText); } catch (e) { res = null; }
            be.actionDone(name, res);
        };
        x.open("POST", baseUrl + "/action");
        x.setRequestHeader("Content-Type", "application/json");
        x.send(buildBody(name, params));
    }

    // 处理一次长轮询的结果，返回下一次轮询前要等的毫秒数
    function handlePoll(status, text) {
        var ok = false, applied = false;
        if (status === 200) {
            try { applied = applyState(JSON.parse(text)); ok = true; } catch (e) { ok = false; }
        }
        if (!ok) { online = false; return 1000; }
        return applied ? 0 : 200;   // 200 但版本号没变或数据不对：隔一会儿再问，不要连着空转
    }

    function poll() {
        if (!polling || inflight) return;
        var x = new XMLHttpRequest();
        inflight = x;
        x.onreadystatechange = function() {
            if (x.readyState !== XMLHttpRequest.DONE || !be) return;   // be 为 null：对象已销毁
            if (be.inflight !== x) return;                             // 已被看门狗放弃
            be.inflight = null;
            be.watchdog.stop();
            be.retry.interval = be.handlePoll(x.status, x.responseText);
            be.retry.restart();
        };
        x.open("GET", baseUrl + "/state?since=" + version);
        x.send();
        watchdog.restart();
    }

    property Timer retry: Timer { interval: 0; onTriggered: be.poll() }
    property Timer watchdog: Timer {
        interval: be.pollTimeoutMs
        onTriggered: {
            var x = be.inflight;
            if (!x) return;
            be.inflight = null;      // 先放弃，之后这个请求的回调一律忽略
            be.timeouts++;
            x.abort();
            be.retry.interval = be.handlePoll(0, "");
            be.retry.restart();
        }
    }
    onPollingChanged: if (polling) poll()
    Component.onCompleted: if (polling) poll()
}
