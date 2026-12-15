// Package hid：BLE HID 的報告描述元、報告編碼和送出節奏（設計文件 §5.3、§5.5）。
package hid

const (
	ReportMouse    = 1
	ReportKeyboard = 2
	ReportFn       = 3
)

// ReportMap 是 HID Report Map 特徵的內容。一次定好之後不要改：Mac 會快取它，改了就得在 Mac 上移除設備重新配對。
var ReportMap = []byte{
	// ---- 報告 1：滑鼠（7 位元組：按鍵、X、Y、滾輪、水平捲動）----
	0x05, 0x01, // Usage Page (Generic Desktop)
	0x09, 0x02, // Usage (Mouse)
	0xA1, 0x01, // Collection (Application)
	0x85, ReportMouse, // Report ID (1)
	0x09, 0x01, // Usage (Pointer)
	0xA1, 0x00, // Collection (Physical)
	0x05, 0x09, // Usage Page (Button)
	0x19, 0x01, // Usage Minimum (1)
	0x29, 0x03, // Usage Maximum (3)
	0x15, 0x00, // Logical Minimum (0)
	0x25, 0x01, // Logical Maximum (1)
	0x95, 0x03, // Report Count (3)
	0x75, 0x01, // Report Size (1)
	0x81, 0x02, // Input (Data, Variable, Absolute)
	0x95, 0x01, // Report Count (1)
	0x75, 0x05, // Report Size (5)
	0x81, 0x03, // Input (Constant)：補滿 1 位元組
	0x05, 0x01, // Usage Page (Generic Desktop)
	0x09, 0x30, // Usage (X)
	0x09, 0x31, // Usage (Y)
	0x16, 0x01, 0x80, // Logical Minimum (-32767)
	0x26, 0xFF, 0x7F, // Logical Maximum (32767)
	0x75, 0x10, // Report Size (16)
	0x95, 0x02, // Report Count (2)
	0x81, 0x06, // Input (Data, Variable, Relative)
	0x09, 0x38, // Usage (Wheel)
	0x15, 0x81, // Logical Minimum (-127)
	0x25, 0x7F, // Logical Maximum (127)
	0x75, 0x08, // Report Size (8)
	0x95, 0x01, // Report Count (1)
	0x81, 0x06, // Input (Data, Variable, Relative)
	0x05, 0x0C, // Usage Page (Consumer)
	0x0A, 0x38, 0x02, // Usage (AC Pan)
	0x15, 0x81, // Logical Minimum (-127)
	0x25, 0x7F, // Logical Maximum (127)
	0x75, 0x08, // Report Size (8)
	0x95, 0x01, // Report Count (1)
	0x81, 0x06, // Input (Data, Variable, Relative)
	0xC0, // End Collection (Physical)
	0xC0, // End Collection (Application)

	// ---- 報告 2：鍵盤（8 位元組）；報告 3：Fn 實驗（1 位元組），放在同一個鍵盤集合裡 ----
	0x05, 0x01, // Usage Page (Generic Desktop)
	0x09, 0x06, // Usage (Keyboard)
	0xA1, 0x01, // Collection (Application)
	0x85, ReportKeyboard, // Report ID (2)
	0x05, 0x07, // Usage Page (Keyboard)
	0x19, 0xE0, // Usage Minimum (Left Control)
	0x29, 0xE7, // Usage Maximum (Right GUI)
	0x15, 0x00, // Logical Minimum (0)
	0x25, 0x01, // Logical Maximum (1)
	0x75, 0x01, // Report Size (1)
	0x95, 0x08, // Report Count (8)
	0x81, 0x02, // Input (Data, Variable, Absolute)：修飾鍵
	0x95, 0x01, // Report Count (1)
	0x75, 0x08, // Report Size (8)
	0x81, 0x03, // Input (Constant)：保留
	0x95, 0x06, // Report Count (6)
	0x75, 0x08, // Report Size (8)
	0x15, 0x00, // Logical Minimum (0)
	0x26, 0xFF, 0x00, // Logical Maximum (255)
	0x05, 0x07, // Usage Page (Keyboard)
	0x19, 0x00, // Usage Minimum (0)
	0x2A, 0xFF, 0x00, // Usage Maximum (255)
	0x81, 0x00, // Input (Data, Array)：按鍵碼
	0x85, ReportFn, // Report ID (3)
	0x15, 0x00, // Logical Minimum (0)
	0x25, 0x01, // Logical Maximum (1)
	0x75, 0x01, // Report Size (1)
	0x95, 0x01, // Report Count (1)
	0x06, 0xFF, 0x00, // Usage Page (0x00FF：Apple Vendor Top Case)
	0x09, 0x03, // Usage (0x03：Keyboard Fn)
	0x81, 0x02, // Input (Data, Variable, Absolute)：bit0
	0x05, 0x0C, // Usage Page (Consumer)
	0x0A, 0x9D, 0x02, // Usage (0x029D)
	0x81, 0x02, // Input (Data, Variable, Absolute)：bit1
	0x95, 0x06, // Report Count (6)
	0x81, 0x03, // Input (Constant)：補滿 1 位元組
	0xC0, // End Collection
}
