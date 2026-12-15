import QtQuick 2.9
import QtTest 1.2
import ".."

TestCase {
    name: "Backend"
    Component { id: comp; Backend { polling: false } }

    function test_default_state_shape() {
        var b = createTemporaryObject(comp, null)
        compare(b.st.mode, "recorder")
        compare(b.st.mic.state, "off")
        compare(b.st.rec.state, "idle")
        compare(b.st.keys.right, "麦克风")
        verify(!b.online)
    }
    function test_apply_newer_state() {
        var b = createTemporaryObject(comp, null)
        verify(b.applyState({ v: 3, mode: "external" }))
        compare(b.version, 3)
        compare(b.st.mode, "external")
        verify(b.online)
    }
    function test_same_version_or_bad_data_ignored() {
        var b = createTemporaryObject(comp, null)
        b.applyState({ v: 5, mode: "external" })
        verify(!b.applyState({ v: 5, mode: "recorder" }))
        compare(b.st.mode, "external")
        verify(!b.applyState(null))
        verify(!b.applyState({ mode: "x" }))
    }
    function test_backend_restart_accepted() {
        var b = createTemporaryObject(comp, null)
        b.applyState({ v: 500, mode: "external" })
        verify(b.applyState({ v: 2, mode: "recorder" }))
        compare(b.version, 2)
    }
    function test_buildBody() {
        var b = createTemporaryObject(comp, null)
        var o = JSON.parse(b.buildBody("setVolume", { value: 0.3 }))
        compare(o["do"], "setVolume"); compare(o.value, 0.3)
        compare(JSON.parse(b.buildBody("rec.start"))["do"], "rec.start")
    }
    function test_handle_poll_results() {
        var b = createTemporaryObject(comp, null)
        compare(b.handlePoll(200, JSON.stringify({ v: 4, mode: "external" })), 0)    // 新状态：马上接着轮询
        verify(b.online); compare(b.st.mode, "external")
        compare(b.handlePoll(200, JSON.stringify({ v: 4, mode: "recorder" })), 200)  // 200 但版本没变：不要立刻重发
        compare(b.st.mode, "external")
        compare(b.handlePoll(200, "not json"), 1000)
        verify(!b.online)
        compare(b.handlePoll(0, ""), 1000)
    }
    function test_watchdog_gives_up_on_hung_poll() {
        var b = createTemporaryObject(comp, null, { pollTimeoutMs: 100 })
        b.applyState({ v: 1 })
        var aborted = 0
        b.inflight = { abort: function() { aborted++ } }
        b.watchdog.restart()
        tryCompare(b, "timeouts", 1, 1000)
        compare(aborted, 1)
        verify(b.inflight === null)
        verify(!b.online)
        compare(b.retry.interval, 1000)                 // 走原来的 1 秒重试
        verify(b.retry.running)
    }
    function test_failed_poll_goes_offline_and_retries_in_a_second() {
        var b = createTemporaryObject(comp, null)
        b.applyState({ v: 1 })
        b.baseUrl = "http://127.0.0.1:1"
        b.polling = true                                // 打开轮询就立刻发起一次
        tryVerify(function() { return !b.online }, 2000)
        compare(b.retry.interval, 1000)
        b.polling = false
    }
    function test_act_is_logged() {
        var b = createTemporaryObject(comp, null)
        b.baseUrl = "http://127.0.0.1:1"      // 没有服务，请求会很快失败
        for (var i = 0; i < 25; i++) b.act("haptic.tick", {})
        b.act("setMode", { mode: "external" })
        compare(b.log.length, 20)
        compare(b.log[19].name, "setMode")
        compare(b.log[19].params.mode, "external")
    }
}
