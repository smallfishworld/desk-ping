package main

import (
	"fmt"
	"strings"
	"time"
)

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rect
	ItemData   uintptr
}

type centerWindow struct {
	hwnd, list, body, search, open, readToggle, copyBtn, markAllBtn, clearBtn uintptr
	settingsBtn                                                               uintptr
	tabAll, tabUnread, tabAlert                                               uintptr
	selected                                                                  string
	filter                                                                    string // "", "unread", "alert"
	query                                                                     string
	visible                                                                   []int
	copiedUntil                                                               time.Time
}

const (
	centerListID      = 10
	centerOpenID      = 11
	centerMarkAllID   = 12
	centerClearID     = 13
	centerReadToggle  = 14
	centerTabAllID    = 15
	centerTabUnreadID = 16
	centerTabAlertID  = 17
	centerSearchID    = 18
	centerCopyID      = 19
	centerSettingsID  = 20
)

func noticeLevelMeta(level string) (label string, fg, bg, bar uintptr) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		return "阻塞/异常", clrDanger, clrDangerBg, clrDangerBar
	case "warning":
		return "提醒/警告", clrWarning, clrWarnBg, clrWarnBar
	case "success":
		return "完成/通过", clrSuccess, clrSuccessBg, clrSuccessBar
	default:
		return "普通通知", clrInfoFg, clrInfoBg, clrInfoBar
	}
}

func formatRelativeTime(ts, now time.Time) string {
	if ts.IsZero() {
		return ""
	}
	d := now.Sub(ts)
	if d < 0 {
		return ts.Format("01-02 15:04")
	}
	if d < time.Minute {
		return "刚刚"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d 分钟前", int(d/time.Minute))
	}
	ny, nm, nd := now.Date()
	ty, tm, td := ts.Date()
	if ny == ty && nm == tm && nd == td {
		return "今天 " + ts.Format("15:04")
	}
	yest := now.AddDate(0, 0, -1)
	yy, ym, yd := yest.Date()
	if yy == ty && ym == tm && yd == td {
		return "昨天 " + ts.Format("15:04")
	}
	return ts.Format("01-02 15:04")
}

func (t *tray) fontOrStock(f uintptr) uintptr {
	if f != 0 {
		return f
	}
	if t.fontBody != 0 {
		return t.fontBody
	}
	return call(gdi, "GetStockObject", 17)
}

func (t *tray) showCenter() bool {
	c := &t.center
	if c.hwnd == 0 {
		c.hwnd = t.panelTheme("DeskPing · 通知中心", 880, 580, true)
		if c.hwnd == 0 {
			return false
		}
		h := c.hwnd
		// Header action buttons (owner-drawn rounded Fluent buttons)
		c.markAllBtn = t.controlFont(h, "Button", "全部已读", 0x0001000B, t.fontBody, centerMarkAllID, 672, 18, 90, 32)
		c.clearBtn = t.controlFont(h, "Button", "清空记录", 0x0001000B, t.fontBody, centerClearID, 724, 18, 90, 32)
		c.settingsBtn = t.controlFont(h, "Button", "设置", 0x0001000B, t.fontBody, centerSettingsID, 824, 18, 38, 32)

		// Left master pane: segmented filter tabs + search + owner-drawn card list
		c.tabAll = t.controlFont(h, "Button", "全部", 0x0001000B, t.fontSmall, centerTabAllID, 29, 95, 108, 24)
		c.tabUnread = t.controlFont(h, "Button", "未读", 0x0001000B, t.fontSmall, centerTabUnreadID, 140, 95, 108, 24)
		c.tabAlert = t.controlFont(h, "Button", "异常", 0x0001000B, t.fontSmall, centerTabAlertID, 251, 95, 108, 24)

		c.search = t.controlFont(h, "Edit", "", 0x00010080, t.fontSmall, centerSearchID, 34, 134, 320, 20)
		send(c.search, 0x1501, 1, ptr(utf16("搜索标题、来源或正文..."))) // EM_SETCUEBANNER

		// WS_VSCROLL | LBS_NOTIFY | LBS_OWNERDRAWFIXED | LBS_NOINTEGRALHEIGHT
		c.list = t.control(h, "ListBox", "", 0x00200111, centerListID, 22, 170, 344, 386)
		send(c.list, 0x01a0, 0, int(t.px(66))) // LB_SETITEMHEIGHT

		// Right detail pane: borderless selectable body + footer buttons
		c.body = t.controlFont(h, "Edit", "", 0x00200844, t.fontBody, 0, 404, 186, 442, 282)
		c.readToggle = t.controlFont(h, "Button", "标为未读", 0x0001000B, t.fontBody, centerReadToggle, 404, 522, 90, 32)
		c.copyBtn = t.controlFont(h, "Button", "复制内容", 0x0001000B, t.fontBody, centerCopyID, 502, 522, 90, 32)
		c.open = t.controlFont(h, "Button", "打开报告 ↗", 0x0001000B, t.fontBold, centerOpenID, 736, 522, 110, 32)
	}
	t.layoutPanel(c.hwnd)
	t.renderHistory()
	raisePanel(c.hwnd)
	return call(user32, "IsWindow", c.hwnd) != 0 && call(user32, "IsWindowVisible", c.hwnd) != 0 &&
		call(user32, "IsWindow", c.body) != 0 && call(user32, "IsWindowVisible", c.body) != 0
}
func (t *tray) showCenterFor(id string) bool {
	if t.history.index(id) < 0 {
		return false
	}
	t.center.selected = id
	t.center.filter = ""
	t.center.query = ""
	if t.center.search != 0 {
		put(t.center.search, "")
	}
	return t.showCenter() && t.center.selected == id
}

func (t *tray) centerFilterCounts() (total, unread, alert int) {
	total = len(t.history)
	for _, item := range t.history {
		if !item.Read {
			unread++
		}
		lvl := strings.ToLower(item.Notice.Level)
		if lvl == "error" || lvl == "warning" {
			alert++
		}
	}
	return
}

func (t *tray) rebuildCenterVisible() {
	c := &t.center
	q := strings.ToLower(strings.TrimSpace(c.query))
	c.visible = c.visible[:0]
	for i, item := range t.history {
		if c.filter == "unread" && item.Read {
			continue
		}
		if c.filter == "alert" {
			lvl := strings.ToLower(item.Notice.Level)
			if lvl != "error" && lvl != "warning" {
				continue
			}
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(item.Notice.Title), q) &&
				!strings.Contains(strings.ToLower(item.Notice.Body), q) &&
				!strings.Contains(strings.ToLower(item.Notice.App), q) {
				continue
			}
		}
		c.visible = append(c.visible, i)
	}
}

func (t *tray) visibleRowForID(id string) int {
	if id == "" {
		return -1
	}
	for row, idx := range t.center.visible {
		if idx >= 0 && idx < len(t.history) && t.history[idx].Notice.ID == id {
			return row
		}
	}
	return -1
}

func (t *tray) invalidateCenterButtons() {
	c := &t.center
	for _, btn := range []uintptr{c.tabAll, c.tabUnread, c.tabAlert, c.readToggle, c.copyBtn, c.open, c.markAllBtn, c.clearBtn} {
		if btn != 0 {
			call(user32, "InvalidateRect", btn, 0, 0)
		}
	}
}

func (t *tray) renderCenterHeader() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	total, unread, alert := t.centerFilterCounts()
	put(c.tabAll, fmt.Sprintf("全部 %d", total))
	put(c.tabUnread, fmt.Sprintf("未读 %d", unread))
	put(c.tabAlert, fmt.Sprintf("异常 %d", alert))
	call(user32, "InvalidateRect", c.hwnd, 0, 0)
	t.invalidateCenterButtons()
}

func (t *tray) renderCenterDetail() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	i := t.history.index(c.selected)
	if i < 0 && len(c.visible) > 0 {
		i = c.visible[0]
		c.selected = t.history[i].Notice.ID
	}
	if i >= 0 {
		if row := t.visibleRowForID(c.selected); row >= 0 {
			send(c.list, 0x186, row, 0) // LB_SETCURSEL
		}
		n := t.history[i].Notice
		bodyText := strings.ReplaceAll(strings.ReplaceAll(n.Body, "\r\n", "\n"), "\n", "\r\n")
		if strings.TrimSpace(bodyText) == "" {
			bodyText = "（无正文内容）"
		}
		put(c.body, bodyText)
		if t.history[i].Read {
			put(c.readToggle, "标为未读")
		} else {
			put(c.readToggle, "标为已读")
		}
		call(user32, "EnableWindow", c.readToggle, 1)
		call(user32, "EnableWindow", c.copyBtn, 1)
		if reportURL(n.URL) != "" {
			call(user32, "EnableWindow", c.open, 1)
		} else {
			call(user32, "EnableWindow", c.open, 0)
		}
		call(user32, "InvalidateRect", c.hwnd, 0, 0)
		t.invalidateCenterButtons()
		return
	}
	c.selected = ""
	msg := "选择一条通知查看完整内容"
	if len(t.history) == 0 {
		msg = "还没有已展示的通知。新通知到达后可在这里回看。"
	} else if len(c.visible) == 0 {
		msg = "当前筛选条件下没有匹配的通知。试试切换标签或清空搜索关键词。"
	}
	put(c.body, msg)
	put(c.readToggle, "标为未读")
	call(user32, "EnableWindow", c.readToggle, 0)
	call(user32, "EnableWindow", c.copyBtn, 0)
	call(user32, "EnableWindow", c.open, 0)
	call(user32, "InvalidateRect", c.hwnd, 0, 0)
	t.invalidateCenterButtons()
}

func (t *tray) renderHistoryRow(historyIdx int) {
	c := &t.center
	if c.hwnd == 0 || historyIdx < 0 || historyIdx >= len(t.history) {
		return
	}
	// If filtering by unread, read-state changes membership -> full filtered refresh.
	if c.filter == "unread" {
		t.renderHistory()
		return
	}
	for row, idx := range c.visible {
		if idx == historyIdx {
			var itemRect rect
			if send(c.list, 0x0198, row, ptr(&itemRect)) != ^uintptr(0) { // LB_GETITEMRECT
				call(user32, "InvalidateRect", c.list, ptr(&itemRect), 0)
			} else {
				call(user32, "InvalidateRect", c.list, 0, 0)
			}
			return
		}
	}
}

func (t *tray) renderHistory() {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	t.rebuildCenterVisible()
	t.renderCenterHeader()
	top := int(send(c.list, 0x18e, 0, 0)) // LB_GETTOPINDEX
	send(c.list, 0x000B, 0, 0)            // WM_SETREDRAW = FALSE
	send(c.list, 0x184, 0, 0)             // LB_RESETCONTENT
	if len(c.visible) > 0 {
		send(c.list, 0x01a8, len(c.visible), len(c.visible)*8) // LB_INITSTORAGE
	}
	for _, idx := range c.visible {
		send(c.list, 0x180, 0, uintptr(idx)) // LB_ADDSTRING (owner-drawn without LBS_HASSTRINGS stores itemData)
	}
	t.renderCenterDetail()
	if top > 0 && top < len(c.visible) {
		send(c.list, 0x197, top, 0) // LB_SETTOPINDEX
	}
	send(c.list, 0x000B, 1, 0) // WM_SETREDRAW = TRUE
	call(user32, "InvalidateRect", c.list, 0, 0)
}

func (t *tray) centerCommand(id, event int) {
	c := &t.center
	switch id {
	case centerListID:
		if event == 1 { // LBN_SELCHANGE
			row := int(send(c.list, 0x188, 0, 0)) // LB_GETCURSEL
			if row >= 0 && row < len(c.visible) {
				idx := c.visible[row]
				if idx >= 0 && idx < len(t.history) {
					c.selected = t.history[idx].Notice.ID
					if t.history.mark(c.selected) {
						t.closeNoticeCard(c.selected)
						t.scheduleHistorySave()
						t.renderCenterHeader()
						t.renderHistoryRow(idx)
					}
					t.renderCenterDetail()
				}
			}
		}
	case centerSettingsID:
		t.showSettings()
	case centerOpenID:
		if i := t.history.index(c.selected); i >= 0 && t.open(t.history[i].Notice.URL) {
			t.markRead(c.selected)
			t.closeNoticeCard(c.selected)
		}
	case centerMarkAllID:
		changed := false
		for i := range t.history {
			if !t.history[i].Read {
				t.history[i].Read = true
				changed = true
			}
		}
		if changed {
			for len(t.cards) > 0 {
				t.closeCard(t.cards[0])
			}
			t.historyChanged()
		}
	case centerClearID:
		if call(user32, "MessageBoxW", c.hwnd, ptr(utf16("清空本机所有通知记录？此操作无法撤销。")), ptr(utf16("DeskPing")), 0x134) == 6 {
			if err := t.clearHistoryFile(); err != nil {
				call(user32, "MessageBoxW", c.hwnd, ptr(utf16("无法删除本地通知文件")), ptr(utf16("DeskPing")), 0x10)
				return
			}
			t.history, t.historyError = nil, false
			for len(t.cards) > 0 {
				t.closeCard(t.cards[0])
			}
			c.selected = ""
			t.renderHistory()
		}
	case centerReadToggle:
		if i := t.history.index(c.selected); i >= 0 {
			t.history[i].Read = !t.history[i].Read
			if t.history[i].Read {
				t.closeNoticeCard(c.selected)
			}
			t.scheduleHistorySave()
			t.renderCenterHeader()
			t.renderHistoryRow(i)
			t.renderCenterDetail()
		}
	case centerTabAllID:
		if c.filter != "" {
			c.filter = ""
			t.renderHistory()
		}
	case centerTabUnreadID:
		if c.filter != "unread" {
			c.filter = "unread"
			t.renderHistory()
		}
	case centerTabAlertID:
		if c.filter != "alert" {
			c.filter = "alert"
			t.renderHistory()
		}
	case centerSearchID:
		if event == 0x0300 { // EN_CHANGE
			next := value(c.search)
			if next != c.query {
				c.query = next
				t.renderHistory()
			}
		}
	case centerCopyID:
		if i := t.history.index(c.selected); i >= 0 {
			n := t.history[i].Notice
			var sb strings.Builder
			sb.WriteString(n.Title)
			if strings.TrimSpace(n.Body) != "" {
				sb.WriteString("\r\n\r\n")
				sb.WriteString(strings.ReplaceAll(strings.ReplaceAll(n.Body, "\r\n", "\n"), "\n", "\r\n"))
			}
			if u := reportURL(n.URL); u != "" {
				sb.WriteString("\r\n\r\n")
				sb.WriteString(u)
			}
			if copyTextToClipboard(c.hwnd, sb.String()) {
				c.copiedUntil = time.Now().Add(2 * time.Second)
				put(c.copyBtn, "已复制 ✓")
				call(user32, "InvalidateRect", c.copyBtn, 0, 0)
				call(user32, "SetTimer", c.hwnd, 99, 2000, 0)
			}
		}
	}
}

func (t *tray) paintCenterBackground(dc uintptr, w, h int32) {
	p := t.px
	dx := p(centerSplit(w*96/t.dpi) - 386)
	c := &t.center
	// Charcoal Aurora gradient obsidian canvas
	fillGradient(dc, rect{0, 0, w, h}, clrBg, clrBgBot, false)

	// Dark obsidian header with subtle indigo-cyan feathered 1px bottom hairline
	fillGradient(dc, rect{0, 0, w, p(68)}, clrHeader, clrHeaderBot, false)
	drawFeatheredDivider(dc, 0, p(67), w, clrDivider, clrHeaderGlow)

	// Header title + unread pill + subtitle
	title := "通知中心"
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontTitle))
	draw(dc, title, rect{p(20), p(12), p(200), p(38)}, clrText, 0x0820)
	titleW := measureTextWidth(dc, t.fontOrStock(t.fontTitle), title)

	total, unread, _ := t.centerFilterCounts()
	pillText := "已全部读完"
	pillBg, pillFg := clrNeutralBg, clrMuted
	if unread > 0 {
		pillText = fmt.Sprintf("%d 未读", unread)
		pillBg, pillFg = clrPillBg, clrPillFg
	}
	pillW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), pillText) + p(16)
	pillL := p(20) + titleW + p(12)
	pillR := rect{pillL, p(15), pillL + pillW, p(35)}
	drawRoundedBox(dc, pillR, p(10), pillBg, pillBg)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	draw(dc, pillText, pillR, pillFg, 0x0825)

	days := t.pref.HistoryDays
	if days <= 0 {
		days = t.cfg.historyRetentionDays()
	}
	sub := fmt.Sprintf("共 %d 条本地加密记录  ·  自动清理 %d 天前", total, days)
	subClr := clrMuted
	if t.historyError {
		sub = "本地记录读写失败，当前仅保存在内存"
		subClr = clrDanger
	}
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	draw(dc, sub, rect{p(20), p(41), p(650), p(60)}, subClr, 0x0820)

	// Left master card + elevated top filter area + recessed filter track + dark search input + divider
	drawGradientRoundedBox(dc, rect{p(16), p(82), p(372) + dx, h - p(16)}, p(12), clrCard, clrCardBot, clrBorder, false)
	fillGradient(dc, rect{p(17), p(83), p(371) + dx, p(165)}, clrCardAlt, clrCardAltBot, false)
	drawRoundedBox(dc, rect{p(26), p(92), p(362) + dx, p(122)}, p(8), clrTrackBg, clrTrackBg)
	drawRoundedBox(dc, rect{p(26), p(129), p(362) + dx, p(158)}, p(8), clrInputBg, clrInputBdr)
	fillFast(dc, rect{p(17), p(165), p(371) + dx, p(166)}, clrDivider)

	// Right detail card + elevated header strip + footer divider
	drawGradientRoundedBox(dc, rect{p(386) + dx, p(82), w - p(16), h - p(16)}, p(12), clrCard, clrCardBot, clrBorder, false)
	fillGradient(dc, rect{p(387) + dx, p(83), w - p(17), p(177)}, clrCardAlt, clrCardAltBot, false)
	fillFast(dc, rect{p(387) + dx, h - p(70), w - p(17), h - p(69)}, clrDivider)

	// Detail structured header & optional URL pill
	if i := t.history.index(c.selected); i >= 0 {
		n := t.history[i].Notice
		lbl, fg, bg, bar := noticeLevelMeta(n.Level)
		// Level badge with colored dot
		lblW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), lbl)
		badgeR := rect{p(404) + dx, p(96), p(404) + dx + lblW + p(26), p(118)}
		drawRoundedBox(dc, badgeR, p(11), bg, bg)
		drawCircle(dc, badgeR.Left+p(10), (badgeR.Top+badgeR.Bottom)/2, p(3), bar)
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
		draw(dc, lbl, rect{badgeR.Left + p(18), badgeR.Top, badgeR.Right - p(6), badgeR.Bottom}, fg, 0x0824)

		// App badge (if present)
		if app := strings.TrimSpace(n.App); app != "" {
			appW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), app) + p(16)
			appL := badgeR.Right + p(8)
			appR := rect{appL, p(96), min(appL+appW, w-p(170)), p(118)}
			drawRoundedBox(dc, appR, p(11), clrNeutralBg, clrNeutralBg)
			draw(dc, app, rect{appR.Left + p(8), appR.Top, appR.Right - p(8), appR.Bottom}, clrNeutralFg, 0x8824)
		}

		// Right-aligned full timestamp
		if !n.Received.IsZero() {
			ts := n.Received.Format("2006-01-02 15:04:05")
			draw(dc, ts, rect{w - p(180), p(96), w - p(34), p(118)}, clrMuted, 0x0826)
		}

		// Full title (up to 2 lines)
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontTitle))
		draw(dc, n.Title, rect{p(404) + dx, p(126), w - p(34), p(172)}, clrText, 0x8810)

		// Header/body separator
		fillFast(dc, rect{p(387) + dx, p(177), w - p(17), p(178)}, clrDivider)

		// URL info bar above footer
		if u := reportURL(n.URL); u != "" {
			urlBox := rect{p(404) + dx, h - p(104), w - p(34), h - p(78)}
			drawRoundedBox(dc, urlBox, p(8), clrInputBg, clrBorder)
			call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
			draw(dc, u, rect{urlBox.Left + p(10), urlBox.Top, urlBox.Right - p(66), urlBox.Bottom}, clrMuted, 0x8824)
			draw(dc, "可打开", rect{urlBox.Right - p(60), urlBox.Top, urlBox.Right - p(10), urlBox.Bottom}, clrDotUnread, 0x0826)
		}
	} else {
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
		draw(dc, "详情预览", rect{p(404) + dx, p(102), w - p(34), p(126)}, clrText, 0x0820)
		fillFast(dc, rect{p(387) + dx, p(134), w - p(17), p(135)}, clrDivider)
	}
}

func (t *tray) drawCenterItem(dis *drawItemStruct) uintptr {
	if dis == nil || dis.HDC == 0 {
		return 0
	}
	if dis.CtlType == 2 && dis.CtlID == centerListID { // ODT_LISTBOX
		t.drawCenterListRow(dis)
		return 1
	}
	if dis.CtlType == 4 { // ODT_BUTTON
		t.drawCenterButton(dis)
		return 1
	}
	return 0
}

func (t *tray) drawCenterListRow(dis *drawItemStruct) {
	if dis.ItemID == 0xFFFFFFFF {
		return
	}
	row := int(dis.ItemID)
	r := dis.RcItem
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 {
		return
	}
	p := t.px

	// Buffer each row off-screen for flicker-free scrolling
	drawRow := func(dc uintptr, rw, rh int32) {
		fillFast(dc, rect{0, 0, rw, rh}, clrCard)
		if row < 0 || row >= len(t.center.visible) {
			return
		}
		idx := t.center.visible[row]
		if idx < 0 || idx >= len(t.history) {
			return
		}
		item := t.history[idx]
		n := item.Notice
		selected := (dis.ItemState & 1) != 0 // ODS_SELECTED
		_, fg, bg, bar := noticeLevelMeta(n.Level)

		cardR := rect{p(4), p(3), rw - p(4), rh - p(3)}
		if selected {
			drawGradientRoundedBox(dc, cardR, p(10), clrSelBg, clrSelBg2, clrSelBorder, true)
		} else {
			drawGradientRoundedBox(dc, cardR, p(10), clrRowBg, clrCardBot, clrRowBorder, false)
		}

		// Left 3px level accent bar
		barR := rect{cardR.Left + p(1), cardR.Top + p(9), cardR.Left + p(4), cardR.Bottom - p(9)}
		drawRoundedBox(dc, barR, p(2), bar, bar)

		// Row 1: unread dot + title + relative time
		textL := cardR.Left + p(12)
		if !item.Read {
			drawCircle(dc, textL+p(3), cardR.Top+p(17), p(3), clrDotUnread)
			textL += p(12)
		}
		timeStr := formatRelativeTime(n.Received, time.Now())
		timeW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), timeStr)
		timeL := cardR.Right - p(10) - timeW
		if timeL < textL+p(80) {
			timeL = textL + p(80)
		}
		titleFont := t.fontOrStock(t.fontBody)
		titleClr := clrTextSub
		if !item.Read {
			titleFont = t.fontOrStock(t.fontBold)
			titleClr = clrText
		}
		call(gdi, "SelectObject", dc, titleFont)
		cleanTitle := strings.Join(strings.Fields(n.Title), " ")
		draw(dc, cleanTitle, rect{textL, cardR.Top + p(7), timeL - p(6), cardR.Top + p(27)}, titleClr, 0x8824) // DT_END_ELLIPSIS | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX

		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
		draw(dc, timeStr, rect{timeL, cardR.Top + p(7), cardR.Right - p(10), cardR.Top + p(27)}, clrMuted, 0x0826)

		// Row 2: single-line body preview + source app pill
		previewL := cardR.Left + p(12)
		previewR := cardR.Right - p(10)
		if app := strings.TrimSpace(n.App); app != "" {
			appW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), app) + p(12)
			if appW > p(110) {
				appW = p(110)
			}
			appBox := rect{cardR.Right - p(10) - appW, cardR.Top + p(33), cardR.Right - p(10), cardR.Top + p(51)}
			drawRoundedBox(dc, appBox, p(6), bg, bg)
			draw(dc, app, rect{appBox.Left + p(5), appBox.Top, appBox.Right - p(5), appBox.Bottom}, fg, 0x8825)
			previewR = appBox.Left - p(8)
		}
		preview := strings.Join(strings.Fields(n.Body), " ")
		if preview == "" {
			preview = "（无正文内容）"
		}
		draw(dc, preview, rect{previewL, cardR.Top + p(33), previewR, cardR.Top + p(51)}, clrMuted, 0x8824)
	}

	memDC := call(gdi, "CreateCompatibleDC", dis.HDC)
	var bmp uintptr
	if memDC != 0 {
		bmp = call(gdi, "CreateCompatibleBitmap", dis.HDC, int(w), int(h))
	}
	if memDC != 0 && bmp != 0 {
		oldBmp := call(gdi, "SelectObject", memDC, bmp)
		oldFont := call(gdi, "GetCurrentObject", memDC, 6)
		call(gdi, "SetBkMode", memDC, 1)
		drawRow(memDC, w, h)
		if oldFont != 0 {
			call(gdi, "SelectObject", memDC, oldFont)
		}
		call(gdi, "BitBlt", dis.HDC, int(r.Left), int(r.Top), int(w), int(h), memDC, 0, 0, 0x00CC0020)
		call(gdi, "SelectObject", memDC, oldBmp)
		call(gdi, "DeleteObject", bmp)
		call(gdi, "DeleteDC", memDC)
		return
	}
	if memDC != 0 {
		call(gdi, "DeleteDC", memDC)
	}
	// Fallback direct draw
	oldFont := call(gdi, "GetCurrentObject", dis.HDC, 6)
	fillFast(dis.HDC, r, clrCard)
	if oldFont != 0 {
		call(gdi, "SelectObject", dis.HDC, oldFont)
	}
}

func (t *tray) drawCenterButton(dis *drawItemStruct) {
	p := t.px
	r := dis.RcItem
	pressed := (dis.ItemState & 1) != 0  // ODS_SELECTED
	disabled := (dis.ItemState & 4) != 0 // ODS_DISABLED
	label := value(dis.HwndItem)
	if dis.CtlID == centerCopyID && !t.center.copiedUntil.IsZero() && time.Now().After(t.center.copiedUntil) {
		t.center.copiedUntil = time.Time{}
		label = "复制内容"
	}

	var parentBg, fillTop, fillBot, borderClr, textClr uintptr
	horizontal := false
	font := t.fontOrStock(t.fontBody)
	radius := p(8)

	switch dis.CtlID {
	case centerTabAllID, centerTabUnreadID, centerTabAlertID:
		parentBg = clrTrackBg
		radius = p(6)
		font = t.fontOrStock(t.fontSmall)
		active := (dis.CtlID == centerTabAllID && t.center.filter == "") ||
			(dis.CtlID == centerTabUnreadID && t.center.filter == "unread") ||
			(dis.CtlID == centerTabAlertID && t.center.filter == "alert")
		if active {
			fillTop, fillBot, borderClr, textClr = clrTabActTop, clrTabActBot, clrTabActBdr, clrTabActFg
			font = t.fontOrStock(t.fontBold)
		} else if pressed {
			fillTop, fillBot, borderClr, textClr = clrDivider, clrDivider, clrDivider, clrText
		} else {
			fillTop, fillBot, borderClr, textClr = clrTrackBg, clrTrackBg, clrTrackBg, clrMuted
		}
	case centerOpenID:
		parentBg = clrCardBot
		font = t.fontOrStock(t.fontBold)
		horizontal = true
		if disabled {
			fillTop, fillBot, borderClr, textClr = clrDisabledBg, clrDisabledBg, clrDivider, clrDisabledFg
		} else if pressed {
			fillTop, fillBot, borderClr, textClr = clrAccentPrs, clrAccentEnd, clrAccentPrs, clrText
		} else {
			fillTop, fillBot, borderClr, textClr = clrAccentTop, clrAccentEnd, clrAccent, clrText
		}
	case centerClearID:
		parentBg = clrHeader
		if pressed {
			fillTop, fillBot, borderClr, textClr = clrDangerBg, clrDangerBg, clrDangerBar, clrDanger
		} else {
			fillTop, fillBot, borderClr, textClr = clrHeader, clrHeaderBot, clrBtnBorder, clrMuted
		}
	case centerMarkAllID:
		parentBg = clrHeader
		if pressed {
			fillTop, fillBot, borderClr, textClr = clrSelBg, clrSelBg2, clrSelBorder, clrPillFg
		} else {
			fillTop, fillBot, borderClr, textClr = clrBtnTop, clrBtnBot, clrBtnBorder, clrText
		}
	default: // centerReadToggle, centerCopyID
		parentBg = clrCardBot
		if disabled {
			fillTop, fillBot, borderClr, textClr = clrDisabledBg, clrDisabledBg, clrDivider, clrDisabledFg
		} else if pressed {
			fillTop, fillBot, borderClr, textClr = clrSelBg, clrSelBg2, clrSelBorder, clrPillFg
		} else {
			fillTop, fillBot, borderClr, textClr = clrBtnTop, clrBtnBot, clrBtnBorder, clrText
		}
	}

	fillFast(dis.HDC, r, parentBg)
	if fillTop == fillBot {
		drawRoundedBox(dis.HDC, r, radius, fillTop, borderClr)
	} else {
		drawGradientRoundedBox(dis.HDC, r, radius, fillTop, fillBot, borderClr, horizontal)
	}
	oldFont := call(gdi, "SelectObject", dis.HDC, font)
	draw(dis.HDC, label, r, textClr, 0x0825)
	call(gdi, "SelectObject", dis.HDC, oldFont)
}
