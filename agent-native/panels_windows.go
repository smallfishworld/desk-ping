package main

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"deskping/nativeagent/internal/provision"
	"golang.org/x/sys/windows"
)

type settingsWindow struct {
	hwnd, info, host, port, duration, historyDays, sound, sysNotify, result, test, save, headerTitle, headerSub uintptr
	pending                                                                                                     *probeOutcome
}

type probeOutcome struct {
	cfg  config
	save bool
	err  error
}

func (t *tray) connect() {
	if t.disconnect != nil {
		t.disconnect()
	}
	t.generation++
	generation := t.generation
	if t.configErr != nil {
		t.setStatus(configError(t.configErr))
		return
	}
	user := windowsUsername()
	if user == "" {
		t.setStatus("无法读取当前 Windows 用户")
		return
	}
	if !t.cfg.valid() {
		t.setStatus("右键托盘，在网关与通知设置中填写地址")
		return
	}
	ctx, cancel := context.WithCancel(t.ctx)
	t.disconnect = cancel
	machine, _ := os.Hostname()
	c := &client{cfg: t.cfg, user: user, machine: machine, exePath: t.exe, noAutostart: t.noAutostart}
	c.ui = hooks{
		status:  func(s string) { t.post(ctx, uiEvent{generation: generation, status: &s}) },
		notify:  func(n notice) { t.post(ctx, uiEvent{generation: generation, notice: &n}) },
		policy:  func(p clientPolicy) { t.post(ctx, uiEvent{generation: generation, policy: &p}) },
		restart: func() { t.post(ctx, uiEvent{generation: generation, restart: true}) },
	}
	go c.run(ctx)
}

func put(h uintptr, s string) {
	call(user32, "SetWindowTextW", h, ptr(utf16(s)))
}

func value(h uintptr) string {
	var b [1024]uint16
	call(user32, "GetWindowTextW", h, ptr(&b[0]), len(b))
	return strings.TrimSpace(windows.UTF16ToString(b[:]))
}

func send(h uintptr, m, w int, l any) uintptr {
	return call(user32, "SendMessageW", h, m, w, l)
}

func (t *tray) panel(title string, width, height int) uintptr {
	return t.panelTheme(title, width, height, true)
}

func (t *tray) panelTheme(title string, width, height int, darkTitlebar bool) uintptr {
	inst := call(kernel, "GetModuleHandleW", 0)
	d := func(n int) int { return n * int(t.dpi) / 96 }
	style := uintptr(0x02ca0000) // WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_CLIPCHILDREN
	area := rect{Right: int32(d(width)), Bottom: int32(d(height))}
	call(user32, "AdjustWindowRect", ptr(&area), style, 0)
	h := call(user32, "CreateWindowExW", 0, ptr(utf16("DeskPingPanel")), ptr(utf16(title)), style,
		uintptr(0x80000000), 0, int(area.Right-area.Left), int(area.Bottom-area.Top), 0, 0, inst, 0)
	applyWindowChromeTheme(h, t.bigIcon, t.smallIcon, darkTitlebar)
	return h
}

func (t *tray) controlFont(parent uintptr, class, title string, style, font uintptr, id, x, y, width, height int) uintptr {
	d := func(n int) int { return n * int(t.dpi) / 96 }
	h := call(user32, "CreateWindowExW", 0, ptr(utf16(class)), ptr(utf16(title)), style|0x50000000,
		d(x), d(y), d(width), d(height), parent, id, call(kernel, "GetModuleHandleW", 0), 0)
	if font == 0 {
		font = t.fontBody
	}
	if font == 0 {
		font = call(gdi, "GetStockObject", 17)
	}
	send(h, 0x30, int(font), 1)
	return h
}

func (t *tray) control(parent uintptr, class, title string, style uintptr, id, x, y, width, height int) uintptr {
	return t.controlFont(parent, class, title, style, t.fontBody, id, x, y, width, height)
}

func raisePanel(h uintptr) {
	call(user32, "ShowWindow", h, 9)
	call(user32, "SetForegroundWindow", h)
}

func (t *tray) historyChanged() {
	t.scheduleHistorySave()
	t.renderHistory()
}

func (t *tray) markRead(id string) {
	if t.history.mark(id) {
		t.scheduleHistorySave()
		if t.center.hwnd != 0 {
			if i := t.history.index(id); i >= 0 {
				t.renderCenterHeader()
				t.renderHistoryRow(i)
				if t.center.selected == id {
					t.renderCenterDetail()
				}
				return
			}
			t.renderHistory()
		}
	}
}

func (t *tray) migrated() bool {
	machine, _ := os.Hostname()
	r, err := loadTrustedRoutes(t.cfg.TrustCode, "", windowsUsername(), machine)
	return err != nil || (r != nil && r.latest.Sequence > 0)
}

func (t *tray) updateInfo() {
	if t.options.hwnd == 0 {
		return
	}
	source := t.source
	machine, _ := os.Hostname()
	r, err := loadTrustedRoutes(t.cfg.TrustCode, "", windowsUsername(), machine)
	if err != nil || (r != nil && r.latest.Sequence > 0) {
		source = "受信迁移（地址由管理员管理）"
		if err == nil {
			put(t.options.host, r.latest.Host)
			put(t.options.port, strconv.Itoa(r.latest.Port))
		}
		for _, h := range []uintptr{t.options.host, t.options.port, t.options.test} {
			call(user32, "EnableWindow", h, 0)
		}
	}
	last := "尚未连接"
	if !t.connectedAt.IsZero() {
		last = t.connectedAt.Format("01-02 15:04:05")
	}
	ver := "v" + normalizeUpgradeVersion(agentVersion)
	put(t.options.info, t.status+"  ("+ver+")\r\n"+windowsUsername()+"  ·  "+source+"  ·  最近连接 "+last)
	call(user32, "InvalidateRect", t.options.hwnd, 0, 0)
}

func (t *tray) showSettings() {
	s := &t.options
	if s.hwnd == 0 {
		s.hwnd = t.panel("DeskPing · 网关与通知设置", 580, 444)
		if s.hwnd == 0 {
			return
		}
		h := s.hwnd
		s.headerTitle = t.controlFont(h, "Static", "网关与通知设置", 0, t.fontTitle, 0, 22, 14, 300, 24)
		s.headerSub = t.controlFont(h, "Static", "配置局域网网关、Windows 系统通知、提示音与历史清理周期", 0, t.fontSmall, 0, 22, 40, 480, 18)

		s.info = t.control(h, "Static", "", 0x80, 0, 42, 86, 506, 40)
		t.controlFont(h, "Static", "网关主机名或 IP", 0, t.fontBold, 0, 30, 154, 300, 20)
		t.controlFont(h, "Static", "API / WS 端口", 0, t.fontBold, 0, 434, 154, 114, 20)
		s.host = t.control(h, "Edit", t.cfg.Host, 0x810080, 0, 30, 177, 390, 28)
		s.port = t.control(h, "Edit", strconv.Itoa(t.cfg.Port), 0x812080, 0, 434, 177, 114, 28)

		t.controlFont(h, "Static", "浮窗时长（3–60 秒）", 0, t.fontBold, 0, 30, 218, 150, 20)
		t.controlFont(h, "Static", "记录保留（1–3650 天）", 0, t.fontBold, 0, 204, 218, 170, 20)
		s.duration = t.control(h, "Edit", strconv.Itoa(t.cfg.Duration), 0x812080, 0, 30, 241, 130, 28)
		s.historyDays = t.control(h, "Edit", strconv.Itoa(t.cfg.historyRetentionDays()), 0x812080, 0, 204, 241, 130, 28)
		s.sound = t.control(h, "Button", "通知提示音", 0x10003, 0, 384, 241, 150, 28)
		applyDarkCheckboxTheme(s.sound)
		if t.cfg.Sound {
			send(s.sound, 0xf1, 1, 0)
		}
		s.sysNotify = t.control(h, "Button", "使用 Windows 系统通知（操作中心）", 0x10003, 0, 30, 286, 380, 28)
		applyDarkCheckboxTheme(s.sysNotify)
		if t.cfg.systemNotifyEnabled() {
			send(s.sysNotify, 0xf1, 1, 0)
		}
		s.result = t.control(h, "Static", "只连接可信局域网。更改地址时将先验证，再保存并重新连接。", 0, 0, 20, 344, 540, 40)
		s.test = t.controlFont(h, "Button", "测试连接", 0x0001000B, t.fontBody, 21, 20, 394, 128, 34)
		s.save = t.controlFont(h, "Button", "保存设置", 0x0001000B, t.fontBold, 22, 432, 394, 128, 34)
	}
	t.updateInfo()
	raisePanel(s.hwnd)
}

func (t *tray) checkOptions(save bool) {
	s := &t.options
	if s.pending != nil {
		return
	}
	if t.configErr != nil {
		put(s.result, "配置文件异常，请先检查个人设置或重新生成客户端。")
		return
	}
	next := t.cfg
	if call(user32, "IsWindowEnabled", s.host) != 0 {
		next.Host = value(s.host)
		next.Port, _ = strconv.Atoi(value(s.port))
	}
	next.Duration, _ = strconv.Atoi(value(s.duration))
	days, daysErr := strconv.Atoi(value(s.historyDays))
	if daysErr != nil || days < minHistoryDays || days > maxHistoryDays {
		put(s.result, "记录保留天数必须是 1–3650 的整数")
		return
	}
	next.HistoryDays = &days
	next.Sound = send(s.sound, 0xf0, 0, 0) == 1
	sysOn := send(s.sysNotify, 0xf0, 0, 0) == 1
	next.SystemNotify = &sysOn
	p := provision.Parameters{Host: next.Host, Port: next.Port, Duration: next.Duration, Sound: next.Sound, TrustCode: next.TrustCode}
	if _, err := p.Validate(); err != nil {
		put(s.result, err.Error())
		return
	}
	out := &probeOutcome{cfg: next, save: save}
	s.pending = out
	if save && next.Host == t.cfg.Host && next.Port == t.cfg.Port {
		t.applyProbe(out)
		return
	}
	if t.migrated() {
		s.pending = nil
		put(s.result, "已启用受信迁移，请联系管理员调整网关地址。")
		return
	}
	put(s.result, "正在验证地址和协议…")
	for _, h := range []uintptr{s.host, s.port, s.duration, s.historyDays, s.sound, s.sysNotify, s.test, s.save} {
		call(user32, "EnableWindow", h, 0)
	}
	go func() {
		out.err = provision.Probe(t.ctx, p)
		t.post(t.ctx, uiEvent{probe: out})
	}()
}

func (t *tray) applyClientPolicy(p clientPolicy) {
	if !p.valid() {
		return
	}
	// Respect user's local customization unless admin explicitly pushed a newer forced revision.
	if t.source == "个人设置" {
		if !p.Force || p.Rev <= t.cfg.PolicyRev {
			return
		}
	}
	sysNotify := p.SystemNotify
	days := p.HistoryDays
	t.cfg.Duration = p.DurationSec
	t.cfg.Sound = p.Sound
	t.cfg.SystemNotify = &sysNotify
	t.cfg.HistoryDays = &days
	if p.Rev > t.cfg.PolicyRev {
		t.cfg.PolicyRev = p.Rev
	}
	t.pref = settings{
		Duration:     p.DurationSec,
		Sound:        p.Sound,
		SystemNotify: p.SystemNotify,
		HistoryDays:  p.HistoryDays,
	}
	if p.Force && t.prefsPath != "" && t.cfg.valid() {
		if savePreferences(t.prefsPath, t.cfg) == nil {
			t.source = "个人设置"
		}
	}
	t.pruneHistory()
	t.renderCenterHeader()
	if t.options.hwnd != 0 {
		put(t.options.duration, strconv.Itoa(t.pref.Duration))
		put(t.options.historyDays, strconv.Itoa(t.pref.HistoryDays))
		soundVal := 0
		if t.pref.Sound {
			soundVal = 1
		}
		sysVal := 0
		if t.pref.SystemNotify {
			sysVal = 1
		}
		send(t.options.sound, 0xf1, soundVal, 0)
		send(t.options.sysNotify, 0xf1, sysVal, 0)
		t.updateInfo()
	}
}

func (t *tray) applyProbe(out *probeOutcome) {
	s := &t.options
	if s.pending != out || s.hwnd == 0 {
		return
	}
	s.pending = nil
	for _, h := range []uintptr{s.duration, s.historyDays, s.sound, s.sysNotify, s.save} {
		call(user32, "EnableWindow", h, 1)
	}
	locked := t.migrated()
	if !locked {
		call(user32, "EnableWindow", s.test, 1)
		call(user32, "EnableWindow", s.host, 1)
		call(user32, "EnableWindow", s.port, 1)
	}
	if out.err != nil {
		put(s.result, out.err.Error()+"。未改变原配置。")
		return
	}
	if !out.save {
		put(s.result, "连接验证通过。点击保存设置后生效。")
		return
	}
	changed := out.cfg.Host != t.cfg.Host || out.cfg.Port != t.cfg.Port
	if changed && locked {
		put(s.result, "管理员已迁移网关，地址未修改。")
		return
	}
	if err := savePreferences(t.prefsPath, out.cfg); err != nil {
		put(s.result, "保存失败，未修改当前连接。请检查用户目录权限。")
		return
	}
	t.cfg, t.source = out.cfg, "个人设置"
	t.pref = settings{Duration: t.cfg.Duration, Sound: t.cfg.Sound, SystemNotify: t.cfg.systemNotifyEnabled(), HistoryDays: t.cfg.historyRetentionDays()}
	t.pruneHistory()
	t.renderCenterHeader()
	if changed {
		t.queue = nil
		t.connect()
	}
	t.updateInfo()
	put(s.result, "设置已保存，新配置将应用于后续通知。")
}

func (t *tray) paintPanel(hwnd uintptr) {
	paintBuffered(hwnd, func(dc uintptr, w, h int32) {
		if hwnd == t.center.hwnd {
			t.paintCenterBackground(dc, w, h)
			return
		}
		p := t.px
		fillGradient(dc, rect{0, 0, w, h}, clrBg, clrBgBot, false)
		fillGradient(dc, rect{0, 0, w, p(68)}, clrHeader, clrHeaderBot, false)
		drawFeatheredDivider(dc, 0, p(67), w, clrDivider, clrHeaderGlow)
		if hwnd == t.options.hwnd {
			drawGradientRoundedBox(dc, rect{p(18), p(78), w - p(18), p(134)}, p(10), clrCard, clrCardBot, clrBorder, false)
			drawGradientRoundedBox(dc, rect{p(18), p(144), w - p(18), p(332)}, p(10), clrCard, clrCardBot, clrBorder, false)
			dotColor := clrWarnBar
			if strings.HasPrefix(t.status, "已连接 ") {
				dotColor = clrSuccessBar
			}
			drawCircle(dc, p(31), p(106), p(5), dotColor)
		}
	})
}

func (t *tray) drawSettingsButton(dis *drawItemStruct) uintptr {
	if dis == nil || dis.HDC == 0 || dis.CtlType != 4 {
		return 0
	}
	p := t.px
	r := dis.RcItem
	pressed := (dis.ItemState & 1) != 0
	disabled := (dis.ItemState & 4) != 0
	label := value(dis.HwndItem)
	fillFast(dis.HDC, r, clrBgBot)
	if dis.CtlID == 22 { // 保存设置 (primary aurora gradient)
		if disabled {
			drawRoundedBox(dis.HDC, r, p(8), clrDisabledBg, clrDivider)
			oldFont := call(gdi, "SelectObject", dis.HDC, t.fontOrStock(t.fontBold))
			draw(dis.HDC, label, r, clrDisabledFg, 0x0825)
			call(gdi, "SelectObject", dis.HDC, oldFont)
		} else {
			c1, c2, bdr := clrAccentTop, clrAccentEnd, clrAccent
			if pressed {
				c1, c2, bdr = clrAccentPrs, clrAccentEnd, clrAccentPrs
			}
			drawGradientRoundedBox(dis.HDC, r, p(8), c1, c2, bdr, true)
			oldFont := call(gdi, "SelectObject", dis.HDC, t.fontOrStock(t.fontBold))
			draw(dis.HDC, label, r, clrText, 0x0825)
			call(gdi, "SelectObject", dis.HDC, oldFont)
		}
		return 1
	}
	// 测试连接 (secondary dark gradient)
	if disabled {
		drawRoundedBox(dis.HDC, r, p(8), clrDisabledBg, clrDivider)
		oldFont := call(gdi, "SelectObject", dis.HDC, t.fontOrStock(t.fontBody))
		draw(dis.HDC, label, r, clrDisabledFg, 0x0825)
		call(gdi, "SelectObject", dis.HDC, oldFont)
	} else {
		c1, c2, bdr, fg := clrBtnTop, clrBtnBot, clrBtnBorder, clrText
		if pressed {
			c1, c2, bdr, fg = clrSelBg, clrSelBg2, clrSelBorder, clrPillFg
		}
		drawGradientRoundedBox(dis.HDC, r, p(8), c1, c2, bdr, false)
		oldFont := call(gdi, "SelectObject", dis.HDC, t.fontOrStock(t.fontBody))
		draw(dis.HDC, label, r, fg, 0x0825)
		call(gdi, "SelectObject", dis.HDC, oldFont)
	}
	return 1
}

func (t *tray) panelProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case wmPaint:
		t.paintPanel(hwnd)
		return 0
	case 0x002B: // WM_DRAWITEM
		if hwnd == t.center.hwnd {
			return t.drawCenterItem((*drawItemStruct)(unsafe.Pointer(l)))
		}
		if hwnd == t.options.hwnd {
			return t.drawSettingsButton((*drawItemStruct)(unsafe.Pointer(l)))
		}
	case 0x0133: // WM_CTLCOLOREDIT
		if hwnd == t.center.hwnd || hwnd == t.options.hwnd {
			call(gdi, "SetTextColor", w, clrText)
			call(gdi, "SetBkColor", w, clrInputBg)
			if t.inputBrush != 0 {
				return t.inputBrush
			}
			return call(gdi, "GetStockObject", 4) // BLACK_BRUSH
		}
	case 0x0134: // WM_CTLCOLORLISTBOX
		if hwnd == t.center.hwnd {
			call(gdi, "SetTextColor", w, clrText)
			call(gdi, "SetBkColor", w, clrCard)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 4)
		}
	case 0x0138, 0x0135: // WM_CTLCOLORSTATIC, WM_CTLCOLORBTN
		call(gdi, "SetBkMode", w, 1)
		if hwnd == t.center.hwnd {
			call(gdi, "SetTextColor", w, clrTextSub)
			call(gdi, "SetBkColor", w, clrCard)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 4)
		}
		if hwnd == t.options.hwnd {
			if l == t.options.headerTitle {
				call(gdi, "SetTextColor", w, clrHeaderFg)
				if t.headerBrush != 0 {
					call(gdi, "SetBkMode", w, 2) // OPAQUE
					call(gdi, "SetBkColor", w, clrHeader)
					return t.headerBrush
				}
				return call(gdi, "GetStockObject", 5)
			}
			if l == t.options.headerSub {
				call(gdi, "SetTextColor", w, clrHeaderMu)
				if t.headerBrush != 0 {
					call(gdi, "SetBkMode", w, 2) // OPAQUE
					call(gdi, "SetBkColor", w, clrHeader)
					return t.headerBrush
				}
				return call(gdi, "GetStockObject", 5)
			}
			if l == t.options.result {
				call(gdi, "SetTextColor", w, clrMuted)
				if t.bgBrush != 0 {
					return t.bgBrush
				}
				return call(gdi, "GetStockObject", 0)
			}
			call(gdi, "SetTextColor", w, clrText)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 0)
		}
	case wmTimer:
		if hwnd == t.center.hwnd && w == 99 {
			call(user32, "KillTimer", hwnd, 99)
			t.center.copiedUntil = time.Time{}
			if t.center.copyBtn != 0 {
				put(t.center.copyBtn, "复制内容")
				call(user32, "InvalidateRect", t.center.copyBtn, 0, 0)
			}
			return 0
		}
	case wmDestroy:
		if hwnd == t.center.hwnd {
			t.center = centerWindow{}
		} else {
			t.options = settingsWindow{}
		}
		return 0
	case wmCommand:
		id := int(w & 0xffff)
		if id == 2 {
			call(user32, "DestroyWindow", hwnd)
		} else if hwnd == t.center.hwnd {
			t.centerCommand(id, int(w>>16))
		} else if id == 21 || id == 22 {
			t.checkOptions(id == 22)
		}
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, msg, w, l)
}
