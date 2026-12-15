import QtQuick 2.9
import QtTest 1.2
import "../logic/config.js" as Cfg

TestCase {
    name: "Smoke"
    // tools/ui-test.sh 把测试副本的后台地址改成没人监听的端口，测试永远碰不到真后台或假后台；
    // 仓库里 config.js 的默认值由 tests/test_ui_config.py 检查
    function test_tests_never_reach_a_backend() {
        compare(Cfg.backendUrl, "http://127.0.0.1:1")
        compare(Cfg.showFps, false)
    }
}
