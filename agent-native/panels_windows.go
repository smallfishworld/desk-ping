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
	hwnd, list, body, open, count uintptr
	selected string
}

type settingsWindow struct {
	hwnd, info, host, port, duration, sound, result, test, save uintptr
	pending *probeOutcome
}

type probeOutcome struct {
	cfg config
	save bool
	err error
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
	c := &client{cfg: t.cfg, user: user, machine: machine}
	c.ui = hooks{
		status: func(s string) { t.post(ctx, uiEvent{generation: generation, status: &s}) },
		notify: func(n notice) { t.post(ctx, uiEvent{generation: generation, notice: &n}) },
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
	d := func(n int) int { return n*int(t.dpi)/96 }
	style := uintptr(0x00ca0000)
	area := rect{Right: int32(d(width)), Bottom: int32(d(height))}
	call(user32, "AdjustWindowRect", ptr(&area), style, 0)
	return call(user32, "CreateWindowExW", 0, ptr(utf16("DeskPingPanel")), ptr(utf16(title)), style,
		uintptr(0x80000000), 0, int(area.Right-area.Left), int(area.Bottom-area.Top), 0, 0, inst, 0)
}

func (t *tray) control(parent uintptr, class, title string, style uintptr, id, x, y, width, height int) uintptr {
	d := func(n int) int { return n*int(t.dpi)/96 }
	h := call(user32, "CreateWindowExW", 0, ptr(utf16(class)), ptr(utf16(title)), style|0x50000000,
		d(x), d(y), d(width), d(height), parent, id, call(kernel, "GetModuleHandleW", 0), 0)
	send(h, 0x30, int(call(gdi, "GetStockObject", 17)), 1)
	return h
}

func raisePanel(h uintptr) {
	call(user32, "ShowWindow", h, 9)
	call(user32, "SetForegroundWindow", h)
}

func (t *tray) showCenter() {
	c := &t.center
	if c.hwnd == 0 {
		c.hwnd = t.panel("DeskPing · 通知中心", 660, 436)
		if c.hwnd == 0 {
			return
		}
		h := c.hwnd
		c.count = t.control(h, "Static", "", 0, 0, 16, 14, 422, 24)
		t.control(h, "Button", "全部已读", 0x10000, 12, 442, 8, 94, 30)
		t.control(h, "Button", "清空记录", 0x10000, 13, 548, 8, 96, 30)
		c.list = t.control(h, "ListBox", "", 0x00a10101, 10, 16, 48, 628, 186)
		c.body = t.control(h, "Edit", "", 0x00a10844, 0, 16, 246, 628, 132)
		t.control(h, "Button", "标为未读", 0x10000, 14, 16, 390, 110, 30)
		c.open = t.control(h, "Button", "打开报告", 0x10000, 11, 518, 390, 126, 30)
	}
	t.renderHistory()
	raisePanel(c.hwnd)
}

func (t *tray) renderHistory() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	head := fmt.Sprintf("%d 条未读   ·   最近 %d / 100 条", t.history.unread(), len(t.history))
	if t.historyError {
		head = "本地记录读写失败，当前仅保存在内存"
	}
	put(c.count, head)
	top := int(send(c.list, 0x18e, 0, 0))
	send(c.list, 0x184, 0, 0)
	for _, item := range t.history {
		n := item.Notice
		dot := "    "
		if !item.Read {
			dot = "●  "
		}
		title := strings.Join(strings.Fields(n.Title), " ")
		send(c.list, 0x180, 0, ptr(utf16(dot+n.Received.Format("01-02 15:04")+"   "+title)))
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
	} else {
		c.selected = ""
		msg := "选择一条通知查看完整内容"
		if len(t.history) == 0 {
			msg = "还没有已展示的通知。弹窗消失后可在这里回看。"
		}
		put(c.body, msg)
		call(user32, "EnableWindow", c.open, 0)
	}
	if top > 0 {
		send(c.list, 0x197, top, 0)
	}
}

func (t *tray) historyChanged() {
	if !t.historyError {
		t.historyError = t.history.save(t.historyPath) != nil
	}
	t.renderHistory()
}

func (t *tray) markRead(id string) {
	if t.history.mark(id) {
		t.historyChanged()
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
					t.historyChanged()
				} else {
					t.renderHistory()
				}
			}
		}
	case 11:
		if i := t.history.index(c.selected); i >= 0 && t.open(t.history[i].Notice.URL) {
			t.markRead(c.selected)
		}
	case 12:
		for i := range t.history {
			t.history[i].Read = true
		}
		t.historyChanged()
	case 13:
		if call(user32, "MessageBoxW", c.hwnd, ptr(utf16("清空本机所有通知记录？此操作无法撤销。")), ptr(utf16("DeskPing")), 0x134) == 6 {
			if err := os.Remove(t.historyPath); err != nil && !os.IsNotExist(err) {
				call(user32, "MessageBoxW", c.hwnd, ptr(utf16("无法删除本地通知文件")), ptr(utf16("DeskPing")), 0x10)
				return
			}
			t.history, t.historyError = nil, false
			t.renderHistory()
		}
	case 14:
		if i := t.history.index(c.selected); i >= 0 && t.history[i].Read {
			t.history[i].Read = false
			t.historyChanged()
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
	put(t.options.info, t.status+"\r\n"+windowsUsername()+"  ·  "+source+"  ·  最近连接 "+last)
}

func (t *tray) showSettings() {
	s := &t.options
	if s.hwnd == 0 {
		s.hwnd = t.panel("DeskPing · 网关与通知设置", 540, 320)
		if s.hwnd == 0 {
			return
		}
		h := s.hwnd
		s.info = t.control(h, "Static", "", 0x80, 0, 18, 14, 502, 54)
		t.control(h, "Static", "网关主机名或 IP", 0, 0, 18, 76, 330, 22)
		t.control(h, "Static", "端口", 0, 0, 412, 76, 110, 22)
		s.host = t.control(h, "Edit", t.cfg.Host, 0x810080, 0, 18, 99, 380, 28)
		s.port = t.control(h, "Edit", strconv.Itoa(t.cfg.Port), 0x812080, 0, 412, 99, 110, 28)
		t.control(h, "Static", "普通通知时长（3–60 秒）", 0, 0, 18, 149, 194, 24)
		s.duration = t.control(h, "Edit", strconv.Itoa(t.cfg.Duration), 0x812080, 0, 212, 144, 75, 28)
		s.sound = t.control(h, "Button", "提示音", 0x10003, 0, 313, 144, 164, 28)
		if t.cfg.Sound {
			send(s.sound, 0xf1, 1, 0)
		}
		s.result = t.control(h, "Static", "只连接可信局域网。更改地址时将先验证，再保存并重新连接。", 0, 0, 18, 195, 504, 60)
		s.test = t.control(h, "Button", "测试连接", 0x10000, 21, 18, 265, 125, 34)
		s.save = t.control(h, "Button", "保存设置", 0x10000, 22, 397, 265, 125, 34)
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
	next.Sound = send(s.sound, 0xf0, 0, 0) == 1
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
	for _, h := range []uintptr{s.host, s.port, s.duration, s.sound, s.test, s.save} {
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
	for _, h := range []uintptr{s.duration, s.sound, s.save} {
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
	t.pref = settings{Duration: t.cfg.Duration, Sound: t.cfg.Sound}
	if changed {
		t.queue = nil
		t.connect()
	}
	t.updateInfo()
	put(s.result, "设置已保存，时长和声音适用于新弹窗。")
}

func (t *tray) panelProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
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
