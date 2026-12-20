package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"deskping/nativeagent/internal/provision"
	"golang.org/x/sys/windows"
)

type centerWindow struct {
	hwnd, list, body, open, count, headerTitle uintptr
	selected                                 string
}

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
	inst := call(kernel, "GetModuleHandleW", 0)
	d := func(n int) int { return n * int(t.dpi) / 96 }
	style := uintptr(0x02ca0000) // WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX | WS_CLIPCHILDREN
	area := rect{Right: int32(d(width)), Bottom: int32(d(height))}
	call(user32, "AdjustWindowRect", ptr(&area), style, 0)
	h := call(user32, "CreateWindowExW", 0, ptr(utf16("DeskPingPanel")), ptr(utf16(title)), style,
		uintptr(0x80000000), 0, int(area.Right-area.Left), int(area.Bottom-area.Top), 0, 0, inst, 0)
	applyWindowChrome(h, t.bigIcon, t.smallIcon)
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

func (t *tray) showCenter() {
	c := &t.center
	if c.hwnd == 0 {
		c.hwnd = t.panel("DeskPing · 通知中心", 760, 524)
		if c.hwnd == 0 {
			return
		}
		h := c.hwnd
		c.headerTitle = t.controlFont(h, "Static", "通知中心", 0, t.fontTitle, 0, 22, 14, 240, 24)
		c.count = t.controlFont(h, "Static", "", 0, t.fontSmall, 0, 22, 40, 480, 20)
		t.controlFont(h, "Button", "全部已读", 0x10000, t.fontBold, 12, 536, 18, 96, 32)
		t.controlFont(h, "Button", "清空记录", 0x10000, t.fontBody, 13, 642, 18, 96, 32)
		t.controlFont(h, "Static", "消息列表", 0, t.fontBold, 0, 28, 86, 200, 20)
		c.list = t.control(h, "ListBox", "", 0x00a10101, 10, 28, 110, 704, 178)
		send(c.list, 0x01a0, 0, int(t.px(26))) // LB_SETITEMHEIGHT
		t.controlFont(h, "Static", "详情预览", 0, t.fontBold, 0, 28, 306, 200, 20)
		c.body = t.control(h, "Edit", "", 0x00a10844, 0, 28, 330, 704, 132)
		t.control(h, "Button", "标为未读", 0x10000, 14, 20, 476, 116, 34)
		c.open = t.controlFont(h, "Button", "打开报告", 0x10001, t.fontBold, 11, 606, 476, 134, 34)
	}
	t.renderHistory()
	raisePanel(c.hwnd)
}

func formatHistoryLine(item entry) string {
	n := item.Notice
	dot := "     "
	if !item.Read {
		dot = "●  "
	}
	title := strings.Join(strings.Fields(n.Title), " ")
	return dot + n.Received.Format("01-02 15:04") + "   " + title
}

func (t *tray) renderCenterHeader() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	days := t.pref.HistoryDays
	if days <= 0 {
		days = t.cfg.historyRetentionDays()
	}
	head := fmt.Sprintf("%d 条未读  ·  共 %d 条记录  ·  自动清理 %d 天前", t.history.unread(), len(t.history), days)
	if t.historyError {
		head = "本地记录读写失败，当前仅保存在内存"
	}
	put(c.count, head)
}

func (t *tray) renderCenterDetail() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	i := t.history.index(c.selected)
	if i >= 0 {
		send(c.list, 0x186, i, 0)
		n := t.history[i].Notice
		put(c.body, n.Title+"\r\n"+n.Received.Format("2006-01-02 15:04:05")+"  ·  "+n.Level+"\r\n\r\n"+strings.ReplaceAll(strings.ReplaceAll(n.Body, "\r\n", "\n"), "\n", "\r\n"))
		if reportURL(n.URL) != "" {
			call(user32, "EnableWindow", c.open, 1)
		} else {
			call(user32, "EnableWindow", c.open, 0)
		}
		return
	}
	c.selected = ""
	msg := "选择一条通知查看完整内容"
	if len(t.history) == 0 {
		msg = "还没有已展示的通知。新通知到达后可在这里回看。"
	}
	put(c.body, msg)
	call(user32, "EnableWindow", c.open, 0)
}

func (t *tray) renderHistoryRow(i int) {
	c := &t.center
	if c.hwnd == 0 || i < 0 || i >= len(t.history) {
		return
	}
	top := int(send(c.list, 0x18e, 0, 0)) // LB_GETTOPINDEX
	cur := int(send(c.list, 0x188, 0, 0)) // LB_GETCURSEL
	send(c.list, 0x000B, 0, 0)            // WM_SETREDRAW = FALSE
	send(c.list, 0x182, i, 0)             // LB_DELETESTRING
	send(c.list, 0x181, i, ptr(utf16(formatHistoryLine(t.history[i]))))
	if cur >= 0 && cur < len(t.history) {
		send(c.list, 0x186, cur, 0) // LB_SETCURSEL
	}
	if top > 0 && top < len(t.history) {
		send(c.list, 0x197, top, 0) // LB_SETTOPINDEX
	}
	send(c.list, 0x000B, 1, 0)
	call(user32, "InvalidateRect", c.list, 0, 0)
}

func (t *tray) renderHistory() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	t.renderCenterHeader()
	top := int(send(c.list, 0x18e, 0, 0))
	send(c.list, 0x000B, 0, 0) // WM_SETREDRAW = FALSE
	send(c.list, 0x184, 0, 0)    // LB_RESETCONTENT
	if len(t.history) > 0 {
		send(c.list, 0x01a8, len(t.history), len(t.history)*128) // LB_INITSTORAGE
	}
	for _, item := range t.history {
		send(c.list, 0x180, 0, ptr(utf16(formatHistoryLine(item))))
	}
	t.renderCenterDetail()
	if top > 0 && top < len(t.history) {
		send(c.list, 0x197, top, 0)
	}
	send(c.list, 0x000B, 1, 0)
	call(user32, "InvalidateRect", c.list, 0, 0)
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
				return
			}
			t.renderHistory()
		}
	}
}

func (t *tray) centerCommand(id, event int) {
	c := &t.center
	switch id {
	case 10:
		if event == 1 {
			i := int(send(c.list, 0x188, 0, 0))
			if i >= 0 && i < len(t.history) {
				c.selected = t.history[i].Notice.ID
				if t.history.mark(c.selected) {
					t.scheduleHistorySave()
					t.renderCenterHeader()
					t.renderHistoryRow(i)
					t.renderCenterDetail()
				} else {
					t.renderCenterDetail()
				}
			}
		}
	case 11:
		if i := t.history.index(c.selected); i >= 0 && t.open(t.history[i].Notice.URL) {
			t.markRead(c.selected)
		}
	case 12:
		changed := false
		for i := range t.history {
			if !t.history[i].Read {
				t.history[i].Read = true
				changed = true
			}
		}
		if changed {
			t.historyChanged()
		}
	case 13:
		if call(user32, "MessageBoxW", c.hwnd, ptr(utf16("清空本机所有通知记录？此操作无法撤销。")), ptr(utf16("DeskPing")), 0x134) == 6 {
			if err := t.clearHistoryFile(); err != nil {
				call(user32, "MessageBoxW", c.hwnd, ptr(utf16("无法删除本地通知文件")), ptr(utf16("DeskPing")), 0x10)
				return
			}
			t.history, t.historyError = nil, false
			t.renderHistory()
		}
	case 14:
		if i := t.history.index(c.selected); i >= 0 && t.history[i].Read {
			t.history[i].Read = false
			t.scheduleHistorySave()
			t.renderCenterHeader()
			t.renderHistoryRow(i)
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
		if t.cfg.Sound {
			send(s.sound, 0xf1, 1, 0)
		}
		s.sysNotify = t.control(h, "Button", "使用 Windows 系统通知（操作中心）", 0x10003, 0, 30, 286, 380, 28)
		if t.cfg.systemNotifyEnabled() {
			send(s.sysNotify, 0xf1, 1, 0)
		}
		s.result = t.control(h, "Static", "只连接可信局域网。更改地址时将先验证，再保存并重新连接。", 0, 0, 20, 344, 540, 40)
		s.test = t.control(h, "Button", "测试连接", 0x10000, 21, 20, 394, 128, 34)
		s.save = t.controlFont(h, "Button", "保存设置", 0x10001, t.fontBold, 22, 432, 394, 128, 34)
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
		p := t.px
		fill(dc, rect{0, 0, w, h}, clrBg)
		fill(dc, rect{0, 0, w, p(68)}, clrHeader)
		fill(dc, rect{0, p(68), w, p(70)}, clrAccent)
		if hwnd == t.center.hwnd {
			drawRoundedBox(dc, rect{p(18), p(78), w - p(18), p(294)}, p(10), clrCard, clrBorder)
			drawRoundedBox(dc, rect{p(18), p(300), w - p(18), p(468)}, p(10), clrCard, clrBorder)
		}
		if hwnd == t.options.hwnd {
			drawRoundedBox(dc, rect{p(18), p(78), w - p(18), p(134)}, p(10), clrCard, clrBorder)
			drawRoundedBox(dc, rect{p(18), p(144), w - p(18), p(332)}, p(10), clrCard, clrBorder)
			dotColor := clrWarning
			if strings.HasPrefix(t.status, "已连接 ") {
				dotColor = clrSuccess
			}
			drawCircle(dc, p(31), p(106), p(5), dotColor)
		}
	})
}

func (t *tray) panelProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case wmPaint:
		t.paintPanel(hwnd)
		return 0
	case 0x0138, 0x0135: // WM_CTLCOLORSTATIC, WM_CTLCOLORBTN
		call(gdi, "SetBkMode", w, 1)
		if hwnd == t.center.hwnd {
			if l == t.center.headerTitle {
				call(gdi, "SetTextColor", w, clrHeaderFg)
				if t.headerBrush != 0 {
					call(gdi, "SetBkMode", w, 2) // OPAQUE
					call(gdi, "SetBkColor", w, clrHeader)
					return t.headerBrush
				}
				return call(gdi, "GetStockObject", 5)
			}
			if l == t.center.count {
				call(gdi, "SetTextColor", w, clrHeaderMu)
				if t.headerBrush != 0 {
					call(gdi, "SetBkMode", w, 2) // OPAQUE
					call(gdi, "SetBkColor", w, clrHeader)
					return t.headerBrush
				}
				return call(gdi, "GetStockObject", 5)
			}
			call(gdi, "SetTextColor", w, clrText)
			if t.cardBrush != 0 {
				return t.cardBrush
			}
			return call(gdi, "GetStockObject", 0)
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
