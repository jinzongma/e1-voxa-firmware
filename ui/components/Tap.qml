import QtQuick 2.9
// 轻点目标。Qt 5.9 把距上一次被接受的触摸按下不到 400ms 的按下合成为双击（只比时间，不比距离）。
// 这里接下双击并把它也当成一次轻点：每次轻点只发一次 tapped，不管 Qt 把它算成 clicked 还是 doubleClicked，
// 也不依赖 Qt 对「没人接受的双击」怎么处理。
MouseArea {
    signal tapped(real x, real y)
    onClicked: tapped(mouse.x, mouse.y)
    onDoubleClicked: tapped(mouse.x, mouse.y)
}
