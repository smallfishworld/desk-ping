package main

import (
	"context"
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
	comctl = windows.NewLazySystemDLL("comctl32.dll")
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
	root, instance, font, bgBrush                         uintptr
	input, output, host, port, trustCode, duration, sound uintptr
	dpi                                                   int
	localList, localApply, localHint                      uintptr
	localSnapshot                                         localSnapshot
	localChoices                                          []endpointChoice
}

type initComCtl struct {
	Size uint32
	ICC  uint32
}

var ui form
var probeResult = make(chan error, 1)
var testingEndpoint bool

const (
	selectInput    = 101
	selectOutput   = 102
	generateOutput = 103
	readLocal      = 105
	selectLocal    = 106
	applyLocal     = 107
)

func showGUI() {
	runtime.LockOSThread()
	win(user, "SetProcessDPIAware")
	ic := initComCtl{Size: 8, ICC: 0x40FF}
	win(comctl, "InitCommonControlsEx", p(&ic))
	ui.dpi = 96
	if dc := win(user, "GetDC", 0); dc != 0 {
		if dpi := int(win(gdi, "GetDeviceCaps", dc, 88)); dpi >= 96 && dpi <= 480 {
			ui.dpi = dpi
		}
		win(user, "ReleaseDC", 0, dc)
	}
	ui.instance = win(kernel, "GetModuleHandleW", 0)
	bigIcon := win(user, "LoadImageW", ui.instance, uintptr(1), 1, ui.px(32), ui.px(32), 0)
	smallIcon := win(user, "LoadImageW", ui.instance, uintptr(1), 1, ui.px(16), ui.px(16), 0)
	if bigIcon == 0 {
		bigIcon = win(user, "LoadIconW", 0, 32516)
		smallIcon = bigIcon
	}
	h := -(9*ui.dpi + 36) / 72
	ui.font = win(gdi, "CreateFontW", h, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, text("Microsoft YaHei UI"))
	if ui.font == 0 {
		ui.font = win(gdi, "GetStockObject", 17)
	}
	ui.bgBrush = win(gdi, "CreateSolidBrush", uintptr(246|248<<8|252<<16))
	const className = "DeskPingOfflineConfigurator"
	c := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: windows.NewCallback(wndProc), Instance: ui.instance,
		Icon: bigIcon, SmallIcon: smallIcon, Cursor: win(user, "LoadCursorW", 0, 32512), Bg: ui.bgBrush, ClassName: utf16Ptr(className)}
	if win(user, "RegisterClassExW", p(&c)) == 0 {
		return
	}
	ui.root = win(user, "CreateWindowExW", 0, text(className), text("DeskPing 客户端配置工具"), 0x00CA0000,
		uintptr(0x80000000), 0, ui.px(690), ui.px(471), 0, 0, ui.instance, 0)
	if ui.root == 0 {
		return
	}
	win(user, "SendMessageW", ui.root, 0x0080, 1, bigIcon)
	win(user, "SendMessageW", ui.root, 0x0080, 0, smallIcon)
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
	win(user, "SendMessageW", c, 0x0030, f.font, 1)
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
	f.label("选择同批未签名的通用客户端。配置只保存在新 EXE，仅点击测试时连接网关。", 20, 20, 630, 24)
	f.label("通用模板", 20, 61, 100, 24)
	f.input = f.edit("", 135, 56, 415)
	f.button("浏览…", 560, 56, 90, 0, selectInput)
	f.label("新 EXE", 20, 96, 100, 24)
	f.output = f.edit("", 135, 91, 415)
	f.button("另存为…", 560, 91, 90, 0, selectOutput)
	f.label("网关主机 / IP", 20, 131, 100, 24)
	f.host = f.edit("", 135, 126, 279)
	f.button("读取本机地址", 422, 126, 117, 0, readLocal)
	f.label("端口", 551, 131, 45, 24)
	f.port = f.edit("8443", 592, 126, 58)
	f.label("本机候选", 20, 166, 100, 24)
	f.localList = f.control("ComboBox", "", 135, 161, 401, 155, 0x00210003, selectLocal)
	f.localApply = f.button("填入主机", 546, 161, 104, 0, applyLocal)
	f.localHint = f.control("Static", "仅在网关也运行在这台电脑时使用；请选择其他客户端能访问的地址。", 135, 194, 515, 34, 0, 0)
	win(user, "EnableWindow", f.localList, 0)
	win(user, "EnableWindow", f.localApply, 0)
	f.label("信任码（可选）", 20, 239, 111, 24)
	f.trustCode = f.edit("", 135, 234, 515)
	f.label("从可信渠道核对并粘贴网关 DP1 信任码；启用发现时，网关主机可留空。", 135, 265, 515, 36)
	f.label("显示时长（秒）", 20, 306, 111, 24)
	f.duration = f.edit("8", 135, 300, 84)
	f.sound = f.button("通知提示音", 235, 300, 130, 3, 0)
	f.label("局域网 HTTP / WS 不加密。工具只生成一个新文件，不修改通用模板。", 20, 349, 630, 24)
	f.button("测试连接", 20, 388, 115, 0, 108)
	f.button("生成预配置 EXE", 467, 388, 184, 1, generateOutput)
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
func (f *form) refreshLocalChoices() {
	const (
		cbResetContent = 0x014b
		cbAddString    = 0x0143
	)
	win(user, "SendMessageW", f.localList, cbResetContent, 0, 0)
	f.localChoices = nil
	ips := 0
	for _, candidate := range chooseLocalEndpoints(f.localSnapshot) {
		if int32(win(user, "SendMessageW", f.localList, cbAddString, 0, text(candidate.label))) >= 0 {
			f.localChoices = append(f.localChoices, candidate)
			if candidate.isIP {
				ips++
			}
		}
	}
	win(user, "SendMessageW", f.localList, 0x014e, ^uintptr(0), 0) // CB_SETCURSEL: leave all rows unselected.

	win(user, "EnableWindow", f.localList, boolParam(len(f.localChoices) != 0))
	f.updateLocalSelection()
	switch {
	case f.localSnapshot.readIPError && len(f.localChoices) > 0:
		set(f.localHint, "未能读取网卡 IP。若网关在本机，可选主机名或手工输入。")
	case f.localSnapshot.readIPError:
		set(f.localHint, "未能读取本机地址，请手工输入实际网关地址。")
	case ips == 0 && len(f.localChoices) > 0:
		set(f.localHint, "没有可用的内网 IP。同机网关可选主机名，或手工输入。")
	case ips == 0:
		set(f.localHint, "没有可用的内网地址，请手工输入实际网关地址。")
	default:
		set(f.localHint, "仅在网关也运行在本机时使用；先选一项，再点「填入主机」。")
	}
}

func boolParam(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (f *form) selectedLocal() (endpointChoice, bool) {
	const cbGetCurSel = 0x0147
	selected := int32(win(user, "SendMessageW", f.localList, cbGetCurSel, 0, 0))
	if selected >= 0 && int(selected) < len(f.localChoices) {
		return f.localChoices[selected], true
	}
	return endpointChoice{}, false
}

func (f *form) updateLocalSelection() {
	_, ok := f.selectedLocal()
	win(user, "EnableWindow", f.localApply, boolParam(ok))
}

func (f *form) fillLocalSelection() {
	if candidate, ok := f.selectedLocal(); ok {
		set(f.host, candidate.host)
		set(f.localHint, "已填入本机地址。请确认其他客户端能访问；端口和连接设置不变。")
	}
}

func (f *form) parameters() provision.Parameters {
	port, err := strconv.Atoi(strings.TrimSpace(get(f.port)))
	if err != nil {
		port = 0
	}
	duration, err := strconv.Atoi(strings.TrimSpace(get(f.duration)))
	if err != nil {
		duration = 0
	}
	return provision.Parameters{
		Host: get(f.host), Port: port, Duration: duration, Sound: checked(f.sound),
		TrustCode: strings.TrimSpace(get(f.trustCode)),
	}
}

func (f *form) run() {
	target := get(f.output)
	params := f.parameters()
	if _, err := params.Validate(); err != nil {
		win(user, "MessageBoxW", f.root, text(err.Error()), text("请检查配置"), 0x10)
		return
	}
	if win(user, "MessageBoxW", f.root, text("HTTP / WS 不加密，通知和报告链接可能被看到或修改。只应在你信任的局域网使用。确定生成？"),
		text("确认明文连接"), 0x134) != 6 {
		return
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
	case 0x8008:
		testingEndpoint = false
		if err := takeProbeResult(); err != nil {
			set(ui.localHint, err.Error())
		} else {
			set(ui.localHint, "提交测试的地址验证通过。修改配置后请重新测试。")
		}
		return 0
	case 0x0111: // WM_COMMAND
		switch w & 0xffff {
		case 108:
			if !testingEndpoint {
				params := ui.parameters()
				testingEndpoint = true
				set(ui.localHint, "正在验证网关…")
				go func() {
					probeResult <- provision.Probe(context.Background(), params)
					win(user, "PostMessageW", hwnd, 0x8008, 0, 0)
				}()
			}
			return 0
		case readLocal:
			ui.localSnapshot = readLocalEndpoints()
			ui.refreshLocalChoices()
			return 0
		case selectLocal:
			if (w>>16)&0xffff == 1 { // CBN_SELCHANGE
				ui.updateLocalSelection()
			}
			return 0
		case applyLocal:
			ui.fillLocalSelection()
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
	case 0x0138, 0x0135: // WM_CTLCOLORSTATIC, WM_CTLCOLORBTN
		win(gdi, "SetBkMode", w, 1)
		win(gdi, "SetTextColor", w, uintptr(30|41<<8|59<<16))
		return ui.bgBrush
	case 0x0002: // WM_DESTROY
		for _, obj := range []uintptr{ui.font, ui.bgBrush} {
			if obj != 0 {
				win(gdi, "DeleteObject", obj)
			}
		}
		win(user, "PostQuitMessage", 0)
		return 0
	}
	return win(user, "DefWindowProcW", hwnd, msg, w, l)
}

func takeProbeResult() error {
	select {
	case result := <-probeResult:
		return result
	default:
		return fmt.Errorf("未收到测试结果")
	}
}
