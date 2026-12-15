.pragma library
// 颜色（设计文档 4.1）
var bg = "#000000";
var track = "#1C1C1E";
var innerFill = "#0F0F11";
var innerStroke = "#26262A";
var fg = "#FFFFFF";
var fgSoft = "#F2F2F7";
var muted = "#8E8E93";
var dim = "#48484A";
var accent = "#FF6B1A";
var onLight = "#000000";
var knobOff = "#2C2C2E";
// 几何（设计文档 4.3，设备像素）
var size = 320;
var cx = 160;
var cy = 160;
var ringR = 126;
var ringW = 20;
var innerR = 90;
var touchSplitR = 100;
var topStrip = 24;
var sideStrip = 24;   // 左右边条：从这里往内滑出捷径页（屏幕捷径页设计 3.1）
var cornerX = 16;
var cornerY = 12;
// 字号（设计文档 4.2）
var px = { clock: 72, rec: 68, recLong: 52, mid: 52, code: 56, listMain: 28, title: 24, small: 22, modeTitle: 30 };
// 背光（设计文档 7.3 screen.brightness）
var brightNormal = 165;
var brightDim = 26;
// 字体族：App.qml 启动时根据 FontLoader 结果写入；空字符串 = 系统默认字体
var fonts = { num: "", text: "" };
