//go:build windows

package main

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

type bmpInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

func saveDIBAsBMP(path string, w, h int, pixels []byte) error {
	rowBytes := w * 4
	imgSize := rowBytes * h
	hdr := make([]byte, 54)
	hdr[0], hdr[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(hdr[2:6], uint32(54+imgSize))
	binary.LittleEndian.PutUint32(hdr[10:14], 54)
	binary.LittleEndian.PutUint32(hdr[14:18], 40)
	binary.LittleEndian.PutUint32(hdr[18:22], uint32(w))
	binary.LittleEndian.PutUint32(hdr[22:26], uint32(int32(-h))) // top-down
	binary.LittleEndian.PutUint16(hdr[26:28], 1)
	binary.LittleEndian.PutUint16(hdr[28:30], 32)
	binary.LittleEndian.PutUint32(hdr[34:38], uint32(imgSize))
	out := make([]byte, 0, 54+imgSize)
	out = append(out, hdr...)
	out = append(out, pixels...)
	return os.WriteFile(path, out, 0600)
}

func absDiffByte(a, b byte) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestDirect2DRenderingAndMetrics(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !startDirect2D() {
		t.Fatal("startDirect2D failed")
	}
	defer stopDirect2D()

	const w, h = 560, 180
	dc := call(gdi, "CreateCompatibleDC", 0)
	if dc == 0 {
		t.Fatal("CreateCompatibleDC failed")
	}
	defer call(gdi, "DeleteDC", dc)

	bi := bmpInfoHeader{
		Size:     uint32(unsafe.Sizeof(bmpInfoHeader{})),
		Width:    w,
		Height:   -h,
		Planes:   1,
		BitCount: 32,
	}
	var bits uintptr
	bmp := call(gdi, "CreateDIBSection", dc, ptr(&bi), 0, ptr(&bits), 0, 0)
	if bmp == 0 || bits == 0 {
		t.Fatal("CreateDIBSection failed")
	}
	defer call(gdi, "DeleteObject", bmp)
	oldBmp := call(gdi, "SelectObject", dc, bmp)
	defer call(gdi, "SelectObject", dc, oldBmp)

	fonts := makeUIFontSet(144)
	defer func() {
		for _, f := range fonts {
			deleteUIFont(f)
		}
	}()
	oldFont := call(gdi, "SelectObject", dc, fonts[0])
	defer call(gdi, "SelectObject", dc, oldFont)

	box := rect{20, 20, 220, 68}
	withD2DFrame(dc, rect{0, 0, w, h}, func() {
		fillFast(dc, rect{0, 0, w, h}, clrBg)
		d2dFillRoundedBox(dc, box, 8, clrCard, clrDotUnread)
		d2dFillEllipse(dc, rect{240, 32, 256, 48}, clrListUnread)
		d2dDrawIconGlyph(dc, "\uEA8F", rect{270, 28, 294, 52}, 18, clrText)
		draw(dc, "🔗 评审报告 · ✅ 通过 ⚠️ 警告", rect{20, 96, w - 20, 144}, clrText, 0x20|0x04|0x800|0x8000)
	})

	pixels := unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	pixelAt := func(x, y int) (r, g, b byte) {
		off := (y*w + x) * 4
		return pixels[off+2], pixels[off+1], pixels[off]
	}

	// Verify pixel-exact 1px border (no 2px bleed) on box left edge mid-height.
	br, bg, bb := pixelAt(20, 44)
	wantBR, wantBG, wantBB := byte(clrDotUnread&0xFF), byte((clrDotUnread>>8)&0xFF), byte((clrDotUnread>>16)&0xFF)
	if absDiffByte(br, wantBR) > 2 || absDiffByte(bg, wantBG) > 2 || absDiffByte(bb, wantBB) > 2 {
		t.Fatalf("border pixel (20,44) = (%d,%d,%d), want (%d,%d,%d)", br, bg, bb, wantBR, wantBG, wantBB)
	}
	ir, ig, ib := pixelAt(21, 44)
	wantIR, wantIG, wantIB := byte(clrCard&0xFF), byte((clrCard>>8)&0xFF), byte((clrCard>>16)&0xFF)
	if absDiffByte(ir, wantIR) > 2 || absDiffByte(ig, wantIG) > 2 || absDiffByte(ib, wantIB) > 2 {
		t.Fatalf("inner pixel (21,44) = (%d,%d,%d), want pure fill (%d,%d,%d)", ir, ig, ib, wantIR, wantIG, wantIB)
	}

	// Verify colored emoji pixels exist in text row.
	bgR, bgG, bgB := byte(clrBg&0xFF), byte((clrBg>>8)&0xFF), byte((clrBg>>16)&0xFF)
	colored := 0
	for y := 96; y < 144; y++ {
		for x := 20; x < w-20; x++ {
			r, g, b := pixelAt(x, y)
			if absDiffByte(r, bgR) > 12 || absDiffByte(g, bgG) > 12 || absDiffByte(b, bgB) > 12 {
				if absDiffByte(r, g) > 35 || absDiffByte(g, b) > 35 || absDiffByte(r, b) > 35 {
					colored++
				}
			}
		}
	}
	if colored == 0 {
		t.Fatal("expected colored emoji pixels rendered via DirectWrite")
	}

	mw := measureTextWidth(dc, fonts[0], "🔗 评审报告 · ✅ 通过")
	if mw <= 0 {
		t.Fatalf("measureTextWidth returned %d", mw)
	}
	t.Logf("iconFont=%q coloredEmojiPx=%d measuredW=%d cachedFormats=%d", d2dIconFont, colored, mw, len(d2dFormats))
}

func captureWindowBMP(hwnd uintptr, path string) error {
	var r rect
	call(user32, "GetWindowRect", hwnd, ptr(&r))
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if w <= 0 || h <= 0 {
		return os.ErrInvalid
	}
	screenDC := call(user32, "GetDC", 0)
	defer call(user32, "ReleaseDC", 0, screenDC)
	memDC := call(gdi, "CreateCompatibleDC", screenDC)
	defer call(gdi, "DeleteDC", memDC)
	bi := bmpInfoHeader{
		Size:     uint32(unsafe.Sizeof(bmpInfoHeader{})),
		Width:    int32(w),
		Height:   int32(-h),
		Planes:   1,
		BitCount: 32,
	}
	var bits uintptr
	bmp := call(gdi, "CreateDIBSection", memDC, ptr(&bi), 0, ptr(&bits), 0, 0)
	defer call(gdi, "DeleteObject", bmp)
	old := call(gdi, "SelectObject", memDC, bmp)
	defer call(gdi, "SelectObject", memDC, old)
	call(user32, "PrintWindow", hwnd, memDC, 3) // PW_RENDERFULLCONTENT
	pixels := unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	return saveDIBAsBMP(path, w, h, pixels)
}

func TestCaptureDirect2DScreenshots(t *testing.T) {
	outDir := os.Getenv("DESKPING_CAPTURE_DIR")
	if outDir == "" {
		t.Skip("set DESKPING_CAPTURE_DIR to capture live 144 DPI Direct2D screenshots")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initVisualStyles()
	if !startDirect2D() {
		t.Fatal("startDirect2D failed")
	}
	defer stopDirect2D()

	inst := call(kernel, "GetModuleHandleW", 0)
	proc := syscall.NewCallback(windowProc)
	for _, spec := range []struct {
		name  string
		style uint32
	}{
		{"DeskPingPanel", 0},
		{"DeskPingNativeCard", 0},
		{"DeskPingTrayMenu", 0x00020000},
	} {
		if err := registerStyled(spec.name, spec.style, inst, proc, 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		defer call(user32, "UnregisterClassW", ptr(utf16(spec.name)), inst)
	}
	dpi := int32(144)
	if n := call(user32, "GetDpiForSystem"); n >= 96 && n <= 480 {
		dpi = int32(n)
	}
	bigIcon, smallIcon := loadAppIcons(inst, dpi)
	fonts := makeUIFontSet(dpi)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{
		ctx:                   ctx,
		dpi:                   dpi,
		cfg:                   config{Host: "192.168.2.10", Port: 3303, Duration: 60, Sound: true},
		pref:                  settings{Duration: 60, Sound: true, SystemNotify: true, HistoryDays: 365},
		status:                "已连接 192.168.2.10:3303",
		source:                "个人设置",
		bigIcon:               bigIcon,
		smallIcon:             smallIcon,
		fontBody:              fonts[0],
		fontBold:              fonts[1],
		fontTitle:             fonts[2],
		fontSmall:             fonts[3],
		bgBrush:               call(gdi, "CreateSolidBrush", clrBg),
		cardBrush:             call(gdi, "CreateSolidBrush", clrCard),
		headerBrush:           call(gdi, "CreateSolidBrush", clrHeader),
		inputBrush:            call(gdi, "CreateSolidBrush", clrInputBg),
		shown:                 map[string]bool{},
		saveSig:               make(chan struct{}, 1),
		ignoreUserNotifyState: true,
	}
	active = ui
	defer func() {
		active = nil
		for _, f := range fonts {
			deleteUIFont(f)
		}
		for _, b := range []uintptr{ui.bgBrush, ui.cardBrush, ui.headerBrush, ui.inputBrush} {
			if b != 0 {
				call(gdi, "DeleteObject", b)
			}
		}
	}()

	now := time.Now()
	samples := []notice{
		{ID: "n1", App: "codereview-hub", Level: "error", Priority: "high", Title: "🔴 payment-svc r412 发现阻塞缺陷", Body: "🔗 发现 2 个缺陷（严重 1、高危 1）：扣款事务异常路径未回滚，建议立即排查。", URL: "http://192.168.2.10:3000/tasks/412", Received: now.Add(-2 * time.Minute)},
		{ID: "n2", App: "codereview-hub", Level: "warning", Title: "⚠️ auth-gateway r887 发现中危问题", Body: "🔗 发现 1 个缺陷（中危 1）：登录令牌刷新接口缺少速率限制。", URL: "http://192.168.2.10:3000/tasks/887", Received: now.Add(-15 * time.Minute)},
		{ID: "n3", App: "codereview-hub", Level: "success", Title: "✅ web-console r531 评审通过", Body: "评审 4 个文件，未发现缺陷，已生成只读报告。", URL: "http://192.168.2.10:3000/tasks/531", Received: now.Add(-1 * time.Hour)},
		{ID: "n4", App: "codereview-hub", Level: "info", Title: "🔗 账号注册申请：张明", Body: "研发部同事申请开通 CodeReview Hub 账号，请管理员审批。", Received: now.Add(-3 * time.Hour)},
	}
	for i := len(samples) - 1; i >= 0; i-- {
		ui.history.add(samples[i])
	}
	ui.history[1].Read = true

	// 1. Card (use a distinct ID so enqueue does not dedupe against history)
	cardNotice := samples[1]
	cardNotice.ID = "popup-card-preview"
	ui.enqueue(cardNotice)
	if len(ui.cards) > 0 {
		if err := captureWindowBMP(ui.cards[0].wnd, filepath.Join(outDir, "card.bmp")); err != nil {
			t.Fatalf("capture card: %v", err)
		}
		for len(ui.cards) > 0 {
			ui.closeCard(ui.cards[0])
		}
	}
	// 2. Notification Center
	if ui.showCenter() {
		if err := captureWindowBMP(ui.center.hwnd, filepath.Join(outDir, "center.bmp")); err != nil {
			t.Fatalf("capture center: %v", err)
		}
		call(user32, "DestroyWindow", ui.center.hwnd)
	}
	// 3. Settings
	ui.showSettings()
	if ui.options.hwnd != 0 {
		if err := captureWindowBMP(ui.options.hwnd, filepath.Join(outDir, "settings.bmp")); err != nil {
			t.Fatalf("capture settings: %v", err)
		}
		call(user32, "DestroyWindow", ui.options.hwnd)
	}
	// 4. Tray menu
	ui.menu(false)
	if ui.menuWnd != 0 {
		if err := captureWindowBMP(ui.menuWnd, filepath.Join(outDir, "menu.bmp")); err != nil {
			t.Fatalf("capture menu: %v", err)
		}
		call(user32, "DestroyWindow", ui.menuWnd)
	}
}
