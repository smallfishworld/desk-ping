package main

import (
	"fmt"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"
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
	renderedDetailID, renderedBodyText                                        string
	renderedBodyLink                                                          bool
	filter                                                                    string // "", "unread", "alert"
	query                                                                     string
	visible                                                                   []int
	copiedUntil                                                               time.Time
	bodyHeight                                                                int32
	bodyLineHeight                                                            int32
	scrollDrag                                                                uintptr
	scrollGrab                                                                int32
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
		// Header action buttons (owner-drawn rounded Fluent buttons, aligned to w - uiMargin)
		c.markAllBtn = t.controlFont(h, "Button", "全部已读", 0x0001000B, t.fontBody, centerMarkAllID, 626, 18, 96, int(uiControlH))
		c.clearBtn = t.controlFont(h, "Button", "清空记录", 0x0001000B, t.fontBody, centerClearID, 730, 18, 88, int(uiControlH))
		c.settingsBtn = t.controlFont(h, "Button", "设置", 0x0001000B, t.fontBody, centerSettingsID, 826, 18, 34, int(uiControlH))

		// Left master pane: segmented filter tabs in a dark trough + search + owner-drawn card list
		c.tabAll = t.controlFont(h, "Button", "全部", 0x0001000B, t.fontSmall, centerTabAllID, 35, 95, 100, 26)
		c.tabUnread = t.controlFont(h, "Button", "未读", 0x0001000B, t.fontSmall, centerTabUnreadID, 138, 95, 100, 26)
		c.tabAlert = t.controlFont(h, "Button", "异常", 0x0001000B, t.fontSmall, centerTabAlertID, 241, 95, 100, 26)

		c.search = t.controlFont(h, "Edit", "", 0x00010080, t.fontSmall, centerSearchID, 42, 140, 297, int(uiEditInnerH))
		send(c.search, 0x1501, 1, ptr(utf16("搜索标题、来源或正文..."))) // EM_SETCUEBANNER

		// LBS_NOTIFY | LBS_OWNERDRAWFIXED | LBS_NOINTEGRALHEIGHT
		c.list = t.control(h, "ListBox", "", 0x00010111, centerListID, 28, 176, 321, 356)
		send(c.list, 0x01a0, 0, int(centerRowHeight(t.dpi))) // LB_SETITEMHEIGHT

		// Right detail pane: borderless selectable body + footer buttons
		c.body = t.controlFont(h, "Edit", "", 0x00010844, t.fontBody, 0, 387, int(centerBodyTop), 445, 222)
		installCenterScrolling(c.body, false)
		installCenterScrolling(c.list, true)
		c.readToggle = t.controlFont(h, "Button", "标为未读", 0x0001000B, t.fontBody, centerReadToggle, 387, 495, 92, int(uiPrimaryH))
		c.copyBtn = t.controlFont(h, "Button", "复制内容", 0x0001000B, t.fontBody, centerCopyID, 487, 495, 92, int(uiPrimaryH))
		c.open = t.controlFont(h, "Button", "打开报告 ↗", 0x0001000B, t.fontBold, centerOpenID, 728, 495, 116, int(uiPrimaryH))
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
	putIfChanged(c.tabAll, fmt.Sprintf("全部 %d", total))
	putIfChanged(c.tabUnread, fmt.Sprintf("未读 %d", unread))
	putIfChanged(c.tabAlert, fmt.Sprintf("异常 %d", alert))
	call(user32, "InvalidateRect", c.hwnd, 0, 0)
	t.invalidateCenterButtons()
}

// Updating an unchanged native Edit resets its selection and scrolling.
func (t *tray) updateCenterBody(id, bodyText string, link bool) {
	c := &t.center
	if c.renderedDetailID == id && c.renderedBodyText == bodyText && c.renderedBodyLink == link {
		return
	}
	c.renderedDetailID, c.renderedBodyText, c.renderedBodyLink = id, bodyText, link
	put(c.body, bodyText)
	t.layoutPanel(c.hwnd)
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
		if row := t.visibleRowForID(c.selected); row >= 0 && int(send(c.list, 0x188, 0, 0)) != row {
			send(c.list, 0x186, row, 0) // LB_SETCURSEL
		}
		n := t.history[i].Notice
		bodyText := strings.ReplaceAll(strings.ReplaceAll(n.Body, "\r\n", "\n"), "\n", "\r\n")
		if strings.TrimSpace(bodyText) == "" {
			bodyText = "（无正文内容）"
		}
		t.updateCenterBody(c.selected, bodyText, reportURL(n.URL) != "")
		if t.history[i].Read {
			putIfChanged(c.readToggle, "标为未读")
		} else {
			putIfChanged(c.readToggle, "标为已读")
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
	t.updateCenterBody("", msg, false)
	putIfChanged(c.readToggle, "标为未读")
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
	t.refreshCenterHistory(false)
}

// Preserve a just-read detail during background refresh, but not after an
// explicit filter change that excludes the selected notification.
func (t *tray) refreshCenterHistory(filterChanged bool) {
	c := &t.center
	if c.hwnd == 0 {
		return
	}
	t.rebuildCenterVisible()
	if filterChanged && t.visibleRowForID(c.selected) < 0 {
		c.selected = ""
	}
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
	if !filterChanged && top > 0 && top < len(c.visible) {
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
			t.refreshCenterHistory(true)
		}
	case centerTabUnreadID:
		if c.filter != "unread" {
			c.filter = "unread"
			t.refreshCenterHistory(true)
		}
	case centerTabAlertID:
		if c.filter != "alert" {
			c.filter = "alert"
			t.refreshCenterHistory(true)
		}
	case centerSearchID:
		if event == 0x0300 { // EN_CHANGE
			next := value(c.search)
			if next != c.query {
				c.query = next
				t.refreshCenterHistory(true)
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
	split := centerSplit(w * 96 / t.dpi)
	c := &t.center
	// Charcoal Aurora gradient obsidian canvas
	fillGradient(dc, rect{0, 0, w, h}, clrBg, clrBgBot, false)

	// Dark obsidian header with subtle indigo-cyan feathered 1px bottom hairline
	fillGradient(dc, rect{0, 0, w, p(68)}, clrHeader, clrHeaderBot, false)
	drawFeatheredDivider(dc, 0, p(67), w, clrDivider, clrHeaderGlow)

	// Header title + unread pill + subtitle (aligned to uiMargin = 20)
	total, unread, _ := t.centerFilterCounts()
	title := fmt.Sprintf("%d 条未读", unread)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontTitle))
	draw(dc, title, rect{p(uiMargin), p(12), p(200), p(38)}, clrText, 0x0820)
	titleW := measureTextWidth(dc, t.fontOrStock(t.fontTitle), title)

	pillText := "离线"
	pillBg, pillFg := clrNeutralBg, clrMuted
	if strings.HasPrefix(t.status, "已连接 ") {
		pillText = "● 在线"
		pillBg, pillFg = clrPillBg, clrPillFg
	}
	pillW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), pillText) + p(16)
	pillL := p(uiMargin) + titleW + p(10)
	pillR := rect{pillL, p(15), pillL + pillW, p(35)}
	drawRadiusBox(dc, pillR, p(10), pillBg, pillBg)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	draw(dc, pillText, pillR, pillFg, 0x0825)

	days := t.pref.HistoryDays
	if days <= 0 {
		days = t.cfg.historyRetentionDays()
	}
	sub := fmt.Sprintf("历史记录保存在本机 · 自动清理 %d 天前", days)
	subClr := clrMuted
	if t.historyError {
		sub = "本地记录读写失败，当前仅保存在内存"
		subClr = clrDanger
	}
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	draw(dc, sub, rect{p(uiMargin), p(41), w - p(266), p(60)}, subClr, 0x0820)

	// A single outer card, continuous vertical divider, segmented tab trough, and search frame.
	drawRadiusBox(dc, rect{p(uiMargin), p(80), w - p(uiMargin), h - p(40)}, p(uiRadiusCard), clrCard, clrBorder)
	fillFast(dc, rect{p(split - 6), p(81), p(split - 5), h - p(41)}, clrDivider)
	drawRadiusBox(dc, rect{p(32), p(92), p(split - 20), p(124)}, p(uiRadiusCtrl), clrInputBg, clrDivider)
	drawRadiusBox(dc, rect{p(32), p(134), p(split - 20), p(166)}, p(uiRadiusCtrl), clrInputBg, clrInputBdr)
	fillFast(dc, rect{p(split - 5), h - p(96), w - p(uiMargin + 1), h - p(95)}, clrDivider)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	statusColor := clrMuted
	if strings.HasPrefix(t.status, "已连接 ") {
		statusColor = clrDotUnread
	}
	drawCircle(dc, p(24), h-p(20), p(3), statusColor)
	draw(dc, t.status, rect{p(34), h - p(34), w - p(150), h - p(6)}, clrMuted, 0x8824)
	draw(dc, fmt.Sprintf("本机记录 %d 条", total), rect{w - p(145), h - p(34), w - p(uiMargin), h - p(6)}, clrMuted, 0x0826)
	t.paintCenterScrollIndicators(dc)
	// Detail structured header & optional URL pill (right edge aligned to w - 36)
	detailR := w - p(uiMargin+uiCardPad)
	if i := t.history.index(c.selected); i >= 0 {
		n := t.history[i].Notice
		lbl, fg, bg, bar := noticeLevelMeta(n.Level)
		// Level badge with colored dot
		lblW := measureTextWidth(dc, t.fontOrStock(t.fontSmall), lbl)
		badgeR := rect{p(split + 18), p(96), p(split+18) + lblW + p(26), p(118)}
		drawRadiusBox(dc, badgeR, p(11), bg, bg)
		drawCircle(dc, badgeR.Left+p(10), (badgeR.Top+badgeR.Bottom)/2, p(3), bar)
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
		draw(dc, lbl, rect{badgeR.Left + p(18), badgeR.Top, badgeR.Right - p(6), badgeR.Bottom}, fg, 0x0824)

		// Right-aligned full timestamp
		if !n.Received.IsZero() {
			ts := n.Received.Format("2006-01-02 15:04:05")
			draw(dc, ts, rect{detailR - p(160), p(96), detailR, p(118)}, clrMuted, 0x0826)
		}

		// Full title (up to 2 lines)
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontTitle))
		draw(dc, n.Title, rect{p(split + 18), p(centerTitleTop), detailR, p(centerTitleBottom)}, clrText, 0x8810)

		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
		draw(dc, "来源："+n.App, rect{p(split + 18), p(centerTitleBottom), detailR, p(centerDetailDivider - 3)}, clrMuted, 0x8824)
		// Header/body separator
		fillFast(dc, rect{p(split + 18), p(centerDetailDivider), detailR, p(centerDetailDivider) + 1}, clrDivider)

		// URL info bar above footer
		if u := reportURL(n.URL); u != "" {
			urlTop := p(centerBodyTop) + c.bodyHeight + p(22)
			draw(dc, "报告链接", rect{p(split + 18), urlTop - p(17), detailR, urlTop}, clrMuted, 0x0824)
			urlBox := rect{p(split + 18), urlTop, detailR, urlTop + p(28)}
			drawRadiusBox(dc, urlBox, p(uiRadiusCtrl), clrInputBg, clrBorder)
			call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
			draw(dc, "↗  "+u, rect{urlBox.Left + p(10), urlBox.Top, urlBox.Right - p(66), urlBox.Bottom}, clrDotUnread, 0x8824)
			draw(dc, "可打开", rect{urlBox.Right - p(60), urlBox.Top, urlBox.Right - p(10), urlBox.Bottom}, clrDotUnread, 0x0826)
		}
	} else {
		call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
		draw(dc, "详情预览", rect{p(split + 18), p(102), detailR, p(126)}, clrText, 0x0820)
		fillFast(dc, rect{p(split + 18), p(134), detailR, p(135)}, clrDivider)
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
	p := func(n int32) int32 { return n * h / centerRowDIP }
	bodyFont, smallFont := t.fontOrStock(t.fontBody), t.fontOrStock(t.fontSmall)
	if m := panels[t.center.hwnd]; m != nil && m.rowFonts[0] != 0 {
		bodyFont, smallFont = m.rowFonts[0], m.rowFonts[1]
	}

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
		label, fg, bg, _ := noticeLevelMeta(n.Level)
		cardR := rect{p(4), p(2), rw - p(4), rh - p(2)}
		if selected {
			drawRadiusBox(dc, cardR, p(uiRadiusCtrl), clrSelBg, rgb(57, 86, 100))
			drawRadiusBox(dc, rect{cardR.Left, cardR.Top + p(6), cardR.Left + p(3), cardR.Bottom - p(6)}, p(2), clrDotUnread, clrDotUnread)
		} else {
			fillFast(dc, rect{cardR.Left + p(4), rh - 1, cardR.Right - p(4), rh}, clrDivider)
		}
		font := smallFont
		call(gdi, "SelectObject", dc, font)
		marker := centerRowMarker(rh, item.Read)
		badge := rect{marker.contentLeft, cardR.Top + p(8), marker.contentLeft + p(14) + measureTextWidth(dc, font, label), cardR.Top + p(28)}
		drawRadiusBox(dc, badge, p(10), bg, bg)
		draw(dc, label, badge, fg, 0x0825)
		draw(dc, formatRelativeTime(n.Received, time.Now()), rect{badge.Right + p(8), badge.Top, cardR.Right - p(10), badge.Bottom}, clrMuted, 0x8826)
		if marker.visible {
			dot := rect{marker.left, marker.top, marker.left + marker.diameter, marker.top + marker.diameter}
			drawFilledEllipse(dc, dot, clrListUnread)
		}
		textL := marker.contentLeft
		call(gdi, "SelectObject", dc, bodyFont)
		draw(dc, strings.Join(strings.Fields(n.Title), " "), rect{textL, cardR.Top + p(32), cardR.Right - p(10), cardR.Top + p(55)}, clrText, 0x8824)
		call(gdi, "SelectObject", dc, font)
		preview := strings.Join(strings.Fields(n.Body), " ")
		if preview == "" {
			preview = "（无正文内容）"
		}
		draw(dc, preview, rect{textL, cardR.Top + p(57), cardR.Right - p(10), cardR.Bottom - p(7)}, clrMuted, 0x8824)
	}

	if call(gdi, "GetObjectType", dis.HDC) == 10 { // OBJ_MEMDC: already inside WM_PAINT off-screen buffer
		saved := call(gdi, "SaveDC", dis.HDC)
		if saved != 0 {
			call(gdi, "IntersectClipRect", dis.HDC, int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
			call(gdi, "OffsetViewportOrgEx", dis.HDC, int(r.Left), int(r.Top), 0)
			call(gdi, "SetBkMode", dis.HDC, 1)
			drawRow(dis.HDC, w, h)
			call(gdi, "RestoreDC", dis.HDC, saved)
			return
		}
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
	pressed := (dis.ItemState & 1) != 0  // ODS_SELECTED
	disabled := (dis.ItemState & 4) != 0 // ODS_DISABLED
	label := value(dis.HwndItem)
	if dis.CtlID == centerSettingsID {
		label = "⚙"
	}
	if dis.CtlID == centerMarkAllID {
		label = "✓ " + label
	}
	if dis.CtlID == centerCopyID && !t.center.copiedUntil.IsZero() && time.Now().After(t.center.copiedUntil) {
		t.center.copiedUntil = time.Time{}
		label = "复制内容"
	}

	var parentBg, fillTop, fillBot, borderClr, textClr uintptr
	horizontal := false
	font := t.fontOrStock(t.fontBody)
	radius := p(uiRadiusCtrl)

	switch dis.CtlID {
	case centerTabAllID, centerTabUnreadID, centerTabAlertID:
		parentBg = clrInputBg
		radius = p(uiRadiusTab)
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
			fillTop, fillBot, borderClr, textClr = clrInputBg, clrInputBg, clrInputBg, clrMuted
		}
	case centerOpenID:
		parentBg = clrCardBot
		font = t.fontOrStock(t.fontBold)
		horizontal = true
		if disabled {
			fillTop, fillBot, borderClr, textClr = clrDisabledBg, clrDisabledBg, clrDivider, clrDisabledFg
		} else if pressed {
			fillTop, fillBot, borderClr, textClr = rgb(76, 180, 166), rgb(76, 180, 166), rgb(76, 180, 166), rgb(16, 36, 38)
		} else {
			fillTop, fillBot, borderClr, textClr = clrDotUnread, clrDotUnread, clrDotUnread, rgb(16, 36, 38)
		}
	case centerClearID:
		parentBg = clrHeader
		if pressed {
			fillTop, fillBot, borderClr, textClr = clrDangerBg, clrDangerBg, clrDangerBar, clrDanger
		} else {
			fillTop, fillBot, borderClr, textClr = clrHeader, clrHeaderBot, clrBtnBorder, clrMuted
		}
	case centerMarkAllID, centerSettingsID:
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

	drawBufferedItem(dis.HwndItem, dis.HDC, dis.RcItem, func(dc uintptr, w, h int32) {
		r := rect{0, 0, w, h}
		fillFast(dc, r, parentBg)
		if fillTop == fillBot {
			drawRadiusBox(dc, r, radius, fillTop, borderClr)
		} else {
			drawGradientRoundedBox(dc, r, max(0, radius*2), fillTop, fillBot, borderClr, horizontal)
		}
		oldFont := call(gdi, "SelectObject", dc, font)
		draw(dc, label, r, textClr, 0x0825)
		call(gdi, "SelectObject", dc, oldFont)
	})
}

// Native controls retain selection, keyboard navigation and clipboard handling.
// Their wheel scroll is explicit because the legacy light nonclient scrollbar is absent.
var centerWheelRemainder = map[uintptr]int{}

func (t *tray) invalidateCenterScrollTrack(hwnd uintptr, list bool) {
	if t == nil || t.center.hwnd == 0 || hwnd == 0 {
		return
	}
	restore := t.usePanelMetrics(t.center.hwnd)
	defer restore()
	g := t.centerScrollGeometry(hwnd, list)
	call(user32, "InvalidateRect", t.center.hwnd, ptr(&g.track), 0)
}

var centerScrollCallback uintptr

func init() {
	centerScrollCallback = syscall.NewCallback(func(hwnd, msg, w, l, id, data uintptr) (ret uintptr) {
		defer func() {
			if r := recover(); r != nil {
				writeCrashLog("centerScrollCallback", r, debug.Stack())
				ret = call(comctl, "DefSubclassProc", hwnd, msg, w, l)
			}
		}()
		list := data == 1
		if list && msg == 0x0014 { // WM_ERASEBKGND
			return 1
		}
		if list && msg == 0x000F { // WM_PAINT
			paintBuffered(hwnd, func(dc uintptr, w, h int32) {
				fillFast(dc, rect{0, 0, w, h}, clrCard)
				call(comctl, "DefSubclassProc", hwnd, 0x0318, dc, 4) // WM_PRINTCLIENT | PRF_CLIENT
			})
			return 0
		}
		if msg == 0x020A {
			delta := int(int16(w >> 16))
			step, remainder := centerWheelStep(centerWheelRemainder[hwnd], delta)
			centerWheelRemainder[hwnd] = remainder
			if step == 0 {
				return 0
			}
			if list {
				top := int32(send(hwnd, 0x018e, 0, 0))
				count := int32(send(hwnd, 0x018b, 0, 0))
				var client rect
				call(user32, "GetClientRect", hwnd, ptr(&client))
				rowHeight := int32(send(hwnd, 0x01a1, 0, 0))
				page := max(1, client.Bottom/max(1, rowHeight))
				next := centerListTop(count, page, top, int32(step))
				if next != top {
					send(hwnd, 0x0197, int(next), 0)
					if active != nil {
						active.invalidateCenterScrollTrack(hwnd, true)
					}
				}
			} else {
				before := send(hwnd, 0x00ce, 0, 0)
				send(hwnd, 0x00b6, 0, -step)
				if send(hwnd, 0x00ce, 0, 0) != before && active != nil {
					active.invalidateCenterScrollTrack(hwnd, false)
				}
			}
			return 0
		}
		if msg == 0x0082 {
			delete(centerWheelRemainder, hwnd)
			releasePaintBuffer(hwnd)
			call(comctl, "RemoveWindowSubclass", hwnd, centerScrollCallback, id)
		}
		trackScroll := msg == 0x0100 || msg == 0x0202 || msg == 0x0200 && w&1 != 0
		var before uintptr
		if trackScroll {
			if list {
				before = send(hwnd, 0x018e, 0, 0)
			} else {
				before = send(hwnd, 0x00ce, 0, 0)
			}
		}
		ret = call(comctl, "DefSubclassProc", hwnd, msg, w, l)
		if trackScroll {
			var after uintptr
			if list {
				after = send(hwnd, 0x018e, 0, 0)
			} else {
				after = send(hwnd, 0x00ce, 0, 0)
			}
			if after != before && active != nil {
				active.invalidateCenterScrollTrack(hwnd, list)
			}
		}
		return ret
	})
}

func installCenterScrolling(hwnd uintptr, list bool) {
	data := 0
	if list {
		data = 1
	}
	call(comctl, "SetWindowSubclass", hwnd, centerScrollCallback, 1, data)
}

type centerScrollGeometry struct {
	hwnd                           uintptr
	list                           bool
	track                          rect
	count, top, page, offset, size int32
}

func (t *tray) centerScrollGeometry(hwnd uintptr, list bool) centerScrollGeometry {
	g := centerScrollGeometry{hwnd: hwnd, list: list}
	if hwnd == 0 {
		return g
	}
	var r rect
	call(user32, "GetWindowRect", hwnd, ptr(&r))
	call(user32, "MapWindowPoints", 0, t.center.hwnd, ptr(&r), 2)
	g.track = rect{r.Right + t.px(1), r.Top, r.Right + t.px(10), r.Bottom}
	unit := max(t.px(16), t.center.bodyLineHeight)
	g.count, g.top = int32(send(hwnd, 0x00ba, 0, 0)), int32(send(hwnd, 0x00ce, 0, 0))
	if list {
		g.count, g.top = int32(send(hwnd, 0x018b, 0, 0)), int32(send(hwnd, 0x018e, 0, 0))
		unit = int32(send(hwnd, 0x01a1, 0, 0))
	}
	g.page = max(1, (r.Bottom-r.Top)/max(1, unit))
	g.offset, g.size = centerThumb(g.count, g.top, g.page, r.Bottom-r.Top, t.px(20))
	return g
}
func (t *tray) paintCenterScrollIndicators(dc uintptr) {
	for _, g := range []centerScrollGeometry{t.centerScrollGeometry(t.center.body, false), t.centerScrollGeometry(t.center.list, true)} {
		if g.size > 0 {
			top := g.track.Top - t.px(titleHeight)
			drawRoundedBox(dc, rect{g.track.Left + t.px(2), top + g.offset, g.track.Right - t.px(3), top + g.offset + g.size}, t.px(2), rgb(66, 87, 103), rgb(66, 87, 103))
		}
	}
}
func (t *tray) centerScrollMouse(msg uintptr, mouse point) bool {
	c := &t.center
	if msg == 0x0215 {
		c.scrollDrag = 0
		return false
	} // WM_CAPTURECHANGED
	if msg == 0x0202 && c.scrollDrag != 0 {
		c.scrollDrag = 0
		call(user32, "ReleaseCapture")
		return true
	}
	for _, g := range []centerScrollGeometry{t.centerScrollGeometry(c.body, false), t.centerScrollGeometry(c.list, true)} {
		if g.size <= 0 {
			continue
		}
		if msg == 0x0201 && mouse.X >= g.track.Left && mouse.X < g.track.Right && mouse.Y >= g.track.Top && mouse.Y < g.track.Bottom {
			c.scrollDrag = g.hwnd
			c.scrollGrab = g.size / 2
			if mouse.Y >= g.track.Top+g.offset && mouse.Y < g.track.Top+g.offset+g.size {
				c.scrollGrab = mouse.Y - g.track.Top - g.offset
			}
			call(user32, "SetCapture", c.hwnd)
		} else if msg != 0x0200 || c.scrollDrag != g.hwnd {
			continue
		}
		next := centerThumbPosition(g.count, g.page, g.track.Bottom-g.track.Top, g.size, mouse.Y-g.track.Top-c.scrollGrab)
		if next == g.top {
			return true
		}
		if g.list {
			send(g.hwnd, 0x0197, int(next), 0)
		} else {
			send(g.hwnd, 0x00b6, 0, int(next-g.top))
		}
		call(user32, "InvalidateRect", c.hwnd, ptr(&g.track), 0)
		call(user32, "UpdateWindow", c.hwnd)
		return true
	}
	return false
}
func (t *tray) fitCenterBody(m *panelMetrics, maxHeight int32) int32 {
	var sz struct{ X, Y int32 }
	dc := call(user32, "GetDC", t.center.body)
	if dc != 0 {
		old := call(gdi, "SelectObject", dc, m.fonts[0])
		value := utf16("国Ag")
		call(gdi, "GetTextExtentPoint32W", dc, ptr(value), 3, uintptr(unsafe.Pointer(&sz)))
		call(gdi, "SelectObject", dc, old)
		call(user32, "ReleaseDC", t.center.body, dc)
	}
	lineHeight := max(m.px(16), sz.Y)
	t.center.bodyLineHeight = lineHeight
	lines := int32(send(t.center.body, 0x00ba, 0, 0))
	return centerBodyHeight(lines, lineHeight, maxHeight, m.px(6))
}
