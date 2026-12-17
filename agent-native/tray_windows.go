package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel = windows.NewLazySystemDLL("kernel32.dll")
	user32 = windows.NewLazySystemDLL("user32.dll")
	shell  = windows.NewLazySystemDLL("shell32.dll")
	gdi    = windows.NewLazySystemDLL("gdi32.dll")
	active *tray
)

//go:embed licenses/*.txt
var notices embed.FS

func showLicenses(hwnd uintptr) {
	entries, _ := notices.ReadDir("licenses")
	var text strings.Builder
	for _, entry := range entries {
		data, err := notices.ReadFile("licenses/" + entry.Name())
		if err != nil {
			continue
		}
		text.WriteString(entry.Name() + "\n\n" + string(data) + "\n\n")
	}
	call(user32, "MessageBoxW", hwnd, ptr(utf16(text.String())), ptr(utf16("DeskPing 第三方许可")), 0x40)
}

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type message struct {
	HWND    uintptr
	Msg     uint32
	W, L    uintptr
	Time    uint32
	Pt      point
	Private uint32
}
type wndClass struct {
	Size, Style                    uint32
	Proc                           uintptr
	ClsExtra, WndExtra             int32
	Inst, Icon, Cursor, Background uintptr
	MenuName, ClassName            *uint16
	IconSmall                      uintptr
}
type notifyIcon struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, StateMask    uint32
	Info                [256]uint16
	Version             uint32
	Title               [64]uint16
	InfoFlags           uint32
	GUID                [16]byte
	BalloonIcon         uintptr
}
type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}

const (
	wmClose       = 0x0010
	wmPaint       = 0x000F
	wmTimer       = 0x0113
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmUser        = 0x8000 + 20
	wmTray        = wmUser + 1
	wsPopup       = 0x80000000
	exStylesPopup = 0x08000000 | 0x00000080 | 0x00000008 // no activate, tool window, topmost
)

type uiEvent struct {
	status *string
	prefs  *settings
	notice *notice
}
type card struct {
	n        notice
	wnd      uintptr
	elapsed  time.Duration
	duration time.Duration
	sample   time.Time
}

type tray struct {
	root           uintptr
	events         chan uiEvent
	cards          []*card
	queue          []notice
	history        []notice
	shown          map[string]bool
	order          []string
	status         string
	pref           settings
	cancel         context.CancelFunc
	noAutostart    bool
	exe            string
	icon           notifyIcon
	dpi            int32
	taskbarRestart uintptr
}

// Wrapper functions use only in-box Win32 DLLs.
func call(dll *windows.LazyDLL, proc string, args ...any) uintptr {
	words := make([]uintptr, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case uintptr:
			words[i] = v
		case int:
			words[i] = uintptr(v)
		case unsafe.Pointer:
			words[i] = uintptr(v)
		default:
			panic("unsupported Win32 parameter")
		}
	}
	result, _, _ := dll.NewProc(proc).Call(words...)
	runtime.KeepAlive(args)
	return result
}
func ptr[T any](p *T) unsafe.Pointer { return unsafe.Pointer(p) }
func utf16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

func register(winClass string, inst uintptr, proc uintptr, icon uintptr) error {
	c := wndClass{
		Size: uint32(unsafe.Sizeof(wndClass{})), Proc: proc, Inst: inst, Icon: icon,
		Cursor: call(user32, "LoadCursorW", 0, 32512), ClassName: utf16(winClass),
	}
	if call(user32, "RegisterClassExW", ptr(&c)) == 0 {
		return errors.New("cannot register desktop window class")
	}
	runtime.KeepAlive(c)
	return nil
}

func main() {
	// Only launched by the interactive user. Network I/O never runs on this Win32 thread.
	runtime.LockOSThread()
	flagNoAutostart := flag.Bool("no-autostart", false, "don't modify user startup; for testing")
	stateDir := flag.String("state-dir", "", "use an isolated directory for local notification preferences")
	flag.Parse()

	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	if *stateDir == "" {
		if appdata := os.Getenv("LOCALAPPDATA"); appdata != "" {
			*stateDir = filepath.Join(appdata, "DeskPing")
		}
	}
	mutex, _, have := kernel.NewProc("CreateMutexW").Call(0, 1, uintptr(unsafe.Pointer(utf16("DeskPingAgentSingleInstance"))))
	if mutex == 0 {
		return
	}
	defer call(kernel, "CloseHandle", mutex)
	if have == syscall.ERROR_ALREADY_EXISTS {
		return
	}

	cfgPath := filepath.Join(dir, "config.json")
	cfg, configErr := loadConfigFile(cfgPath)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{
		events: make(chan uiEvent, 512), shown: make(map[string]bool), status: "正在启动",
		noAutostart: *flagNoAutostart, exe: exe, cancel: cancel, pref: effectivePolicy(cfg, *stateDir), dpi: 96,
	}
	active = ui
	if err := ui.setup(); err != nil {
		log.Print(err)
		call(user32, "MessageBoxW", 0, ptr(utf16("DeskPing 无法初始化 Windows 托盘。")), ptr(utf16("DeskPing")), 0x10)
		return
	}

	if configErr != nil {
		ui.setStatus(configError(configErr))
	} else if name := windowsUsername(); name == "" {
		ui.setStatus("无法读取当前 Windows 用户")
	} else {
		machine, _ := os.Hostname()
		conn := client{cfg: cfg, path: cfgPath, state: *stateDir, user: name, machine: machine}
		conn.ui = hooks{
			status: func(s string) { ui.post(ctx, uiEvent{status: &s}) },
			prefs:  func(s settings) { ui.post(ctx, uiEvent{prefs: &s}) },
			notify: func(n notice) { ui.post(ctx, uiEvent{notice: &n}) },
		}
		go conn.run(ctx)
	}
	if configErr == nil && cfg.valid() {
		ui.firstAutostart()
	}
	var m message
	for {
		result := int32(call(user32, "GetMessageW", ptr(&m), 0, 0, 0))
		if result <= 0 {
			break
		}
		call(user32, "TranslateMessage", ptr(&m))
		call(user32, "DispatchMessageW", ptr(&m))
	}
}

func windowsUsername() string {
	var username [257]uint16
	length := uint32(len(username))
	if call(windows.NewLazySystemDLL("advapi32.dll"), "GetUserNameW", ptr(&username[0]), ptr(&length)) == 0 {
		return ""
	}
	return syscall.UTF16ToString(username[:])
}

func (t *tray) setup() error {
	call(user32, "SetProcessDPIAware")
	dc := call(user32, "GetDC", 0)
	if dc != 0 {
		if dpi := int32(call(gdi, "GetDeviceCaps", dc, 88)); dpi >= 96 && dpi <= 480 {
			t.dpi = dpi
		}
		call(user32, "ReleaseDC", 0, dc)
	}
	inst := call(kernel, "GetModuleHandleW", 0)
	icon := call(user32, "LoadIconW", 0, 32516)
	class := "DeskPingNativeTray"
	if err := register(class, inst, syscall.NewCallback(windowProc), icon); err != nil {
		return err
	}
	if err := register("DeskPingNativeCard", inst, syscall.NewCallback(windowProc), icon); err != nil {
		return err
	}
	// Hidden top-level window, not HWND_MESSAGE, so Explorer restart is observable.
	root := call(user32, "CreateWindowExW", 0, ptr(utf16(class)), ptr(utf16("DeskPing")), 0,
		0, 0, 0, 0, 0, 0, inst, 0)
	if root == 0 {
		return errors.New("cannot create desktop tray window")
	}
	t.root = root
	t.taskbarRestart = call(user32, "RegisterWindowMessageW", ptr(utf16("TaskbarCreated")))
	t.icon = notifyIcon{Size: uint32(unsafe.Sizeof(notifyIcon{})), Window: root, ID: 1, Flags: 7, Callback: wmTray, Icon: icon}
	t.tipText(t.status)
	if call(shell, "Shell_NotifyIconW", 0, ptr(&t.icon)) == 0 {
		return errors.New("cannot register tray icon")
	}
	call(user32, "SetTimer", root, 1, 100, 0)
	return nil
}

func (t *tray) post(ctx context.Context, e uiEvent) {
	select {
	case t.events <- e:
		call(user32, "PostMessageW", t.root, wmUser, 0, 0)
	case <-ctx.Done():
	}
}

func (t *tray) tipText(s string) {
	buf, _ := syscall.UTF16FromString("DeskPing - " + strings.ReplaceAll(s, "\x00", ""))
	t.icon.Tip = [128]uint16{}
	copy(t.icon.Tip[:127], buf)
}

func (t *tray) setStatus(s string) {
	t.status = s
	t.tipText(s)
	call(shell, "Shell_NotifyIconW", 1, ptr(&t.icon))
}

func windowProc(hwnd, msg, w, l uintptr) uintptr {
	t := active
	if t == nil {
		return call(user32, "DefWindowProcW", hwnd, msg, w, l)
	}
	if hwnd == t.root {
		switch msg {
		case wmUser:
			t.drain()
			return 0
		case wmTimer:
			t.tick()
			return 0
		case wmTray:
			if l == wmRButtonUp || l == wmLButtonUp {
				t.menu()
			}
			return 0
		case wmClose:
			call(user32, "DestroyWindow", hwnd)
			return 0
		case wmDestroy:
			call(user32, "KillTimer", hwnd, 1)
			call(shell, "Shell_NotifyIconW", 2, ptr(&t.icon))
			t.cancel()
			call(user32, "PostQuitMessage", 0)
			return 0
		}
		if msg != 0 && msg == t.taskbarRestart {
			call(shell, "Shell_NotifyIconW", 0, ptr(&t.icon))
			return 0
		}
	} else {
		for _, c := range t.cards {
			if c.wnd != hwnd {
				continue
			}
			switch msg {
			case wmPaint:
				t.paint(c)
				return 0
			case 0x21: // WM_MOUSEACTIVATE, consume no focus but allow click.
				return 3
			case wmLButtonUp:
				width, _ := t.size(c.n)
				x, y := int32(int16(l&0xffff)), int32(int16((l>>16)&0xffff))
				if x >= width-t.px(40) && y <= t.px(32) {
					t.closeCard(c)
				} else if c.n.URL != "" && t.open(c.n.URL) {
					t.closeCard(c)
				}
				return 0
			case wmClose:
				t.closeCard(c)
				return 0
			}
			break
		}
	}
	return call(user32, "DefWindowProcW", hwnd, msg, w, l)
}

func (t *tray) drain() {
	for i := 0; i < 64; i++ {
		select {
		case e := <-t.events:
			if e.status != nil {
				t.setStatus(*e.status)
			}
			if e.prefs != nil {
				t.pref = *e.prefs
			}
			if e.notice != nil {
				t.enqueue(*e.notice)
			}
		default:
			return
		}
	}
	if len(t.events) > 0 {
		call(user32, "PostMessageW", t.root, wmUser, 0, 0)
	}
}

func (t *tray) enqueue(n notice) {
	if n.expired() {
		return
	}
	if t.shown[n.ID] {
		if n.Displayed != nil {
			n.Displayed()
		}
		return
	}
	for i := range t.queue {
		if t.queue[i].ID == n.ID {
			t.queue[i].Displayed = n.Displayed
			return
		}
	}
	if len(t.queue) >= 512 {
		return
	} // No ACK; server retains it for the next registration.
	t.queue = append(t.queue, n)
	t.displayPending()
}

func (t *tray) displayPending() {
	for len(t.cards) < 3 && len(t.queue) > 0 {
		n := t.queue[0]
		if n.expired() {
			t.queue = t.queue[1:]
			continue
		}
		width, height := t.size(n)
		inst := call(kernel, "GetModuleHandleW", 0)
		wnd := call(user32, "CreateWindowExW", exStylesPopup, ptr(utf16("DeskPingNativeCard")), ptr(utf16(n.Title)),
			uintptr(wsPopup), 0, 0, uintptr(width), uintptr(height), 0, 0, inst, 0)
		if wnd == 0 {
			return
		} // Retry later; do not ACK a card that did not open.
		t.queue = t.queue[1:]
		c := &card{n: n, wnd: wnd, sample: time.Now(), duration: time.Duration(t.pref.Duration) * time.Second}
		t.cards = append(t.cards, c)
		t.relayout()
		call(user32, "ShowWindow", wnd, 4) // SW_SHOWNOACTIVATE
		call(user32, "UpdateWindow", wnd)
		if call(user32, "IsWindowVisible", wnd) == 0 {
			t.cards = t.cards[:len(t.cards)-1]
			call(user32, "DestroyWindow", wnd)
			t.queue = append([]notice{n}, t.queue...)
			return
		}
		t.shown[n.ID] = true
		t.order = append(t.order, n.ID)
		if len(t.order) > 500 {
			delete(t.shown, t.order[0])
			t.order = t.order[1:]
		}
		hist := n
		hist.Displayed = nil
		t.history = append([]notice{hist}, t.history...)
		if len(t.history) > 20 {
			t.history = t.history[:20]
		}
		if t.pref.Sound {
			call(user32, "MessageBeep", 0x40)
		}
		if n.Displayed != nil {
			n.Displayed()
		}
	}
}

func (t *tray) closeCard(c *card) {
	for i, other := range t.cards {
		if c == other {
			t.cards = append(t.cards[:i], t.cards[i+1:]...)
			break
		}
	}
	call(user32, "DestroyWindow", c.wnd)
	t.relayout()
}

func (t *tray) tick() {
	var cursor point
	within := call(user32, "GetCursorPos", ptr(&cursor)) != 0
	now := time.Now()
	for i := len(t.cards) - 1; i >= 0; i-- {
		c := t.cards[i]
		if c.n.sticky() {
			continue
		}
		var area rect
		call(user32, "GetWindowRect", c.wnd, ptr(&area))
		if !within || cursor.X < area.Left || cursor.X >= area.Right || cursor.Y < area.Top || cursor.Y >= area.Bottom {
			c.elapsed += now.Sub(c.sample)
		}
		c.sample = now
		if c.elapsed >= c.duration {
			t.closeCard(c)
		} else {
			call(user32, "InvalidateRect", c.wnd, 0, 0)
		}
	}
	t.displayPending()
}

func (t *tray) px(n int32) int32 { return n * t.dpi / 96 }
func (t *tray) size(n notice) (int32, int32) {
	if n.Body == "" {
		return t.px(360), t.px(92)
	}
	return t.px(360), t.px(118)
}
func (t *tray) relayout() {
	var work rect
	if call(user32, "SystemParametersInfoW", 48, 0, ptr(&work), 0) == 0 {
		work.Right = int32(call(user32, "GetSystemMetrics", 0))
		work.Bottom = int32(call(user32, "GetSystemMetrics", 1))
	}
	y := work.Bottom - t.px(16)
	for _, c := range t.cards {
		width, height := t.size(c.n)
		y -= height
		call(user32, "SetWindowPos", c.wnd, ^uintptr(0), uintptr(max(work.Left, work.Right-width-t.px(16))),
			uintptr(max(work.Top, y)), uintptr(width), uintptr(height), 0x0010)
		y -= t.px(10)
	}
}

func rgb(red, green, blue uintptr) uintptr { return red | green<<8 | blue<<16 }
func fill(dc uintptr, area rect, color uintptr) {
	brush := call(gdi, "CreateSolidBrush", color)
	if brush != 0 {
		call(user32, "FillRect", dc, ptr(&area), brush)
		call(gdi, "DeleteObject", brush)
	}
}
func draw(dc uintptr, content string, area rect, color, style uintptr) {
	call(gdi, "SetTextColor", dc, color)
	call(user32, "DrawTextW", dc, ptr(utf16(content)), ^uintptr(0), ptr(&area), style)
}
func (t *tray) paint(c *card) {
	var paint paintStruct
	dc := call(user32, "BeginPaint", c.wnd, ptr(&paint))
	if dc == 0 {
		return
	}
	defer call(user32, "EndPaint", c.wnd, ptr(&paint))
	w, h := t.size(c.n)
	p := t.px
	tone := rgb(45, 106, 192)
	switch c.n.Level {
	case "error":
		tone = rgb(184, 49, 49)
	case "warning":
		tone = rgb(159, 99, 13)
	case "success":
		tone = rgb(30, 132, 75)
	}
	fill(dc, rect{0, 0, w, h}, rgb(255, 255, 255))
	fill(dc, rect{0, 0, p(5), h}, tone)
	call(gdi, "SetBkMode", dc, 1)
	call(gdi, "SelectObject", dc, call(gdi, "GetStockObject", 17))
	const single = 0x20 | 0x800 | 0x8000
	draw(dc, c.n.Title, rect{p(17), p(10), w - p(42), p(31)}, rgb(32, 36, 46), single)
	draw(dc, "×", rect{w - p(30), p(8), w - p(8), p(29)}, rgb(70, 76, 89), single)
	if c.n.Body != "" {
		draw(dc, c.n.Body, rect{p(17), p(37), w - p(16), h - p(30)}, rgb(55, 64, 78), 0x10|0x800|0x40000)
	}
	draw(dc, c.n.App+" · "+c.n.Received.Format("15:04"), rect{p(17), h - p(23), w - p(114), h - p(5)}, rgb(93, 99, 112), single)
	if c.n.URL != "" {
		draw(dc, "打开报告 →", rect{w - p(107), h - p(23), w - p(9), h - p(5)}, tone, single|2)
	}
	if !c.n.sticky() {
		remaining := max(0, 1-float64(c.elapsed)/float64(c.duration))
		fill(dc, rect{0, h - p(3), int32(float64(w) * remaining), h}, tone)
	}
}

func (t *tray) open(uri string) bool {
	if uri = reportURL(uri); uri == "" {
		return false
	}
	return call(shell, "ShellExecuteW", t.root, ptr(utf16("open")), ptr(utf16(uri)), 0, 0, 1) > 32
}

func (t *tray) menu() {
	menu := call(user32, "CreatePopupMenu")
	if menu == 0 {
		return
	}
	defer call(user32, "DestroyMenu", menu)
	call(user32, "AppendMenuW", menu, 1, 0, ptr(utf16("状态："+t.status)))
	call(user32, "AppendMenuW", menu, 0x800, 0, 0)
	snapshot := append([]notice(nil), t.history...)
	for i, n := range snapshot {
		flags := uintptr(0)
		if n.URL == "" {
			flags = 1
		}
		call(user32, "AppendMenuW", menu, flags, uintptr(100+i), ptr(utf16(n.Received.Format("15:04")+" "+n.Title)))
	}
	if len(t.history) > 0 {
		call(user32, "AppendMenuW", menu, 0x800, 0, 0)
	}
	if !t.noAutostart {
		flags := uintptr(0)
		if t.autostart() {
			flags = 8
		}
		call(user32, "AppendMenuW", menu, flags, 1, ptr(utf16("开机自启")))
	}
	call(user32, "AppendMenuW", menu, 0, 3, ptr(utf16("第三方许可")))
	call(user32, "AppendMenuW", menu, 0, 2, ptr(utf16("退出")))
	var pt point
	call(user32, "GetCursorPos", ptr(&pt))
	call(user32, "SetForegroundWindow", t.root)
	chosen := call(user32, "TrackPopupMenu", menu, 0x100|2, uintptr(pt.X), uintptr(pt.Y), 0, t.root, 0)
	call(user32, "PostMessageW", t.root, 0, 0, 0)
	switch {
	case chosen == 1 && !t.noAutostart:
		if err := t.setAutostart(!t.autostart()); err != nil {
			t.setStatus("无法更新自启动")
		}
	case chosen == 3:
		showLicenses(t.root)
	case chosen == 2:
		call(user32, "PostMessageW", t.root, wmClose, 0, 0)
	case chosen >= 100 && chosen-100 < uintptr(len(snapshot)):
		t.open(snapshot[chosen-100].URL)
	}
}

const runKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"

func (t *tray) autostart() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetStringValue("DeskPing")
	return err == nil && strings.EqualFold(value, "\""+t.exe+"\"")
}
func (t *tray) setAutostart(enable bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if enable {
		return key.SetStringValue("DeskPing", "\""+t.exe+"\"")
	}
	value, _, err := key.GetStringValue("DeskPing")
	if err == nil && strings.EqualFold(value, "\""+t.exe+"\"") {
		return key.DeleteValue("DeskPing")
	}
	return nil
}
func (t *tray) firstAutostart() {
	if t.noAutostart {
		return
	}
	marker := filepath.Join(filepath.Dir(t.exe), ".autostart-initialized")
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		return
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err == nil {
		_, _, present := key.GetStringValue("DeskPing")
		key.Close()
		if present == nil {
			return
		} // Do not replace an existing agent's startup choice on first launch.
	}
	if err := t.setAutostart(true); err == nil {
		_ = os.WriteFile(marker, []byte("1"), 0600)
	}
}
