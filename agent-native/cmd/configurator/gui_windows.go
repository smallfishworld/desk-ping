package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"deskping/nativeagent/internal/provision"
	"golang.org/x/sys/windows"
)

var (
	user   = windows.NewLazySystemDLL("user32.dll")
	kernel = windows.NewLazySystemDLL("kernel32.dll")
	gdi    = windows.NewLazySystemDLL("gdi32.dll")
	dialog = windows.NewLazySystemDLL("comdlg32.dll")
)

func win(dll *windows.LazyDLL, name string, values ...any) uintptr {
	args := make([]uintptr, len(values))
	for i, v := range values {
		switch n := v.(type) {
		case uintptr:
			args[i] = n
		case int:
			args[i] = uintptr(n)
		case unsafe.Pointer:
			args[i] = uintptr(n)
		default:
			panic("unexpected Win32 parameter")
		}
	}
	r, _, _ := dll.NewProc(name).Call(args...)
	runtime.KeepAlive(values)
	return r
}
func p[T any](v *T) unsafe.Pointer { return unsafe.Pointer(v) }
func text(s string) unsafe.Pointer { return p(utf16Ptr(s)) }
func utf16Ptr(s string) *uint16    { n, _ := windows.UTF16PtrFromString(s); return n }

type wndClass struct {
	Size, Style                uint32
	Proc                       uintptr
	ClassExtra, WndExtra       int32
	Instance, Icon, Cursor, Bg uintptr
	MenuName, ClassName        *uint16
	SmallIcon                  uintptr
}
type point struct{ X, Y int32 }
type message struct {
	HWND    uintptr
	Msg     uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type openFilename struct {
	Size                               uint32
	Owner, Instance                    uintptr
	Filter, CustomFilter               *uint16
	MaxCustomFilter, FilterIndex       uint32
	File                               *uint16
	MaxFile                            uint32
	FileTitle                          *uint16
	MaxFileTitle                       uint32
	InitialDir, Title                  *uint16
	Flags                              uint32
	FileOffset, FileExtension          uint16
	DefaultExt                         *uint16
	CustData, Hook, Template, Reserved uintptr
	ReservedWord, FlagsEx              uint32
}
type form struct {
	root, instance                                                      uintptr
	input, output, host, port, pin, duration, sound, manage, mode, hint uintptr
	dpi                                                                 int
}

var ui form

const (
	selectInput     = 101
	selectOutput    = 102
	generateOutput  = 103
	selectTransport = 104
)

func showGUI() {
	runtime.LockOSThread()
	win(user, "SetProcessDPIAware")
	ui.dpi = 96
	if dc := win(user, "GetDC", 0); dc != 0 {
		if dpi := int(win(gdi, "GetDeviceCaps", dc, 88)); dpi >= 96 && dpi <= 480 {
			ui.dpi = dpi
		}
		win(user, "ReleaseDC", 0, dc)
	}
	ui.instance = win(kernel, "GetModuleHandleW", 0)
	const className = "DeskPingOfflineConfigurator"
	c := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: windows.NewCallback(wndProc), Instance: ui.instance,
		Icon: win(user, "LoadIconW", 0, 32516), Cursor: win(user, "LoadCursorW", 0, 32512), Bg: 6, ClassName: utf16Ptr(className)}
	if win(user, "RegisterClassExW", p(&c)) == 0 {
		return
	}
	ui.root = win(user, "CreateWindowExW", 0, text(className), text("DeskPing 客户端配置工具"), 0x00CA0000,
		uintptr(0x80000000), 0, ui.px(690), ui.px(506), 0, 0, ui.instance, 0)
	if ui.root == 0 {
		return
	}
	ui.makeControls()
	win(user, "ShowWindow", ui.root, 1)
	win(user, "UpdateWindow", ui.root)
	var m message
	for int32(win(user, "GetMessageW", p(&m), 0, 0, 0)) > 0 {
		if win(user, "IsDialogMessageW", ui.root, p(&m)) == 0 {
			win(user, "TranslateMessage", p(&m))
			win(user, "DispatchMessageW", p(&m))
		}
	}
}

func (f *form) px(v int) int { return v * f.dpi / 96 }
func (f *form) control(class, value string, x, y, w, h int, style, id uintptr) uintptr {
	c := win(user, "CreateWindowExW", 0, text(class), text(value), style|0x50000000, f.px(x), f.px(y), f.px(w), f.px(h),
		f.root, id, f.instance, 0)
	win(user, "SendMessageW", c, 0x0030, win(gdi, "GetStockObject", 17), 1)
	return c
}
func (f *form) label(value string, x, y, w, h int) {
	f.control("Static", value, x, y, w, h, 0, 0)
}
func (f *form) edit(value string, x, y, w int) uintptr {
	return f.control("Edit", value, x, y, w, 26, 0x00810080, 0)
}
func (f *form) button(value string, x, y, w int, style, id uintptr) uintptr {
	return f.control("Button", value, x, y, w, 27, 0x00010000|style, id)
}
func (f *form) makeControls() {
	f.label("选择同批未签名的通用客户端。配置只保存在新 EXE，工具不联网。", 20, 20, 620, 24)
	f.label("通用模板", 20, 65, 100, 24)
	f.input = f.edit("", 135, 59, 415)
	f.button("浏览…", 560, 59, 90, 0, selectInput)
	f.label("新 EXE", 20, 103, 100, 24)
	f.output = f.edit("", 135, 97, 415)
	f.button("另存为…", 560, 97, 90, 0, selectOutput)
	f.label("连接模式", 20, 146, 100, 24)
	f.mode = f.control("ComboBox", "", 135, 140, 515, 100, 0x00010003, selectTransport)
	win(user, "SendMessageW", f.mode, 0x0143, 0, text("HTTPS / WSS · 固定证书指纹（推荐）"))
	win(user, "SendMessageW", f.mode, 0x0143, 0, text("HTTP / WS · 仅用于局域网明文测试"))
	win(user, "SendMessageW", f.mode, 0x014e, 0, 0)
	f.label("网关主机 / IP", 20, 185, 100, 24)
	f.host = f.edit("", 135, 180, 365)
	f.label("端口", 515, 185, 45, 24)
	f.port = f.edit("8443", 559, 180, 91)
	f.label("证书 SHA-256", 20, 224, 113, 24)
	f.pin = f.edit("", 135, 218, 515)
	f.hint = f.control("Static", "", 135, 252, 515, 34, 0, 0)
	f.label("显示时长（秒）", 20, 296, 111, 24)
	f.duration = f.edit("8", 135, 290, 84)
	f.sound = f.button("通知提示音", 235, 290, 130, 3, 0)
	f.manage = f.button("允许网关调整通知偏好", 375, 290, 240, 3, 0)
	f.updateTransport()
	f.label("将创建独立的新文件，原模板不改动。需要代码签名时，请配置后再签名。", 20, 350, 630, 24)
	f.button("生成预配置 EXE", 467, 397, 184, 1, generateOutput)
	if path, err := os.Executable(); err == nil {
		source := filepath.Join(filepath.Dir(path), "DeskPingNative.exe")
		if _, err := os.Stat(source); err == nil {
			set(f.input, source)
			f.suggest(source)
		}
	}
}
func set(h uintptr, value string) { win(user, "SetWindowTextW", h, text(value)) }
func get(h uintptr) string {
	n := win(user, "GetWindowTextLengthW", h)
	if n == 0 || n > 32767 {
		return ""
	}
	b := make([]uint16, n+1)
	win(user, "GetWindowTextW", h, p(&b[0]), uintptr(len(b)))
	return windows.UTF16ToString(b)
}
func checked(h uintptr) bool { return win(user, "SendMessageW", h, 0x00f0, 0, 0) == 1 }
func (f *form) suggest(source string) {
	set(f.output, filepath.Join(filepath.Dir(source), "DeskPingNative-configured.exe"))
}
func (f *form) choose(save bool) string {
	b := make([]uint16, 4096)
	act, label, extra := "GetOpenFileNameW", "选择同批通用客户端 EXE", uint32(0x1000)
	if save {
		act, label, extra = "GetSaveFileNameW", "保存为新的 EXE", 0x0002
		name := filepath.Base(get(f.output))
		if name == "." || name == "" {
			name = "DeskPingNative-configured.exe"
		}
		copy(b, utf16.Encode([]rune(name)))
	}
	filter := utf16.Encode([]rune("Windows EXE (*.exe)\x00*.exe\x00\x00"))
	q := openFilename{Size: uint32(unsafe.Sizeof(openFilename{})), Owner: f.root, Filter: &filter[0], FilterIndex: 1,
		File: &b[0], MaxFile: uint32(len(b)), Title: utf16Ptr(label), Flags: 0x80000 | 0x0800 | 0x0008 | extra,
		DefaultExt: utf16Ptr("exe")}
	if win(dialog, act, p(&q)) == 0 {
		return ""
	}
	return windows.UTF16ToString(b)
}
func (f *form) httpMode() bool {
	return win(user, "SendMessageW", f.mode, 0x0147, 0, 0) == 1
}
func (f *form) updateTransport() {
	if f.httpMode() {
		win(user, "EnableWindow", f.pin, 0)
		win(user, "EnableWindow", f.manage, 0)
		set(f.hint, "明文仅限合成测试：无加密、无报告链接、不接收远程设置。")
	} else {
		win(user, "EnableWindow", f.pin, 1)
		win(user, "EnableWindow", f.manage, 1)
		set(f.hint, "填写已核实的 HTTPS 网关叶证书指纹（64 位十六进制）。")
	}
}
func (f *form) run() {
	port, err := strconv.Atoi(strings.TrimSpace(get(f.port)))
	if err != nil {
		port = 0
	}
	duration, err := strconv.Atoi(strings.TrimSpace(get(f.duration)))
	if err != nil {
		duration = 0
	}
	target := get(f.output)
	params := provision.Parameters{Host: get(f.host), Port: port, Fingerprint: get(f.pin), Duration: duration,
		Sound: checked(f.sound), Managed: checked(f.manage), Transport: "https"}
	if f.httpMode() {
		if win(user, "MessageBoxW", f.root, text("HTTP 明文通知可以被监听或篡改，只能用于合成测试。确定继续？"),
			text("确认 HTTP 明文模式"), 0x134) != 6 {
			return
		}
		params.Transport, params.Fingerprint, params.Managed = "http", "", false
	}
	sha, err := generate(get(f.input), target, params)
	if err != nil {
		win(user, "MessageBoxW", f.root, text(err.Error()), text("未生成客户端"), 0x10)
		return
	}
	win(user, "MessageBoxW", f.root, text(fmt.Sprintf("已生成：\n%s\n\nSHA-256\n%s\n\n只需分发这一个 EXE。", target, sha)), text("生成成功"), 0x40)
}

func wndProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0111: // WM_COMMAND
		switch w & 0xffff {
		case selectTransport:
			if (w>>16)&0xffff == 1 {
				ui.updateTransport()
			}
			return 0
		case selectInput:
			if path := ui.choose(false); path != "" {
				set(ui.input, path)
				ui.suggest(path)
			}
			return 0
		case selectOutput:
			if path := ui.choose(true); path != "" {
				set(ui.output, path)
			}
			return 0
		case generateOutput:
			ui.run()
			return 0
		}
	case 0x0002: // WM_DESTROY
		win(user, "PostQuitMessage", 0)
		return 0
	}
	return win(user, "DefWindowProcW", hwnd, msg, w, l)
}
