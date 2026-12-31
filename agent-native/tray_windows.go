package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel   = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell    = windows.NewLazySystemDLL("shell32.dll")
	gdi      = windows.NewLazySystemDLL("gdi32.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	active   *tray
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
	generation int
	probe      *probeOutcome
	status     *string
	notice     *notice
	policy     *clientPolicy
	historyErr *bool
	mirrorErr  *string
	restart    bool
}
type card struct {
	n         notice
	wnd       uintptr
	elapsed   time.Duration
	duration  time.Duration
	sample    time.Time
	ownBorder bool
}

type tray struct {
	root                   uintptr
	events                 chan uiEvent
	cards                  []*card
	queue                  []notice
	history                inbox
	historyPath            string
	historyError           bool
	historyLoadBlocked     bool
	prefsPath              string
	cfg                    config
	configErr              error
	ctx                    context.Context
	disconnect             context.CancelFunc
	generation             int
	pendingPolicy          *clientPolicy
	source                 string
	connectedAt            time.Time
	center                 centerWindow
	options                settingsWindow
	menuWnd                uintptr
	menuState              trayMenuState
	shown                  map[string]bool
	order                  []string
	status                 string
	pref                   settings
	cancel                 context.CancelFunc
	noAutostart            bool
	exe                    string
	icon                   notifyIcon
	dpi                    int32
	bgBrush                uintptr
	cardBrush              uintptr
	headerBrush            uintptr
	inputBrush             uintptr
	bigIcon                uintptr
	smallIcon              uintptr
	fontBody               uintptr
	fontBold               uintptr
	fontTitle              uintptr
	fontSmall              uintptr
	mirrorReady            bool
	mirrorFailure          string
	mirrorDesired          map[string]string
	pendingMirror          map[string]*notice
	pendingMirrorKeep      map[string]struct{}
	mirrorChanges          map[string]*notice
	ignoreUserNotifyState  bool
	mirrorReconcilePending bool
	mirrorCookie           uint32
	mirrorClearPending     bool
	taskbarRestart         uintptr
	cardTimerOn            bool
	cardMonitor            uintptr
	cardDPI                int32
	cardFonts              [4]uintptr
	saveFileMu             sync.Mutex
	saveMu                 sync.Mutex
	pendingSave            *inbox
	saveSig                chan struct{}
	saveDone               chan struct{}
}

const (
	timerCardID        = 1
	timerPruneID       = 2
	timerPolicyRetryID = 3
	timerRenderRetryID = 4
)

type procCacheKey struct {
	dll  *windows.LazyDLL
	name string
}

var (
	procCache   sync.Map
	escapeSink  unsafe.Pointer
	neverEscape atomic.Bool
)

func cachedProc(dll *windows.LazyDLL, name string) *windows.LazyProc {
	key := procCacheKey{dll: dll, name: name}
	if v, ok := procCache.Load(key); ok {
		return v.(*windows.LazyProc)
	}
	p := dll.NewProc(name)
	actual, _ := procCache.LoadOrStore(key, p)
	return actual.(*windows.LazyProc)
}

// pinPointer forces p to escape to the non-moving Go heap so converting it to uintptr
// cannot produce a dangling stack address if the goroutine stack grows during a Win32 call.
func pinPointer(p unsafe.Pointer) uintptr {
	if neverEscape.Load() {
		escapeSink = p
	}
	return uintptr(p)
}

// Wrapper functions use only in-box Win32 DLLs.
func call(dll *windows.LazyDLL, proc string, args ...any) uintptr {
	p := cachedProc(dll, proc)
	if p.Find() != nil {
		return 0
	}
	var stackWords [12]uintptr
	words := stackWords[:0]
	if len(args) > len(stackWords) {
		words = make([]uintptr, 0, len(args))
	}
	for _, arg := range args {
		switch v := arg.(type) {
		case uintptr:
			words = append(words, v)
		case int:
			words = append(words, uintptr(v))
		case int32:
			words = append(words, uintptr(v))
		case uint32:
			words = append(words, uintptr(v))
		case unsafe.Pointer:
			words = append(words, pinPointer(v))
		default:
			panic(fmt.Sprintf("unsupported Win32 parameter %T for %s", arg, proc))
		}
	}
	result, _, _ := p.Call(words...)
	runtime.KeepAlive(args)
	return result
}
func ptr[T any](p *T) unsafe.Pointer { return unsafe.Pointer(p) }
func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func registerStyled(winClass string, style uint32, inst, proc, bigIcon, smallIcon, bgColor uintptr) error {
	// A registered class owns its brush. Control brushes stay with the tray.
	var bgBrush uintptr
	if bgColor != 0 {
		bgBrush = call(gdi, "CreateSolidBrush", bgColor)
	}
	c := wndClass{
		Size: uint32(unsafe.Sizeof(wndClass{})), Style: style, Proc: proc, Inst: inst, Icon: bigIcon, IconSmall: smallIcon,
		Background: bgBrush, Cursor: call(user32, "LoadCursorW", 0, 32512), ClassName: utf16(winClass),
	}
	if call(user32, "RegisterClassExW", ptr(&c)) == 0 {
		if bgBrush != 0 {
			call(gdi, "DeleteObject", bgBrush)
		}
		return errors.New("cannot register desktop window class")
	}
	runtime.KeepAlive(c)
	return nil
}

func register(winClass string, inst, proc, bigIcon, smallIcon, bgColor uintptr) error {
	return registerStyled(winClass, 0, inst, proc, bigIcon, smallIcon, bgColor)
}

func acquireSingleInstanceMutex(waitForUpgrade bool) uintptr {
	deadline := time.Now()
	if waitForUpgrade {
		deadline = deadline.Add(15 * time.Second)
	}
	name := utf16("DeskPingAgentSingleInstance")
	for {
		handle, err := windows.CreateMutex(nil, true, name)
		if handle == 0 {
			return 0
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return uintptr(handle)
		}
		_ = windows.CloseHandle(handle)
		if !waitForUpgrade || !time.Now().Before(deadline) {
			return 0
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func main() {
	// Only launched by the interactive user. Network I/O never runs on this Win32 thread.
	runtime.LockOSThread()
	defer recoverAndLog("main")
	flagNoAutostart := flag.Bool("no-autostart", false, "don't modify user startup; for testing")
	flagEmbedding := flag.Bool("Embedding", false, "Windows notification activation")
	flagUpgraded := flag.Bool("upgraded", false, "wait for previous instance to exit after upgrade")
	flagUpgradeHelper := flag.Bool("upgrade-helper", false, "complete a staged signed upgrade")
	flagLicenses := flag.Bool("licenses", false, "show embedded third-party notices without starting the client")
	flag.Parse()
	if *flagLicenses {
		showLicenses(0)
		return
	}

	exe, err := os.Executable()
	if err != nil {
		return
	}

	if *flagUpgradeHelper {
		runUpgradeHelper(exe, *flagNoAutostart)
		return
	}
	if isUpgradeHelperPath(exe) {
		call(user32, "MessageBoxW", 0, ptr(utf16("这是升级临时助手，请运行 DeskPing 正式客户端。")), ptr(utf16("DeskPing")), 0x40)
		return
	}
	mutex := acquireSingleInstanceMutex(*flagUpgraded || *flagEmbedding)
	if mutex == 0 {
		return
	}
	defer call(kernel, "CloseHandle", mutex)
	removeStaleNewFile(exe)
	root, rootErr := os.UserCacheDir()
	if rootErr != nil {
		call(user32, "MessageBoxW", 0, ptr(utf16("无法访问当前用户的本地应用目录")), ptr(utf16("DeskPing")), 0x10)
		return
	}
	dir := filepath.Join(root, "DeskPing")
	defaults, initialErr := loadConfigFile("")
	scope := sha256.Sum256([]byte(defaults.TrustCode))
	cfgPath := filepath.Join(dir, fmt.Sprintf("settings-%x.json", scope[:12]))
	cfg, configErr := loadConfigFile(cfgPath)
	if initialErr != nil {
		configErr = initialErr
	}
	source := "EXE 初始配置"
	if configErr != nil {
		writeCrashLog("load config fallback", configErr, nil)
		if cfg.valid() {
			source = "EXE 初始配置（本地设置回退）"
		}
	} else if _, err := os.Stat(cfgPath); err == nil {
		if cfg.PolicyDefault {
			source = "服务器默认设置"
		} else {
			source = "个人设置"
		}
	}
	historyPath := filepath.Join(dir, "notifications.dat")
	history, historyErr := loadHistory(historyPath)
	prunedStartup := false
	if historyErr == nil && configErr == nil {
		prunedStartup = history.prune(cfg.historyRetentionDays(), time.Now())
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ui := &tray{
		cfg: cfg, configErr: configErr, prefsPath: cfgPath, source: source, ctx: ctx,
		history: history, historyPath: historyPath, historyError: historyErr != nil, historyLoadBlocked: historyErr != nil,
		events: make(chan uiEvent, 512), shown: make(map[string]bool), status: "正在启动",
		noAutostart: *flagNoAutostart, exe: exe, cancel: cancel,
		pref: settings{Duration: cfg.Duration, Sound: cfg.Sound, SystemNotify: cfg.systemNotifyEnabled(), HistoryDays: cfg.historyRetentionDays()}, dpi: 96,
	}
	active = ui
	defer ui.cleanupGDI()
	if err := ui.setup(); err != nil {
		log.Print(err)
		call(user32, "MessageBoxW", 0, ptr(utf16("DeskPing 无法初始化 Windows 托盘。")), ptr(utf16("DeskPing")), 0x10)
		return
	}
	if *flagUpgraded {
		removeStaleUpgradeFiles(exe, 5*time.Second)
	} else {
		removeStaleUpgradeFiles(exe, 0)
	}
	// The STA is initialized before handing the class factory to COM.
	if err := mirrorInit("RoInitialize.STA", 0); err == nil {
		defer call(combase, "RoUninitialize")
		if cookie, err := registerMirrorActivator(exe); err == nil {
			ui.mirrorReady = true
			ui.mirrorCookie = cookie
			defer ui.revokeMirror()
		} else {
			ui.mirrorFailure = err.Error()
		}
	} else {
		ui.mirrorFailure = err.Error()
	}
	mirrorLogFailure(ui.mirrorFailure)
	startDirect2D()
	defer stopDirect2D()
	ui.startHistorySaver()
	ui.initMirrorState()
	if prunedStartup {
		ui.scheduleHistorySave()
	}
	defer ui.flushHistory()

	ui.connect()
	if initAutostartOnLaunch(*flagNoAutostart, *flagEmbedding) && initialErr == nil && cfg.valid() {
		ui.firstAutostart()
	}
	isPanelMsg := func(panel, target uintptr) bool {
		return panel != 0 && (target == panel || call(user32, "IsChild", panel, target) != 0)
	}
	var m message
	for {
		result := int32(call(user32, "GetMessageW", ptr(&m), 0, 0, 0))
		if result <= 0 {
			break
		}
		if isPanelMsg(ui.options.hwnd, m.HWND) && m.Msg == 0x0100 && m.W == 9 {
			ui.tabSettings(call(user32, "GetKeyState", 16)&0x8000 != 0)
			continue
		}
		if (isPanelMsg(ui.options.hwnd, m.HWND) && call(user32, "IsDialogMessageW", ui.options.hwnd, ptr(&m)) != 0) ||
			(isPanelMsg(ui.center.hwnd, m.HWND) && call(user32, "IsDialogMessageW", ui.center.hwnd, ptr(&m)) != 0) {
			continue
		}
		call(user32, "TranslateMessage", ptr(&m))
		call(user32, "DispatchMessageW", ptr(&m))
	}
}

func windowsUsername() string {
	var username [257]uint16
	length := uint32(len(username))
	if call(advapi32, "GetUserNameW", ptr(&username[0]), ptr(&length)) == 0 {
		return ""
	}
	return syscall.UTF16ToString(username[:])
}

func (t *tray) setup() error {
	// Per-monitor DPI awareness is declared in the client manifest.
	initVisualStyles()
	dc := call(user32, "GetDC", 0)
	if dc != 0 {
		if dpi := int32(call(gdi, "GetDeviceCaps", dc, 88)); dpi >= 96 && dpi <= 480 {
			t.dpi = dpi
		}
		call(user32, "ReleaseDC", 0, dc)
	}
	inst := call(kernel, "GetModuleHandleW", 0)
	t.bigIcon, t.smallIcon = loadAppIcons(inst, t.dpi)
	fonts := makeUIFontSet(t.dpi)
	t.fontBody, t.fontBold, t.fontTitle, t.fontSmall = fonts[0], fonts[1], fonts[2], fonts[3]
	t.bgBrush = call(gdi, "CreateSolidBrush", clrBg)
	t.cardBrush = call(gdi, "CreateSolidBrush", clrCard)
	t.headerBrush = call(gdi, "CreateSolidBrush", clrHeader)
	t.inputBrush = call(gdi, "CreateSolidBrush", clrInputBg)

	proc := syscall.NewCallback(windowProc)
	class := "DeskPingNativeTray"
	if err := register(class, inst, proc, t.bigIcon, t.smallIcon, 0); err != nil {
		return err
	}
	if err := register("DeskPingNativeCard", inst, proc, t.bigIcon, t.smallIcon, clrCard); err != nil {
		return err
	}
	if err := register("DeskPingPanel", inst, proc, t.bigIcon, t.smallIcon, clrBg); err != nil {
		return err
	}
	if err := registerStyled("DeskPingTrayMenu", 0x00020000, inst, proc, 0, 0, clrCard); err != nil {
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
	t.icon = notifyIcon{Size: uint32(unsafe.Sizeof(notifyIcon{})), Window: root, ID: 1, Flags: 7, Callback: wmTray, Icon: t.smallIcon}
	t.tipText(t.status)
	if call(shell, "Shell_NotifyIconW", 0, ptr(&t.icon)) == 0 {
		return errors.New("cannot register tray icon")
	}
	ver := t.icon
	ver.Version = 4
	call(shell, "Shell_NotifyIconW", 4, ptr(&ver))
	call(user32, "SetTimer", root, timerPruneID, 3600_000, 0)
	return nil
}

func (t *tray) closeNoticeCard(id string) {
	for _, c := range t.cards {
		if c.n.ID == id {
			t.closeCard(c)
			return
		}
	}
}
func (t *tray) initMirrorState() {
	t.mirrorDesired = make(map[string]string)
	for _, item := range t.history {
		if validMirrorTag(item.ShellTag) {
			t.mirrorDesired[item.ShellTag] = item.Notice.ID
		}
	}
	t.saveMu.Lock()
	t.mirrorReconcilePending = !t.historyLoadBlocked
	t.saveMu.Unlock()
	t.scheduleHistorySave()
}
func (t *tray) offerMirror(id string) {
	if !t.mirrorReady || !t.pref.SystemNotify || t.historyLoadBlocked {
		return
	}
	i := t.history.index(id)
	if i < 0 {
		return
	}
	tag := newMirrorTag(t.history)
	if tag == "" {
		return
	}
	t.history[i].ShellTag = tag
	t.mirrorDesired[tag] = id
	if t.mirrorChanges == nil {
		t.mirrorChanges = make(map[string]*notice)
	}
	n := t.history[i].Notice
	t.mirrorChanges[tag] = &n
}
func (t *tray) sweepMirrors() {
	if !t.mirrorReady {
		return
	}
	for _, tag := range staleMirrorTags(t.history, t.mirrorDesired, t.pref.SystemNotify) {
		if t.mirrorChanges == nil {
			t.mirrorChanges = make(map[string]*notice)
		}
		t.mirrorChanges[tag] = nil
		delete(t.mirrorDesired, tag)
	}
}
func (t *tray) startHistorySaver() {
	if t.historyPath == "" {
		return
	}
	t.saveSig = make(chan struct{}, 1)
	t.saveDone = make(chan struct{})
	sig := t.saveSig
	go func() {
		defer recoverAndLog("historySaver")
		defer close(t.saveDone)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		canMirror := false
		if t.mirrorReady {
			err := mirrorInit("RoInitialize.MTA", 1)
			canMirror = err == nil
			if err != nil {
				failure := err.Error()
				t.post(t.ctx, uiEvent{mirrorErr: &failure})
			}
		}
		if canMirror {
			defer call(combase, "RoUninitialize")
		}
		var cleanup mirrorCleanup
		var mirrorState mirrorReconcileState
		var retry <-chan time.Time
		var historyRetry <-chan time.Time
		var historyFailed bool
		var feedback mirrorStatus
		for {
			select {
			case _, ok := <-sig:
				if !ok {
					return
				}
			case <-retry:
				retry = nil
			case <-historyRetry:
				historyRetry = nil
			}
			t.saveFileMu.Lock()
			t.saveMu.Lock()
			snap := t.pendingSave
			t.pendingSave = nil
			operations := t.pendingMirror
			t.pendingMirror = nil
			keep := t.pendingMirrorKeep
			t.pendingMirrorKeep = nil
			clear := t.mirrorClearPending
			t.mirrorClearPending = false
			reconcile := t.mirrorReconcilePending
			t.mirrorReconcilePending = false
			t.saveMu.Unlock()
			var err error
			var retained inbox
			if snap != nil {
				retained, err = snap.saveRetained(t.historyPath)
				mirrorState.saved(retained, keep, err)
			}
			if err != nil {
				t.requeueHistorySave(snap, keep, operations, reconcile)
				if historyRetry == nil {
					historyRetry = time.After(5 * time.Second)
				}
			}
			t.saveFileMu.Unlock()
			if canMirror {
				var mirrorErr error
				showAttempted := false
				clearedPending := false
				if clear {
					if snap == nil || err != nil {
						mirrorState.saved(nil, nil, nil)
					}
					mirrorErr = mirrorClear()
					if mirrorErr == nil {
						clearedPending = cleanup.err != nil
						cleanup = mirrorCleanup{}
						retry = nil
					} else {
						cleanup.requireReconcile(time.Now(), mirrorErr)
					}
				}
				if err == nil && (reconcile || snap != nil && len(retained) < len(*snap)) {
					if e := mirrorState.run(mirrorReconcile); e != nil {
						cleanup.requireReconcile(time.Now(), e)
						mirrorErr = e
					}
				}
				for tag, n := range operations {
					if n == nil {
						cleanup.remove(time.Now(), tag, mirrorRemove)
					}
				}
				retried := cleanup.run(time.Now(), mirrorRemove, func() error {
					return mirrorState.run(mirrorReconcile)
				})
				// Post oldest first so Windows FIFO reflects arrival order.
				for i := len(retained) - 1; i >= 0; i-- {
					tag := retained[i].ShellTag
					n := operations[tag]
					if n == nil || retained[i].Read {
						continue
					}
					if err != nil {
						continue
					}
					t.saveMu.Lock()
					later, changed := t.pendingMirror[tag]
					skip := t.mirrorClearPending || changed && later == nil
					t.saveMu.Unlock()
					if skip {
						continue
					}
					showAttempted = true
					if e := mirrorShow(*n, tag); e != nil {
						mirrorErr = e
					}
					t.saveMu.Lock()
					later, changed = t.pendingMirror[tag]
					skip = t.mirrorClearPending || changed && later == nil
					t.saveMu.Unlock()
					if skip {
						cleanup.remove(time.Now(), tag, mirrorRemove)
					}
				}
				if !cleanup.next.IsZero() && retry == nil {
					retry = time.After(time.Until(cleanup.next))
				}
				if s, notify := feedback.update(showAttempted, mirrorErr, cleanup.err, retried || clearedPending); notify {
					select {
					case t.events <- uiEvent{mirrorErr: &s}:
						call(user32, "PostMessageW", t.root, wmUser, 0, 0)
					default:
					}
				}
			}
			if err != nil && !historyFailed {
				historyFailed = true
				failed := true
				t.post(t.ctx, uiEvent{historyErr: &failed})
			} else if historyFailed && err == nil && (snap != nil || clear) {
				historyFailed = false
				historyRetry = nil
				failed := false
				t.post(t.ctx, uiEvent{historyErr: &failed})
			}
		}
	}()
}

// Retry a failed snapshot and its matching mirror keep-set as one transaction.
func (t *tray) requeueHistorySave(snap *inbox, keep map[string]struct{}, operations map[string]*notice, reconcile bool) {
	t.saveMu.Lock()
	defer t.saveMu.Unlock()
	if t.mirrorClearPending {
		return
	}
	if t.pendingSave == nil {
		t.pendingSave = snap
		t.pendingMirrorKeep = keep
	}
	t.pendingMirror = mergeFailedMirrorOps(t.pendingMirror, operations)
	t.mirrorReconcilePending = t.mirrorReconcilePending || reconcile
}

func (t *tray) scheduleHistorySave() {
	t.sweepMirrors()
	t.saveMu.Lock()
	if len(t.mirrorChanges) > 0 {
		if t.pendingMirror == nil {
			t.pendingMirror = make(map[string]*notice)
		}
		for tag, n := range t.mirrorChanges {
			t.pendingMirror[tag] = n
		}
		t.mirrorChanges = nil
	}
	// Publish the snapshot in the same critical section as its new mirror operations.
	if !t.historyLoadBlocked {
		snap := append(inbox(nil), t.history...)
		t.pendingSave = &snap
		t.pendingMirrorKeep = make(map[string]struct{}, len(t.mirrorDesired))
		for tag := range t.mirrorDesired {
			t.pendingMirrorKeep[tag] = struct{}{}
		}
	} else {
		t.pendingSave = nil
		t.pendingMirrorKeep = nil
	}
	t.saveMu.Unlock()
	if t.historyLoadBlocked {
		if t.saveSig != nil {
			select {
			case t.saveSig <- struct{}{}:
			default:
			}
		}
		return
	}
	if t.saveSig == nil {
		t.historyError = t.history.save(t.historyPath) != nil
		return
	}
	select {
	case t.saveSig <- struct{}{}:
	default:
	}
}

func (t *tray) flushHistory() {
	if t.saveSig == nil {
		return
	}
	sig := t.saveSig
	t.saveSig = nil
	close(sig)
	<-t.saveDone
}

func (t *tray) clearHistoryFile() error {
	t.saveFileMu.Lock()
	defer t.saveFileMu.Unlock()
	if err := os.Remove(t.historyPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	t.saveMu.Lock()
	t.pendingSave = nil
	t.pendingMirrorKeep = nil
	t.pendingMirror = nil
	t.mirrorChanges = nil
	t.mirrorClearPending = true
	t.mirrorDesired = make(map[string]string)
	t.historyLoadBlocked = false
	t.saveMu.Unlock()
	if t.saveSig != nil {
		select {
		case t.saveSig <- struct{}{}:
		default:
		}
	}
	return nil
}

func (t *tray) pruneHistory() {
	if t.configErr != nil || t.historyLoadBlocked {
		return
	}
	if !t.history.prune(t.pref.HistoryDays, time.Now()) {
		return
	}
	t.scheduleHistorySave()
	t.renderHistory()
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

func (t *tray) invalidateRenderWindows() {
	refresh := func(hwnd uintptr) {
		if hwnd != 0 {
			call(user32, "RedrawWindow", hwnd, 0, 0, 0x81) // RDW_INVALIDATE | RDW_ALLCHILDREN
		}
	}
	refresh(t.center.hwnd)
	refresh(t.options.hwnd)
	refresh(t.menuWnd)
	for _, c := range t.cards {
		refresh(c.wnd)
	}
}

func (t *tray) cleanupGDI() {
	for _, f := range []*uintptr{&t.fontBody, &t.fontBold, &t.fontTitle, &t.fontSmall} {
		if *f != 0 {
			deleteUIFont(*f)
			*f = 0
		}
	}
	for i := range t.cardFonts {
		if t.cardFonts[i] != 0 {
			deleteUIFont(t.cardFonts[i])
			t.cardFonts[i] = 0
		}
	}
	for _, b := range []*uintptr{&t.bgBrush, &t.cardBrush, &t.headerBrush, &t.inputBrush} {
		if *b != 0 {
			call(gdi, "DeleteObject", *b)
			*b = 0
		}
	}
}

func (t *tray) setStatus(s string) {
	t.status = s
	if t.center.hwnd != 0 {
		call(user32, "InvalidateRect", t.center.hwnd, 0, 0)
	}
	t.tipText(s)
	call(shell, "Shell_NotifyIconW", 1, ptr(&t.icon))
}

func windowProc(hwnd, msg, w, l uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			writeCrashLog("windowProc", r, debug.Stack())
			ret = call(user32, "DefWindowProcW", hwnd, msg, w, l)
		}
	}()
	if msg == 0x0082 {
		releasePaintBuffer(hwnd)
		releasePanel(hwnd)
	}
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
			switch w {
			case timerRenderRetryID:
				call(user32, "KillTimer", hwnd, timerRenderRetryID)
				if !d2dRecovery.retryAfter.IsZero() {
					if left := time.Until(d2dRecovery.retryAfter); left > 0 {
						call(user32, "SetTimer", hwnd, timerRenderRetryID, int(left/time.Millisecond)+1, 0)
					} else {
						t.invalidateRenderWindows()
					}
				}
			case timerCardID:
				t.tick()
			case timerPolicyRetryID:
				if t.pendingPolicy != nil {
					t.applyClientPolicy(*t.pendingPolicy)
				}
			case timerPruneID:
				t.pruneHistory()
			}
			return 0
		case wmTray:
			switch l & 0xffff {
			case wmLButtonUp, 0x0400, 0x0401: // WM_LBUTTONUP / NIN_SELECT / NIN_KEYSELECT
				t.showCenter()
			case wmRButtonUp, 0x007B: // WM_RBUTTONUP / WM_CONTEXTMENU
				t.menu(l&0xffff == 0x007B)
			}
			return 0
		case 0x007E, 0x001A: // WM_DISPLAYCHANGE / WM_SETTINGCHANGE
			if msg == 0x007E {
				resetD2DDisplay()
				t.invalidateRenderWindows()
			}
			if len(t.cards) > 0 {
				t.cardMonitor = call(user32, "MonitorFromWindow", t.cards[0].wnd, 2)
				t.updateCardDPI()
				work := monitorWork(t.cardMonitor)
				for len(t.cards) > 1 {
					used := t.cardPx(16)
					for _, c := range t.cards {
						_, ch := t.size(c.n)
						used += ch + t.cardPx(10)
					}
					if used <= work.Bottom-work.Top {
						break
					}
					t.closeCard(t.cards[len(t.cards)-1])
				}
				t.relayout()
				for _, c := range t.cards {
					call(user32, "InvalidateRect", c.wnd, 0, 0)
				}
			}
			return 0
		case wmClose:
			call(user32, "DestroyWindow", hwnd)
			return 0
		case wmDestroy:
			t.revokeMirror()
			if t.cardTimerOn {
				call(user32, "KillTimer", hwnd, timerCardID)
				t.cardTimerOn = false
			}
			call(user32, "KillTimer", hwnd, timerRenderRetryID)
			call(user32, "KillTimer", hwnd, timerPruneID)
			call(user32, "KillTimer", hwnd, timerPolicyRetryID)
			call(shell, "Shell_NotifyIconW", 2, ptr(&t.icon))
			t.cancel()
			call(user32, "PostQuitMessage", 0)
			return 0
		}
		if msg != 0 && msg == t.taskbarRestart {
			call(shell, "Shell_NotifyIconW", 0, ptr(&t.icon))
			ver := t.icon
			ver.Version = 4
			call(shell, "Shell_NotifyIconW", 4, ptr(&ver))
			return 0
		}
	} else if hwnd != 0 && hwnd == t.menuWnd {
		return t.menuProc(hwnd, msg, w, l)
	} else if hwnd != 0 && (hwnd == t.center.hwnd || hwnd == t.options.hwnd) {
		return t.panelProc(hwnd, msg, w, l)
	} else {
		for _, c := range t.cards {
			if c.wnd != hwnd {
				continue
			}
			switch msg {
			case 0x0014: // WM_ERASEBKGND
				return 1
			case wmPaint:
				t.paint(c)
				return 0
			case 0x21: // WM_MOUSEACTIVATE, consume no focus but allow click.
				return 3
			case wmLButtonUp:
				var area rect
				call(user32, "GetClientRect", c.wnd, ptr(&area))
				x, y := int32(int16(l&0xffff)), int32(int16((l>>16)&0xffff))
				if notificationHeaderGeometry(area.Right, dpiForWindow(c.wnd, t.dpi)).closes(x, y) {
					t.closeCard(c)
				} else if c.n.URL != "" && t.open(c.n.URL) {
					t.markRead(c.n.ID)
					t.closeCard(c)
				} else if c.n.URL == "" {
					if t.showCenterFor(c.n.ID) {
						t.markRead(c.n.ID)
						t.closeCard(c)
					}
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
			if e.probe != nil {
				t.applyProbe(e.probe)
				continue
			}
			if e.mirrorErr != nil {
				recovered := t.mirrorFailure != "" && *e.mirrorErr == ""
				if t.mirrorFailure != *e.mirrorErr {
					mirrorLogFailure(*e.mirrorErr)
				}
				t.mirrorFailure = *e.mirrorErr
				if recovered && t.options.hwnd != 0 && t.options.pending == nil {
					put(t.options.result, "Windows 通知同步已恢复。")
				}
				t.updateInfo()
				continue
			}
			if e.historyErr != nil {
				t.historyError = t.historyLoadBlocked || *e.historyErr
				t.renderCenterHeader()
				continue
			}
			if e.generation != t.generation {
				continue
			}
			if e.restart {
				for _, c := range t.cards {
					if c.wnd != 0 {
						call(user32, "DestroyWindow", c.wnd)
					}
				}
				t.cards = nil
				for _, hwnd := range []uintptr{t.menuWnd, t.center.hwnd, t.options.hwnd} {
					if hwnd != 0 {
						call(user32, "DestroyWindow", hwnd)
					}
				}
				call(user32, "DestroyWindow", t.root)
				return
			}
			if e.status != nil {
				if strings.HasPrefix(*e.status, "已连接 ") {
					t.connectedAt = time.Now()
				}
				t.setStatus(*e.status)
				t.updateInfo()
			}
			if e.notice != nil {
				t.enqueue(*e.notice)
			}
			if e.policy != nil {
				t.applyClientPolicy(*e.policy)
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
	if t.shown[n.ID] || t.history.index(n.ID) >= 0 {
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

func (t *tray) recordDisplayed(n notice) {
	t.shown[n.ID] = true
	t.order = append(t.order, n.ID)
	if len(t.order) > 500 {
		delete(t.shown, t.order[0])
		t.order = t.order[1:]
	}
	t.history.add(n)
	t.offerMirror(n.ID)
	t.historyChanged()
	if n.Displayed != nil {
		n.Displayed()
	}
}

func (t *tray) ensureCardTimer() {
	if !t.cardTimerOn && t.root != 0 {
		call(user32, "SetTimer", t.root, timerCardID, 250, 0)
		t.cardTimerOn = true
	}
}

func (t *tray) stopCardTimerIfIdle() {
	if len(t.cards) == 0 && len(t.queue) == 0 && t.cardTimerOn && t.root != 0 {
		call(user32, "KillTimer", t.root, timerCardID)
		t.cardTimerOn = false
	}
}

func (t *tray) updateCardDPI() {
	dpi := dpiForMonitor(t.cardMonitor, t.dpi)
	if dpi == t.cardDPI {
		return
	}
	for _, f := range t.cardFonts {
		deleteUIFont(f)
	}
	t.cardFonts = makeUIFontSet(dpi)
	t.cardDPI = dpi
}
func (t *tray) displayPending() {
	if !t.ignoreUserNotifyState && len(t.queue) > 0 {
		var state int32
		if cachedProc(shell, "SHQueryUserNotificationState").Find() == nil && hrError(call(shell, "SHQueryUserNotificationState", ptr(&state))) == nil && (state >= 1 && state <= 4 || state == 6) {
			t.ensureCardTimer()
			return
		}
	}
	if len(t.cards) == 0 && len(t.queue) > 0 {
		t.cardMonitor = call(user32, "MonitorFromWindow", call(user32, "GetForegroundWindow"), 2)
		t.updateCardDPI()
	}
	for len(t.cards) < 3 && len(t.queue) > 0 {
		n := t.queue[0]
		if n.expired() {
			t.queue = t.queue[1:]
			continue
		}
		work := monitorWork(t.cardMonitor)
		used := t.cardPx(16)
		for _, c := range t.cards {
			_, ch := t.size(c.n)
			used += ch + t.cardPx(10)
		}
		width, height := t.size(n)
		if len(t.cards) > 0 && used+height > work.Bottom-work.Top {
			t.ensureCardTimer()
			return
		}
		inst := call(kernel, "GetModuleHandleW", 0)
		wnd := call(user32, "CreateWindowExW", exStylesPopup, ptr(utf16("DeskPingNativeCard")), ptr(utf16(n.Title)),
			uintptr(wsPopup), work.Right-width-t.cardPx(16), work.Bottom-height-t.cardPx(16), uintptr(width), uintptr(height), 0, 0, inst, 0)
		if wnd == 0 {
			t.ensureCardTimer()
			return
		} // Retry later; do not ACK a card that did not open.
		t.queue = t.queue[1:]
		c := &card{n: n, wnd: wnd, sample: time.Now(), duration: time.Duration(t.pref.Duration) * time.Second}
		t.cards = append(t.cards, c)
		applyWindowChrome(wnd, 0, 0)
		c.ownBorder = !setWindowBorderColor(wnd, clrBorder)
		t.relayout()
		presentWindow(wnd, 4, false) // SW_SHOWNOACTIVATE
		if call(user32, "IsWindowVisible", wnd) == 0 {
			t.cards = t.cards[:len(t.cards)-1]
			call(user32, "DestroyWindow", wnd)
			t.queue = append([]notice{n}, t.queue...)
			t.ensureCardTimer()
			return
		}
		t.ensureCardTimer()
		if t.pref.Sound {
			call(user32, "MessageBeep", 0x40)
		}
		t.recordDisplayed(n)
	}
}

func (t *tray) closeCard(c *card) {
	for i, other := range t.cards {
		if c == other {
			t.cards = append(t.cards[:i], t.cards[i+1:]...)
			break
		}
	}
	wnd := c.wnd
	c.wnd = 0
	if wnd != 0 {
		call(user32, "DestroyWindow", wnd)
	}
	if len(t.cards) == 0 {
		t.stopCardTimerIfIdle()
	} else {
		t.relayout()
	}
}

func (t *tray) tick() {
	var cursor point
	within := call(user32, "GetCursorPos", ptr(&cursor)) != 0
	now := time.Now()
	for i := len(t.cards) - 1; i >= 0; i-- {
		if i >= len(t.cards) {
			continue
		}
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
		if c.duration <= 0 || c.elapsed >= c.duration {
			t.closeCard(c)
		} else {
			var cr rect
			call(user32, "GetClientRect", c.wnd, ptr(&cr))
			footer := rect{0, cr.Bottom - t.cardPx(cardFooterHeightDIP), cr.Right, cr.Bottom}
			call(user32, "InvalidateRect", c.wnd, ptr(&footer), 0)
		}
	}
	for len(t.queue) > 0 && t.queue[0].expired() {
		t.queue = t.queue[1:]
	}
	if len(t.queue) > 0 && len(t.cards) > 0 {
		var active [3]notice
		for i, c := range t.cards {
			active[i] = c.n
			active[i].Received = c.sample // Sticky cards keep their initial display timestamp.
		}
		actual := len(t.cards)
		if actual == 3 {
			if i := yieldCard(active[:], len(t.queue), now); i >= 0 {
				t.closeCard(t.cards[i])
			}
		} else {
			work := monitorWork(t.cardMonitor)
			used := t.cardPx(16)
			for _, c := range t.cards {
				_, h := t.size(c.n)
				used += h + t.cardPx(10)
			}
			_, nextH := t.size(t.queue[0])
			if used+nextH > work.Bottom-work.Top {
				all := true
				for _, c := range t.cards {
					all = all && c.n.sticky()
				}
				if all {
					for _, c := range t.cards {
						if now.Sub(c.sample) >= 30*time.Second {
							t.closeCard(c)
							break
						}
					}
				}
			}
		}
	}
	t.displayPending()
	t.stopCardTimerIfIdle()
}

func (t *tray) px(n int32) int32 { return n * t.dpi / 96 }
func (t *tray) cardPx(n int32) int32 {
	dpi := t.cardDPI
	if dpi == 0 {
		dpi = t.dpi
	}
	return n * dpi / 96
}
func (t *tray) size(n notice) (int32, int32) {
	work := monitorWork(t.cardMonitor)
	width := min(t.cardPx(cardWidthDIP), max(1, work.Right-work.Left-t.cardPx(32)))
	height := t.cardPx(noticeCardHeight(n.Body))
	if n.Body != "" && width > t.cardPx(28) {
		dc := call(user32, "GetDC", t.root)
		if dc != 0 {
			font := t.cardFonts[0]
			if font == 0 {
				font = t.fontBody
			}
			old := call(gdi, "SelectObject", dc, t.fontOrStock(font))
			measure := func(body string) int32 {
				if _, h, ok := measureFrameText(dc, body, width-t.cardPx(28), false); ok && h > 0 {
					return h
				}
				return 0
			}
			bodyHeight, lineHeight := measure(n.Body), measure("文字")
			if bodyHeight > 0 && lineHeight > 0 {
				dpi := t.cardDPI
				if dpi == 0 {
					dpi = t.dpi
				}
				height = measuredNoticeCardHeight(bodyHeight, lineHeight, dpi)
			}
			call(gdi, "SelectObject", dc, old)
			call(user32, "ReleaseDC", t.root, dc)
		}
	}
	return width, min(height, max(1, work.Bottom-work.Top-t.cardPx(32)))
}
func (t *tray) relayout() {
	if len(t.cards) == 0 {
		return
	}
	work := monitorWork(t.cardMonitor)
	y := work.Bottom - t.cardPx(16)
	type cardMove struct {
		hwnd       uintptr
		x, y, w, h int32
		flags      uint32
	}
	moves := make([]cardMove, 0, len(t.cards))
	for _, c := range t.cards {
		width, height := t.size(c.n)
		y -= height
		tx, ty := max(work.Left, work.Right-width-t.cardPx(16)), max(work.Top, y)
		y -= t.cardPx(10)
		var cur rect
		got := call(user32, "GetWindowRect", c.wnd, ptr(&cur)) != 0
		samePos := got && cur.Left == tx && cur.Top == ty
		sameSize := got && (cur.Right-cur.Left) == width && (cur.Bottom-cur.Top) == height
		if samePos && sameSize {
			continue
		}
		flags := uint32(0x0010) // SWP_NOACTIVATE
		if sameSize {
			flags |= 0x0001 // SWP_NOSIZE
		}
		if samePos {
			flags |= 0x0002 // SWP_NOMOVE
		}
		moves = append(moves, cardMove{hwnd: c.wnd, x: tx, y: ty, w: width, h: height, flags: flags})
	}
	if len(moves) == 0 {
		return
	}
	hdwp := call(user32, "BeginDeferWindowPos", len(moves))
	if hdwp != 0 {
		for _, mv := range moves {
			hdwp = call(user32, "DeferWindowPos", hdwp, mv.hwnd, ^uintptr(0), mv.x, mv.y, mv.w, mv.h, mv.flags)
			if hdwp == 0 {
				break
			}
		}
		if hdwp != 0 {
			call(user32, "EndDeferWindowPos", hdwp)
			return
		}
	}
	for _, mv := range moves {
		call(user32, "SetWindowPos", mv.hwnd, ^uintptr(0), mv.x, mv.y, mv.w, mv.h, mv.flags)
	}
}
func rgb(red, green, blue uintptr) uintptr { return red | green<<8 | blue<<16 }
func fill(dc uintptr, area rect, color uintptr) {
	fillFast(dc, area, color)
}
func draw(dc uintptr, content string, area rect, color, style uintptr) {
	d2dDrawText(dc, content, area, color, style)
}
func (t *tray) paint(c *card) {
	dpi, fonts := t.dpi, [4]uintptr{t.fontBody, t.fontBold, t.fontTitle, t.fontSmall}
	if t.cardDPI != 0 {
		t.dpi = t.cardDPI
		t.fontBody, t.fontBold, t.fontTitle, t.fontSmall = t.cardFonts[0], t.cardFonts[1], t.cardFonts[2], t.cardFonts[3]
	}
	defer func() {
		t.dpi = dpi
		t.fontBody, t.fontBold, t.fontTitle, t.fontSmall = fonts[0], fonts[1], fonts[2], fonts[3]
	}()
	paintBufferedRegion(c.wnd, func(dc uintptr, w, h int32, dirty rect, fresh bool) {
		p := t.px
		badgeText, tone, badgeBg, bar := noticeLevelMeta(c.n.Level)
		footer := notificationFooterGeometry(w, h, t.dpi)
		if !fresh && dirty.Top >= footer.top {
			withD2DFrame(dc, rect{0, footer.top, w, h}, func() {
				t.paintCardFooter(dc, c, w, h, bar)
			})
			return
		}
		withD2DFrame(dc, rect{0, 0, w, h}, func() {
			if c.ownBorder {
				d2dFillRoundedBox(dc, rect{0, 0, w, h}, 0, clrCard, clrBorder)
			} else {
				fillFast(dc, rect{0, 0, w, h}, clrCard)
			}

			// Left rounded 4px level bar
			drawRadiusBox(dc, rect{p(1), p(10), p(5), h - p(10)}, p(2), bar, bar)
			const single = 0x20 | 0x800 | 0x8000

			// Level badge + optional app pill
			bx, by := p(14), p(10)
			bw := measureTextWidth(dc, t.fontOrStock(t.fontSmall), badgeText) + p(14)
			bh := p(18)
			drawRadiusBox(dc, rect{bx, by, bx + bw, by + bh}, p(9), badgeBg, badgeBg)
			call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
			draw(dc, badgeText, rect{bx, by, bx + bw, by + bh}, tone, 0x20|0x04|0x01)

			titleL := bx + bw + p(8)
			if app := strings.TrimSpace(c.n.App); app != "" {
				appW := max(0, min(measureTextWidth(dc, t.fontOrStock(t.fontSmall), app)+p(12), w-p(104)-titleL))
				appBox := rect{titleL, by, titleL + appW, by + bh}
				draw(dc, app, rect{appBox.Left + p(4), appBox.Top, appBox.Right - p(4), appBox.Bottom}, clrNeutralFg, 0x8825)
			}

			// Time + close X on top right
			header := notificationHeaderGeometry(w, t.dpi)
			d2dDrawIconGlyph(dc, "\uE8BB", rect{w - p(34), p(8), w - p(10), p(30)}, float32(p(10)), clrTextSub)
			call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
			if c.n.sticky() {
				drawMenuGlyph(dc, 6, header.pinLeft, p(12), header.pinSize, bar)
			} else if !c.n.Received.IsZero() {
				draw(dc, formatRelativeTime(c.n.Received, time.Now()), rect{header.timeLeft, p(10), header.timeRight, p(28)}, clrMuted, single|2)
			}

			// Title & body
			call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
			draw(dc, c.n.Title, rect{p(14), p(31), w - p(14), p(50)}, clrText, single)
			if c.n.Body != "" && footer.bodyBottom > p(cardBodyTopDIP) {
				call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBody))
				draw(dc, c.n.Body, rect{p(14), p(cardBodyTopDIP), w - p(14), footer.bodyBottom}, clrTextSub, 0x10|0x800|0x40000)
			}
			t.paintCardFooter(dc, c, w, h, bar)
		})
	})
}
func (t *tray) paintCardFooter(dc uintptr, c *card, w, h int32, bar uintptr) {
	p := t.px
	footer := notificationFooterGeometry(w, h, t.dpi)
	fillFast(dc, rect{p(6), footer.top, w - 1, h - 1}, clrCardBot)
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontBold))
	label := "查看详情"
	hasURL := c.n.URL != ""
	if hasURL {
		label = "打开报告"
	}
	btn := rect{footer.buttonLeft, footer.buttonTop, footer.buttonRight, footer.buttonBottom}
	drawRadiusBox(dc, btn, p(uiRadiusCtrl), clrCardActionBg, clrCardActionBorder)
	content := notificationActionContent(footer, t.dpi, measureTextWidth(dc, t.fontOrStock(t.fontBold), label), hasURL)
	draw(dc, label, rect{content.labelLeft, btn.Top, content.labelRight, btn.Bottom}, clrCardActionText, 0x8825)
	if content.arrowSize > 0 {
		drawMenuGlyph(dc, 7, content.arrowLeft, (btn.Top+btn.Bottom-content.arrowSize)/2, content.arrowSize, clrCardActionText)
	}
	call(gdi, "SelectObject", dc, t.fontOrStock(t.fontSmall))
	remain := "常驻提醒"
	if !c.n.sticky() {
		seconds := max(0, int((c.duration-c.elapsed+time.Second-1)/time.Second))
		remain = fmt.Sprintf("%d 秒后关闭", seconds)
		if footer.compactStatus {
			remain = fmt.Sprintf("%d 秒", seconds)
		}
	}
	if footer.statusRight > footer.statusLeft {
		draw(dc, remain, rect{footer.statusLeft, footer.buttonTop, footer.statusRight, footer.buttonBottom}, clrMuted, 0x8824)
	}

	// Bottom countdown bar
	if !c.n.sticky() && c.duration > 0 {
		fillFast(dc, rect{1, footer.trackTop, w - 1, h - 1}, clrDivider)
		remaining := max(0, 1-float64(c.elapsed)/float64(c.duration))
		barW := int32(float64(w-2) * remaining)
		if barW > 0 {
			fillFast(dc, rect{1, footer.trackTop, 1 + barW, h - 1}, bar)
		}
	}
}

func (t *tray) open(uri string) bool {
	if uri = reportURL(uri); uri == "" {
		return false
	}
	return call(shell, "ShellExecuteW", t.root, ptr(utf16("open")), ptr(utf16(uri)), 0, 0, 1) > 32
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
