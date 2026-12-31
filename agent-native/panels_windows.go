package main

import (
	"context"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"deskping/nativeagent/internal/provision"
	"golang.org/x/sys/windows"
)

type settingsWindow struct {
	hwnd, info, host, port, duration, historyDays, sound, sysNotify, result, test, save, headerTitle, headerSub uintptr
	pending                                                                                                     *probeOutcome
	soundOn, mirrorOn                                                                                           bool
	cancelBtn                                                                                                   uintptr
}

type probeOutcome struct {
	cfg  config
	base config
	save bool
	err  error
}

func (t *tray) connect() {
	// A retry belongs to the connection that supplied the policy.
	t.pendingPolicy = nil
	call(user32, "KillTimer", t.root, timerPolicyRetryID)
	if t.disconnect != nil {
		t.disconnect()
	}
	t.generation++
	generation := t.generation
	user := windowsUsername()
	if user == "" {
		t.setStatus("无法读取当前 Windows 用户")
		return
	}
	if !t.cfg.valid() {
		if t.configErr != nil {
			t.setStatus(configError(t.configErr))
		} else {
			t.setStatus("右键托盘，在网关与通知设置中填写地址")
		}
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
	go func() {
		defer recoverAndLog("client.run")
		c.run(ctx)
	}()
}

func put(h uintptr, s string) {
	call(user32, "SetWindowTextW", h, ptr(utf16(s)))
}

func putIfChanged(h uintptr, s string) {
	if h == 0 {
		return
	}
	want := strings.ReplaceAll(s, "\x00", "")
	n := int(call(user32, "GetWindowTextLengthW", h))
	if n >= 0 && n <= 4096 {
		buf := make([]uint16, n+1)
		got := int(call(user32, "GetWindowTextW", h, ptr(&buf[0]), len(buf)))
		if got == n && windows.UTF16ToString(buf[:got]) == want {
			return
		}
	}
	put(h, want)
}

var noEraseSubclass uintptr

func init() {
	noEraseSubclass = syscall.NewCallback(func(hwnd, msg, w, l, id, data uintptr) (ret uintptr) {
		defer func() {
			if r := recover(); r != nil {
				writeCrashLog("noEraseSubclass", r, debug.Stack())
				ret = call(comctl, "DefSubclassProc", hwnd, msg, w, l)
			}
		}()
		if msg == 0x0014 { // WM_ERASEBKGND
			return 1
		}
		if msg == 0x0082 { // WM_NCDESTROY
			releasePaintBuffer(hwnd)
			call(comctl, "RemoveWindowSubclass", hwnd, noEraseSubclass, id)
		}
		return call(comctl, "DefSubclassProc", hwnd, msg, w, l)
	})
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
	mon := call(user32, "MonitorFromWindow", call(user32, "GetForegroundWindow"), 2)
	work := monitorWork(mon)
	dpi := dpiForMonitor(mon, t.dpi)
	w, h := int32(width)*dpi/96, (int32(height)+titleHeight)*dpi/96
	style := uintptr(0x820A0000) // WS_POPUP | WS_CLIPCHILDREN | WS_SYSMENU | WS_MINIMIZEBOX
	if width == int(panelBaseCenterW) {
		style |= 0x00050000
	} // resizable and maximizable notification center
	if work.Right > work.Left {
		if width != int(panelBaseCenterW) && h > work.Bottom-work.Top {
			style |= 0x00200000
		}
		w = min(w, work.Right-work.Left)
		h = min(h, work.Bottom-work.Top)
	}
	x, y := work.Left+(work.Right-work.Left-w)/2, work.Top+(work.Bottom-work.Top-h)/2
	// Keep WS_CLIPCHILDREN on the parent without WS_EX_COMPOSITED, which conflicts with native scrolling children.
	hwnd := call(user32, "CreateWindowExW", 0, ptr(utf16("DeskPingPanel")), ptr(utf16(title)), style, x, y, w, h, 0, 0, inst, 0)
	if hwnd != 0 {
		m := &panelMetrics{title: title}
		m.updateFonts(dpiForWindow(hwnd, dpi))
		panels[hwnd] = m
		applyWindowChromeTheme(hwnd, t.bigIcon, t.smallIcon, darkTitlebar)
		configurePanelPresentation(hwnd, m, width == int(panelBaseCenterW))
	}
	return hwnd
}

func (t *tray) controlFont(parent uintptr, class, title string, style, font uintptr, id, x, y, width, height int) uintptr {
	m := panels[parent]
	dpi := t.dpi
	role := 0
	switch font {
	case t.fontBold:
		role = 1
	case t.fontTitle:
		role = 2
	case t.fontSmall:
		role = 3
	}
	if m != nil {
		dpi = m.dpi
		font = m.fonts[role]
	}
	d := func(n int) int { return n * int(dpi) / 96 }
	h := call(user32, "CreateWindowExW", 0, ptr(utf16(class)), ptr(utf16(title)), style|0x50000000,
		d(x), d(y)+d(int(titleHeight)), d(width), d(height), parent, id, call(kernel, "GetModuleHandleW", 0), 0)
	if font == 0 {
		font = t.fontBody
	}
	if font == 0 {
		font = call(gdi, "GetStockObject", 17)
	}
	send(h, 0x30, int(font), 1)
	if h != 0 && class == "Button" && (style&0x0F) == 0x0B {
		call(comctl, "SetWindowSubclass", h, noEraseSubclass, 1, 0)
	}
	if m != nil {
		m.controls = append(m.controls, panelControl{h, int32(x), int32(y), int32(width), int32(height), role})
	}
	return h
}

func (t *tray) control(parent uintptr, class, title string, style uintptr, id, x, y, width, height int) uintptr {
	return t.controlFont(parent, class, title, style, t.fontBody, id, x, y, width, height)
}

func raisePanel(h uintptr) {
	// Restore only an iconic window; an already maximized center retains its size.
	if call(user32, "IsIconic", h) != 0 {
		presentWindow(h, 9, true)
	} else if call(user32, "IsWindowVisible", h) == 0 {
		presentWindow(h, 5, true)
	} else {
		presentWindow(h, 0, true)
	}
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
	machine, _ := os.Hostname()
	r, err := loadTrustedRoutes(t.cfg.TrustCode, "", windowsUsername(), machine)
	if err != nil || (r != nil && r.latest.Sequence > 0) {
		if err == nil {
			put(t.options.host, r.latest.Host)
			put(t.options.port, strconv.Itoa(r.latest.Port))
		}
		for _, h := range []uintptr{t.options.host, t.options.port, t.options.test} {
			call(user32, "EnableWindow", h, 0)
		}
	}
	if t.mirrorFailure != "" && t.pref.SystemNotify && t.options.pending == nil {
		put(t.options.result, "Windows 同步暂不可用，自绘与本地历史照常（详见 mirror.log）。")
	}
	call(user32, "InvalidateRect", t.options.hwnd, 0, 0)
}

func (t *tray) showSettings() {
	s := &t.options
	if s.hwnd == 0 {
		s.hwnd = t.panel("DeskPing · 设置", int(panelBaseSettingsW), int(panelBaseSettingsH))
		if s.hwnd == 0 {
			return
		}
		h := s.hwnd
		// Borderless Edit controls nestled inside Direct2D rounded input frames (32 DIP tall)
		s.host = t.control(h, "Edit", t.cfg.Host, 0x00010080, 0, 46, 216, 426, int(uiEditInnerH))
		s.port = t.control(h, "Edit", strconv.Itoa(t.cfg.Port), 0x00012080, 0, 494, 216, 140, int(uiEditInnerH))

		s.test = t.controlFont(h, "Button", "测试连接", 0x0001000B, t.fontBody, 21, 552, 158, 92, int(uiControlH))
		s.duration = t.control(h, "Edit", strconv.Itoa(t.cfg.Duration), 0x00012080, 0, 538, 362, 66, int(uiEditInnerH))

		s.mirrorOn = t.cfg.systemNotifyEnabled()
		s.soundOn = t.cfg.Sound
		s.sysNotify = t.control(h, "Button", "同步未读到 Windows 通知中心", 0x0001000B, 25, 36, 399, 608, 42)
		s.sound = t.control(h, "Button", "通知提示音", 0x0001000B, 26, 36, 447, 608, 42)
		t.refreshSettingToggles()
		s.historyDays = t.control(h, "Edit", strconv.Itoa(t.cfg.historyRetentionDays()), 0x00012080, 0, 538, 506, 66, int(uiEditInnerH))

		s.result = t.controlFont(h, "Static", "只连接可信局域网。更改地址时将先验证，再保存并重新连接。", 0, t.fontSmall, 0, int(uiMargin), 552, 640, 22)
		s.cancelBtn = t.control(h, "Button", "取消", 0x0001000B, 2, 448, 578, 84, int(uiPrimaryH))
		s.save = t.controlFont(h, "Button", "保存设置", 0x0001000B, t.fontBold, 22, 540, 578, 120, int(uiPrimaryH))
	}
	t.updateInfo()
	if t.configErr != nil {
		if t.cfg.valid() {
			put(s.result, configError(t.configErr)+"（已回退初始配置上线，保存设置可修复本地配置）")
		} else {
			put(s.result, configError(t.configErr))
		}
	}
	t.layoutPanel(s.hwnd)
	raisePanel(s.hwnd)
}

func (t *tray) checkOptions(save bool) {
	s := &t.options
	if s.pending != nil {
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
	next.Sound = s.soundOn
	sysOn := s.mirrorOn
	next.SystemNotify = &sysOn
	p := provision.Parameters{Host: next.Host, Port: next.Port, Duration: next.Duration, Sound: next.Sound, TrustCode: next.TrustCode}
	if _, err := p.Validate(); err != nil {
		put(s.result, err.Error())
		return
	}
	next.PolicyDefault = false
	out := &probeOutcome{cfg: next, base: t.cfg, save: save}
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
		defer recoverAndLog("provision.Probe")
		out.err = provision.Probe(t.ctx, p)
		t.post(t.ctx, uiEvent{probe: out})
	}()
}

func (t *tray) applyClientPolicy(p clientPolicy) {
	if !p.valid() {
		return
	}
	t.pendingPolicy = nil
	call(user32, "KillTimer", t.root, timerPolicyRetryID)
	next, applied, err := commitClientPolicy(t.cfg, t.source == "个人设置", p, func(next config) error {
		return savePreferences(t.prefsPath, next)
	})
	if err != nil {
		t.pendingPolicy = &p
		call(user32, "SetTimer", t.root, timerPolicyRetryID, 5000, 0)
		if t.options.hwnd != 0 {
			put(t.options.result, "客户端策略保存失败，正在重试。")
		}
		return
	}
	if !applied {
		return
	}
	t.configErr = nil
	t.cfg = next
	if next.PolicyDefault {
		t.source = "服务器默认设置"
	} else {
		t.source = "个人设置"
	}
	t.pref = settings{Duration: next.Duration, Sound: next.Sound, SystemNotify: next.systemNotifyEnabled(), HistoryDays: next.historyRetentionDays()}
	t.pruneHistory()
	t.scheduleHistorySave()
	t.renderCenterHeader()
	if t.options.hwnd != 0 {
		put(t.options.duration, strconv.Itoa(t.pref.Duration))
		put(t.options.historyDays, strconv.Itoa(t.pref.HistoryDays))
		t.options.soundOn = t.pref.Sound
		t.options.mirrorOn = t.pref.SystemNotify
		t.refreshSettingToggles()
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
	if !samePolicySnapshot(out.base, t.cfg) {
		put(s.result, "验证期间服务器策略已更新，请确认设置后重新保存。")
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
	hadConfigErr := t.configErr != nil
	t.configErr = nil
	t.cfg, t.source = out.cfg, "个人设置"
	t.pref = settings{Duration: t.cfg.Duration, Sound: t.cfg.Sound, SystemNotify: t.cfg.systemNotifyEnabled(), HistoryDays: t.cfg.historyRetentionDays()}
	t.pruneHistory()
	t.scheduleHistorySave()
	t.renderCenterHeader()
	if changed || hadConfigErr {
		t.queue = nil
		t.connect()
	}
	t.updateInfo()
	put(s.result, "设置已保存，新配置将应用于后续通知。")
}

func (t *tray) paintPanel(hwnd uintptr) {
	paintBufferedRegion(hwnd, func(dc uintptr, w, h int32, dirty rect, fresh bool) {
		if !fresh && dirty.Bottom <= t.px(titleHeight) {
			t.paintChrome(dc, hwnd, w)
			return
		}
		if !fresh && hwnd == t.center.hwnd {
			for _, g := range []centerScrollGeometry{t.centerScrollGeometry(t.center.body, false), t.centerScrollGeometry(t.center.list, true)} {
				if dirty.Left >= g.track.Left && dirty.Top >= g.track.Top && dirty.Right <= g.track.Right && dirty.Bottom <= g.track.Bottom {
					withD2DFrame(dc, rect{0, t.px(titleHeight), w, h}, func() {
						d2dSetViewportOffset(0, 0)
						fillFast(dc, g.track, clrCard)
						d2dSetViewportOffset(0, t.px(titleHeight))
						t.paintCenterScrollIndicators(dc)
					})
					return
				}
			}
		}
		t.paintChrome(dc, hwnd, w)
		m := panels[hwnd]
		if m == nil {
			return
		}
		withD2DFrame(dc, rect{0, t.px(titleHeight), w, h}, func() {
			d2dSetViewportOffset(0, t.px(titleHeight-m.scroll))
			bodyH := h - t.px(titleHeight-m.scroll)
			if hwnd == t.center.hwnd {
				t.paintCenterBackground(dc, w, bodyH)
				return
			}
			p := t.px
			fillFast(dc, rect{0, 0, w, bodyH}, clrBg)
			fillFast(dc, rect{0, 0, w, p(64)}, clrHeader)
			fillFast(dc, rect{0, p(63), w, p(64)}, clrDivider)
			if hwnd == t.options.hwnd {
				left := p(uiMargin)
				right := w - p(uiMargin)
				innerL := p(uiMargin + uiCardPad)
				innerR := w - p(uiMargin+uiCardPad)

				title := "网关与通知设置"
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontTitle))
				draw(dc, title, rect{left, p(11), p(240), p(36)}, clrText, 0x0820)
				titleW := measureTextWidth(dc, t.fontOrStock(t.fontTitle), title)

				ver := "v" + normalizeUpgradeVersion(agentVersion)
				verW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), ver) + p(16)
				verL := left + titleW + p(10)
				verR := rect{verL, p(14), verL + verW, p(34)}
				drawRadiusBox(dc, verR, p(10), clrNeutralBg, clrNeutralBg)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				draw(dc, ver, verR, clrNeutralFg, 0x0825)

				draw(dc, "配置局域网网关、系统通知方式、提示音与历史清理周期", rect{left, p(39), right - p(100), p(57)}, clrMuted, 0x0820)

				online := strings.HasPrefix(t.status, "已连接 ")
				stText, stBg, stFg, stDot := "未连接", clrWarnBg, clrWarning, clrWarnBar
				if online {
					stText, stBg, stFg, stDot = "已连接", clrSuccessBg, clrSuccess, clrSuccessBar
				}
				stW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), stText) + p(26)
				stR := rect{right - stW, p(20), right, p(44)}
				drawRadiusBox(dc, stR, p(12), stBg, stBg)
				drawCircle(dc, stR.Left+p(11), (stR.Top+stR.Bottom)/2, p(3), stDot)
				draw(dc, stText, rect{stR.Left + p(18), stR.Top, stR.Right - p(6), stR.Bottom}, stFg, 0x0824)

				// Card 1: Connection Status Card (y = 76..136)
				drawRadiusBox(dc, rect{left, p(76), right, p(136)}, p(uiRadiusCard), clrCard, clrBorder)
				drawRadiusBox(dc, rect{innerL, p(90), innerL + p(32), p(122)}, p(uiRadiusCtrl), clrPillBg, clrPillBg)
				for _, offset := range []int32{0, 9} {
					drawRadiusBox(dc, rect{innerL + p(7), p(98 + offset), innerL + p(25), p(105 + offset)}, p(2), clrPillFg, clrPillFg)
					fillFast(dc, rect{innerL + p(9), p(100 + offset), innerL + p(17), p(103 + offset)}, clrPillBg)
				}
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
				draw(dc, t.status, rect{innerL + p(44), p(87), innerR - p(110), p(107)}, clrText, 0x8820)
				last := "尚未连接"
				if !t.connectedAt.IsZero() {
					last = t.connectedAt.Format("15:04:05")
				}
				srcLabel := t.source
				if t.migrated() {
					srcLabel = "受信迁移"
				} else if t.cfg.TrustCode != "" {
					srcLabel = "受信绑定"
				}
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				draw(dc, windowsUsername()+"  ·  "+srcLabel+"  ·  最近连接 "+last, rect{innerL + p(44), p(110), innerR - p(110), p(128)}, clrMuted, 0x8820)

				badgeTxt, badgeBg, badgeFg := "普通直连", clrNeutralBg, clrNeutralFg
				if t.cfg.TrustCode != "" {
					badgeTxt, badgeBg, badgeFg = "自动升级就绪", clrPillBg, clrPillFg
				}
				bw := measureTextWidth(dc, t.fontOrStock(t.fontSmall), badgeTxt) + p(16)
				bR := rect{innerR - bw, p(95), innerR, p(117)}
				drawRadiusBox(dc, bR, p(11), badgeBg, badgeBg)
				draw(dc, badgeTxt, bR, badgeFg, 0x0825)

				// Card 2: Gateway Connection (y = 148..252)
				drawRadiusBox(dc, rect{left, p(148), right, p(252)}, p(uiRadiusCard), clrCard, clrBorder)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
				draw(dc, "网关连接", rect{innerL, p(158), p(220), p(190)}, clrText, 0x0824)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				hostInput, portInput := settingsGatewayInputs(w * 96 / t.dpi)
				draw(dc, "网关主机名或 IP", rect{p(hostInput.left), p(193), p(hostInput.right), p(209)}, clrMuted, 0x8820)
				draw(dc, "API / WS 端口", rect{p(portInput.left), p(193), p(portInput.right), p(209)}, clrMuted, 0x8820)
				drawRadiusBox(dc, rect{p(hostInput.left), p(210), p(hostInput.right), p(242)}, p(uiRadiusCtrl), clrInputBg, clrInputBdr)
				drawRadiusBox(dc, rect{p(portInput.left), p(210), p(portInput.right), p(242)}, p(uiRadiusCtrl), clrInputBg, clrInputBdr)

				// Card 3: Preferences (y = 264..544) — 5 uniform 48 DIP rows
				drawRadiusBox(dc, rect{left, p(264), right, p(544)}, p(uiRadiusCard), clrCard, clrBorder)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
				draw(dc, "通知体验", rect{innerL, p(274), p(240), p(296)}, clrText, 0x0824)

				// Row 1 (300..348): 提醒方式
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, "提醒方式", rect{innerL, p(306), innerR - p(100), p(325)}, clrText, 0x8820)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				draw(dc, "悬停时暂停倒计时", rect{innerL, p(326), innerR - p(100), p(342)}, clrMuted, 0x8820)
				badgeMode := rect{innerR - p(76), p(312), innerR, p(336)}
				drawRadiusBox(dc, badgeMode, p(12), clrSuccessBg, clrSuccessBg)
				draw(dc, "自绘卡片", badgeMode, clrSuccess, 0x0825)

				// Row 2 (348..396): 浮窗显示时长
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, "浮窗显示时长", rect{innerL, p(354), innerR - p(140), p(373)}, clrText, 0x8820)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				draw(dc, "适用于普通通知（3–60 秒）", rect{innerL, p(374), innerR - p(140), p(390)}, clrMuted, 0x8820)

				// Row 5 (492..540): 历史记录保留
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, "历史记录保留", rect{innerL, p(498), innerR - p(140), p(517)}, clrText, 0x8820)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				draw(dc, "本地历史独立保留（1–3650 天）", rect{innerL, p(518), innerR - p(140), p(534)}, clrMuted, 0x8820)

				for _, y := range []int32{348, 396, 444, 492} {
					fillFast(dc, rect{innerL, p(y), innerR, p(y) + 1}, clrDivider)
				}
				for i, y := range []int32{356, 500} {
					drawRadiusBox(dc, rect{innerR - p(116), p(y), innerR, p(y + uiControlH)}, p(uiRadiusCtrl), clrInputBg, clrInputBdr)
					draw(dc, []string{"秒", "天"}[i], rect{innerR - p(34), p(y), innerR - p(8), p(y + uiControlH)}, clrMuted, 0x0825)
				}
			}
		})
	})
}

func (t *tray) refreshSettingToggles() {
	on := func(v bool) string {
		if v {
			return "开启"
		}
		return "关闭"
	}
	putIfChanged(t.options.sysNotify, "同步未读到 Windows 通知中心（"+on(t.options.mirrorOn)+"）")
	putIfChanged(t.options.sound, "通知提示音（"+on(t.options.soundOn)+"）")
	for _, h := range []uintptr{t.options.sysNotify, t.options.sound} {
		call(user32, "InvalidateRect", h, 0, 0)
	}
}
func (t *tray) drawSettingsButton(dis *drawItemStruct) uintptr {
	if dis == nil || dis.HDC == 0 || dis.CtlType != 4 {
		return 0
	}
	p := t.px
	pressed := (dis.ItemState & 1) != 0
	disabled := (dis.ItemState & 4) != 0
	label := value(dis.HwndItem)
	drawBufferedItem(dis.HwndItem, dis.HDC, dis.RcItem, func(dc uintptr, w, h int32) {
		r := rect{0, 0, w, h}
		if dis.CtlID != 25 && dis.CtlID != 26 && dis.ItemState&0x10 != 0 {
			defer func() {
				focus := rect{r.Left + p(3), r.Top + p(3), r.Right - p(3), r.Bottom - p(3)}
				call(user32, "DrawFocusRect", dc, ptr(&focus))
			}()
		}
		if dis.CtlID == 25 || dis.CtlID == 26 {
			on := t.options.mirrorOn
			if dis.CtlID == 26 {
				on = t.options.soundOn
			}
			withD2DFrame(dc, r, func() {
				fillFast(dc, r, clrCard)
				track := rect{r.Right - p(42), (r.Top+r.Bottom)/2 - p(11), r.Right, (r.Top+r.Bottom)/2 + p(11)}
				c := clrBtnBorder
				if on {
					c = clrDotUnread
				}
				if disabled {
					c = clrDisabledBg
				}
				drawRadiusBox(dc, track, p(11), c, c)
				x := track.Left + p(11)
				if on {
					x = track.Right - p(11)
				}
				drawCircle(dc, x, (track.Top+track.Bottom)/2, p(7), clrText)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				textColor := clrText
				if disabled {
					textColor = clrDisabledFg
				}
				draw(dc, label, rect{r.Left, r.Top + p(2), r.Right - p(56), r.Top + p(22)}, textColor, 0x8824)
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
				description := "静默保留未读消息，不重复弹系统横幅"
				if dis.CtlID == 26 {
					description = "收到新通知时只播放一次"
				}
				draw(dc, description, rect{r.Left, r.Top + p(23), r.Right - p(56), r.Bottom - p(2)}, clrMuted, 0x8824)
			})
			if dis.ItemState&0x10 != 0 {
				focus := r
				call(user32, "DrawFocusRect", dc, ptr(&focus))
			}
			return
		}
		parentBg := clrBgBot
		if dis.CtlID == 21 { // 测试连接 sits inside Gateway Card
			parentBg = clrCard
		}
		withD2DFrame(dc, r, func() {
			fillFast(dc, r, parentBg)
			if dis.CtlID == 22 { // 保存设置
				if disabled {
					drawRadiusBox(dc, r, p(uiRadiusCtrl), clrDisabledBg, clrDivider)
					oldFont := call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
					draw(dc, label, r, clrDisabledFg, 0x0825)
					call(gdi, "SelectObject", dc, oldFont)
				} else {
					c1, bdr := clrDotUnread, clrDotUnread
					if pressed {
						c1, bdr = clrAccentPrs, clrAccentPrs
					}
					drawRadiusBox(dc, r, p(uiRadiusCtrl), c1, bdr)
					oldFont := call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
					draw(dc, label, r, clrInputBg, 0x0825)
					call(gdi, "SelectObject", dc, oldFont)
				}
				return
			}
			// 测试连接 / 取消
			if disabled {
				drawRadiusBox(dc, r, p(uiRadiusCtrl), clrDisabledBg, clrDivider)
				oldFont := call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, label, r, clrDisabledFg, 0x0825)
				call(gdi, "SelectObject", dc, oldFont)
			} else {
				c1, bdr, fg := clrBtnTop, clrBtnBorder, clrText
				if pressed {
					c1, bdr, fg = clrSelBg, clrSelBorder, clrPillFg
				}
				drawRadiusBox(dc, r, p(uiRadiusCtrl), c1, bdr)
				oldFont := call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, label, r, fg, 0x0825)
				call(gdi, "SelectObject", dc, oldFont)
			}
		})
	})
	return 1
}

func (t *tray) panelProc(hwnd, msg, w, l uintptr) uintptr {
	if r, ok := t.panelChromeMessage(hwnd, msg, w, l); ok {
		return r
	}
	restore := t.usePanelMetrics(hwnd)
	defer restore()
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case wmPaint:
		t.paintPanel(hwnd)
		return 0
	case 0x002B: // WM_DRAWITEM
		if l == 0 {
			return 0
		}
		if hwnd == t.center.hwnd {
			return t.drawCenterItem((*drawItemStruct)(unsafe.Pointer(l)))
		}
		if hwnd == t.options.hwnd {
			return t.drawSettingsButton((*drawItemStruct)(unsafe.Pointer(l)))
		}
	case 0x0133: // WM_CTLCOLOREDIT
		if hwnd == t.center.hwnd || hwnd == t.options.hwnd {
			call(gdi, "SetBkMode", w, 2) // OPAQUE
			call(gdi, "SetTextColor", w, clrText)
			call(gdi, "SetBkColor", w, clrInputBg)
			if t.inputBrush != 0 {
				return t.inputBrush
			}
			return call(gdi, "GetStockObject", 4) // BLACK_BRUSH
		}
	case 0x0134: // WM_CTLCOLORLISTBOX
		if hwnd == t.center.hwnd {
			call(gdi, "SetBkMode", w, 2)
			call(gdi, "SetTextColor", w, clrText)
			call(gdi, "SetBkColor", w, clrCard)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 4)
		}
	case 0x0138, 0x0135: // WM_CTLCOLORSTATIC, WM_CTLCOLORBTN
		call(gdi, "SetBkMode", w, 2) // OPAQUE so read-only Edit and checkboxes never ghost or flash white
		if hwnd == t.center.hwnd {
			call(gdi, "SetTextColor", w, clrTextSub)
			call(gdi, "SetBkColor", w, clrCard)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 4)
		}
		if hwnd == t.options.hwnd {
			if l == t.options.result {
				call(gdi, "SetTextColor", w, clrMuted)
				call(gdi, "SetBkColor", w, clrBgBot)
				if t.bgBrush != 0 {
					return t.bgBrush
				}
				return call(gdi, "GetStockObject", 4)
			}
			call(gdi, "SetTextColor", w, clrText)
			call(gdi, "SetBkColor", w, clrCardBot)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 4)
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
		} else if id == 25 || id == 26 {
			if id == 25 {
				t.options.mirrorOn = !t.options.mirrorOn
			} else {
				t.options.soundOn = !t.options.soundOn
			}
			t.refreshSettingToggles()
		}
		return 0
	}
	return call(user32, "DefWindowProcW", hwnd, msg, w, l)
}
