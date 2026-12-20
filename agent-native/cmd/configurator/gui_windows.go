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
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")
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
func rgb(r, g, b uintptr) uintptr  { return r | g<<8 | b<<16 }

type wndClass struct {
	Size, Style                uint32
	Proc                       uintptr
	ClassExtra, WndExtra       int32
	Instance, Icon, Cursor, Bg uintptr
	MenuName, ClassName        *uint16
	SmallIcon                  uintptr
}
type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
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
	root, instance                                        uintptr
	fontTitle, fontBold, font, fontSmall                  uintptr
	bgBrush, cardBrush, headerBrush                       uintptr
	headerTitle, headerSub, footerHint                    uintptr
	input, output, host, port, trustCode, duration, sound uintptr
	dpi                                                   int
	localList, localApply, localHint, trustHint           uintptr
	localSnapshot                                         localSnapshot
	localChoices                                          []endpointChoice
	probeCtx                                              context.Context
	probeCancel                                           context.CancelFunc
}

type initComCtl struct {
	Size uint32
	ICC  uint32
}

var (
	cfgBg       = rgb(244, 247, 252) // #F4F7FC
	cfgCard     = rgb(255, 255, 255) // #FFFFFF
	cfgBorder   = rgb(222, 229, 240) // #DEE5F0
	cfgHeader   = rgb(15, 23, 42)    // #0F172A
	cfgHeaderFg = rgb(248, 250, 252) // #F8FAFC
	cfgHeaderMu = rgb(148, 163, 184) // #94A3B8
	cfgText     = rgb(22, 33, 54)    // #162136
	cfgMuted    = rgb(100, 116, 139) // #64748B
	cfgAccent   = rgb(37, 99, 235)   // #2563EB
)

var ui form
var probeResult = make(chan error, 1)
var testingEndpoint bool

const (
	defaultOutputName = "DeskPing.exe"
	selectInput       = 101
	selectOutput      = 102
	generateOutput    = 103
	readLocal         = 105
	selectLocal       = 106
	applyLocal        = 107
)

func makeFont(dpi, pt, weight int) uintptr {
	h := -(pt*dpi + 36) / 72
	f := win(gdi, "CreateFontW", h, 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, text("Microsoft YaHei UI"))
	if f == 0 {
		return win(gdi, "GetStockObject", 17)
	}
	return f
}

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
	const lrShared = 0x8000
	bigIcon := win(user, "LoadImageW", ui.instance, uintptr(1), 1, ui.px(32), ui.px(32), lrShared)
	smallIcon := win(user, "LoadImageW", ui.instance, uintptr(1), 1, ui.px(16), ui.px(16), lrShared)
	if bigIcon == 0 {
		bigIcon = win(user, "LoadIconW", 0, 32516)
		smallIcon = bigIcon
	}
	ui.fontTitle = makeFont(ui.dpi, 11, 700)
	ui.fontBold = makeFont(ui.dpi, 9, 600)
	ui.font = makeFont(ui.dpi, 9, 400)
	ui.fontSmall = makeFont(ui.dpi, 8, 400)
	ui.bgBrush = win(gdi, "CreateSolidBrush", cfgBg)
	ui.cardBrush = win(gdi, "CreateSolidBrush", cfgCard)
	ui.headerBrush = win(gdi, "CreateSolidBrush", cfgHeader)
	ui.probeCtx, ui.probeCancel = context.WithCancel(context.Background())
	defer ui.probeCancel()
	const className = "DeskPingOfflineConfigurator"
	c := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), Proc: windows.NewCallback(wndProc), Instance: ui.instance,
		Icon: bigIcon, SmallIcon: smallIcon, Cursor: win(user, "LoadCursorW", 0, 32512), Bg: ui.bgBrush, ClassName: utf16Ptr(className)}
	if win(user, "RegisterClassExW", p(&c)) == 0 {
		return
	}
	const style = 0x02CA0000 // WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_CLIPCHILDREN
	area := rect{Right: int32(ui.px(700)), Bottom: int32(ui.px(526))}
	win(user, "AdjustWindowRect", p(&area), uintptr(style), 0)
	ui.root = win(user, "CreateWindowExW", 0, text(className), text("DeskPing · 客户端配置工具"), style,
		uintptr(0x80000000), 0, int(area.Right-area.Left), int(area.Bottom-area.Top), 0, 0, ui.instance, 0)
	if ui.root == 0 {
		return
	}
	win(user, "SendMessageW", ui.root, 0x0080, 1, bigIcon)
	win(user, "SendMessageW", ui.root, 0x0080, 0, smallIcon)
	dark := uint32(1)
	_, _, _ = dwmapi.NewProc("DwmSetWindowAttribute").Call(ui.root, 20, uintptr(unsafe.Pointer(&dark)), 4)
	pref := uint32(2)
	_, _, _ = dwmapi.NewProc("DwmSetWindowAttribute").Call(ui.root, 33, uintptr(unsafe.Pointer(&pref)), 4)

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
func (f *form) controlFont(class, value string, x, y, w, h int, style, font, id uintptr) uintptr {
	c := win(user, "CreateWindowExW", 0, text(class), text(value), style|0x50000000, f.px(x), f.px(y), f.px(w), f.px(h),
		f.root, id, f.instance, 0)
	if font == 0 {
		font = f.font
	}
	win(user, "SendMessageW", c, 0x0030, font, 1)
	return c
}
func (f *form) label(value string, x, y, w, h int) uintptr {
	return f.controlFont("Static", value, x, y, w, h, 0, f.fontBold, 0)
}
func (f *form) edit(value string, x, y, w int) uintptr {
	return f.controlFont("Edit", value, x, y, w, 26, 0x00810080, f.font, 0)
}
func (f *form) button(value string, x, y, w, h int, style, font, id uintptr) uintptr {
	return f.controlFont("Button", value, x, y, w, h, 0x00010000|style, font, id)
}
func (f *form) makeControls() {
	f.headerTitle = f.controlFont("Static", "DeskPing 客户端配置工具", 22, 14, 340, 24, 0, f.fontTitle, 0)
	f.headerSub = f.controlFont("Static", "选择同批未签名通用模板，配置仅写入新的 DeskPing.exe（不修改原模板）", 22, 40, 620, 18, 0, f.fontSmall, 0)

	f.label("通用模板", 32, 97, 96, 20)
	f.input = f.edit("", 136, 93, 434)
	f.button("浏览…", 580, 92, 88, 28, 0, f.font, selectInput)

	f.label("生成文件", 32, 132, 96, 20)
	f.output = f.edit("", 136, 128, 434)
	f.button("另存为…", 580, 127, 88, 28, 0, f.font, selectOutput)

	f.label("网关主机 / IP", 32, 194, 96, 20)
	f.host = f.edit("", 136, 190, 292)
	f.button("读取本机地址", 438, 189, 116, 28, 0, f.font, readLocal)
	f.label("端口", 564, 194, 36, 20)
	f.port = f.edit("8443", 602, 190, 66)

	f.controlFont("Static", "本机候选", 32, 229, 96, 20, 0, f.font, 0)
	f.localList = f.controlFont("ComboBox", "", 136, 225, 418, 155, 0x00210003, f.font, selectLocal)
	f.localApply = f.button("填入主机", 564, 225, 104, 28, 0, f.font, applyLocal)
	f.localHint = f.controlFont("Static", "仅在网关也运行在这台电脑时使用；请选择其他客户端能访问的地址。", 136, 258, 532, 32, 0, f.fontSmall, 0)
	win(user, "EnableWindow", f.localList, 0)
	win(user, "EnableWindow", f.localApply, 0)

	f.label("信任码（可选）", 32, 300, 100, 20)
	f.trustCode = f.edit("", 136, 296, 532)
	f.trustHint = f.controlFont("Static", "粘贴网关 DP1 信任码后，支持同网段自动发现与服务端静默自动升级。", 136, 327, 532, 32, 0, f.fontSmall, 0)

	f.label("显示时长（秒）", 32, 368, 100, 20)
	f.duration = f.edit("8", 136, 364, 84)
	f.sound = f.button("通知提示音", 242, 364, 140, 26, 3, f.font, 0)

	f.footerHint = f.controlFont("Static", "局域网 HTTP / WS 不加密；点击「生成 DeskPing.exe」将输出单文件可执行客户端。", 20, 440, 660, 22, 0, f.fontSmall, 0)
	f.button("测试连接", 20, 474, 124, 34, 0, f.font, 108)
	f.button("生成 "+defaultOutputName, 504, 474, 176, 34, 1, f.fontBold, generateOutput)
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
	set(f.output, filepath.Join(filepath.Dir(source), defaultOutputName))
}
func (f *form) choose(save bool) string {
	b := make([]uint16, 4096)
	act, label, extra := "GetOpenFileNameW", "选择同批通用客户端 EXE", uint32(0x1000)
	if save {
		act, label, extra = "GetSaveFileNameW", "保存为新的客户端 EXE", 0x0002
		name := filepath.Base(get(f.output))
		if name == "." || name == "" {
			name = defaultOutputName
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

func fillColor(dc uintptr, r rect, color uintptr) {
	oldBrush := win(gdi, "SelectObject", dc, win(gdi, "GetStockObject", 18))
	win(gdi, "SetDCBrushColor", dc, color)
	win(user, "FillRect", dc, p(&r), win(gdi, "GetStockObject", 18))
	win(gdi, "SelectObject", dc, oldBrush)
}

func drawCard(dc uintptr, r rect, radius int32, fillClr, borderClr uintptr) {
	oldBrush := win(gdi, "SelectObject", dc, win(gdi, "GetStockObject", 18))
	oldPen := win(gdi, "SelectObject", dc, win(gdi, "GetStockObject", 19))
	win(gdi, "SetDCBrushColor", dc, fillClr)
	win(gdi, "SetDCPenColor", dc, borderClr)
	win(gdi, "RoundRect", dc, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom), int(radius), int(radius))
	win(gdi, "SelectObject", dc, oldPen)
	win(gdi, "SelectObject", dc, oldBrush)
}

func paintConfigurator(hwnd uintptr) {
	var ps paintStruct
	dc := win(user, "BeginPaint", hwnd, p(&ps))
	if dc == 0 {
		return
	}
	defer win(user, "EndPaint", hwnd, p(&ps))
	var cr rect
	win(user, "GetClientRect", hwnd, p(&cr))
	w, h := cr.Right-cr.Left, cr.Bottom-cr.Top
	if w <= 0 || h <= 0 {
		return
	}
	px := func(v int) int32 { return int32(ui.px(v)) }
	render := func(target uintptr) {
		fillColor(target, rect{0, 0, w, h}, cfgBg)
		fillColor(target, rect{0, 0, w, px(68)}, cfgHeader)
		fillColor(target, rect{0, px(68), w, px(70)}, cfgAccent)
		drawCard(target, rect{px(18), px(80), w - px(18), px(166)}, px(10), cfgCard, cfgBorder)
		drawCard(target, rect{px(18), px(176), w - px(18), px(426)}, px(10), cfgCard, cfgBorder)
	}
	memDC := win(gdi, "CreateCompatibleDC", dc)
	var bmp uintptr
	if memDC != 0 {
		bmp = win(gdi, "CreateCompatibleBitmap", dc, int(w), int(h))
	}
	if memDC != 0 && bmp != 0 {
		oldBmp := win(gdi, "SelectObject", memDC, bmp)
		render(memDC)
		win(gdi, "BitBlt", dc, 0, 0, int(w), int(h), memDC, 0, 0, 0x00CC0020)
		win(gdi, "SelectObject", memDC, oldBmp)
		win(gdi, "DeleteObject", bmp)
		win(gdi, "DeleteDC", memDC)
		return
	}
	if memDC != 0 {
		win(gdi, "DeleteDC", memDC)
	}
	render(dc)
}

func wndProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		paintConfigurator(hwnd)
		return 0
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
				go func(ctx context.Context) {
					err := provision.Probe(ctx, params)
					if ctx.Err() != nil {
						return
					}
					probeResult <- err
					win(user, "PostMessageW", hwnd, 0x8008, 0, 0)
				}(ui.probeCtx)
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
		switch l {
		case ui.headerTitle:
			win(gdi, "SetTextColor", w, cfgHeaderFg)
			win(gdi, "SetBkMode", w, 2)
			win(gdi, "SetBkColor", w, cfgHeader)
			return ui.headerBrush
		case ui.headerSub:
			win(gdi, "SetTextColor", w, cfgHeaderMu)
			win(gdi, "SetBkMode", w, 2)
			win(gdi, "SetBkColor", w, cfgHeader)
			return ui.headerBrush
		case ui.footerHint:
			win(gdi, "SetTextColor", w, cfgMuted)
			return ui.bgBrush
		case ui.localHint, ui.trustHint:
			win(gdi, "SetTextColor", w, cfgMuted)
			return ui.cardBrush
		default:
			win(gdi, "SetTextColor", w, cfgText)
			return ui.cardBrush
		}
	case 0x0002: // WM_DESTROY
		if ui.probeCancel != nil {
			ui.probeCancel()
		}
		for _, obj := range []uintptr{ui.fontTitle, ui.fontBold, ui.font, ui.fontSmall, ui.bgBrush, ui.cardBrush, ui.headerBrush} {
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
