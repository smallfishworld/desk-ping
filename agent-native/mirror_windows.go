package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const mirrorAUMID = "Smallfishworld.DeskPing"
const mirrorCLSID = "{84D361C9-CE14-4A50-BC63-AB7BC49A9A44}"
const mirrorManagerClass = "Windows.UI.Notifications.ToastNotificationManager"

var combase = windows.NewLazySystemDLL("combase.dll")
var ole32 = windows.NewLazySystemDLL("ole32.dll")

func guid(s string) windows.GUID {
	g, err := windows.GUIDFromString("{" + strings.Trim(s, "{}") + "}")
	if err != nil {
		panic(err)
	}
	return g
}

func hrError(hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("HRESULT 0x%08x", uint32(hr))
	}
	return nil
}

// Record only changed failure states with fixed operation names and error codes.
// Never write notification content, opaque tags, URLs or configuration.
var mirrorLogMu sync.Mutex

func mirrorLogFailure(failure string) {
	if failure == "" {
		return
	}
	mirrorLogMu.Lock()
	defer mirrorLogMu.Unlock()
	root, err := os.UserCacheDir()
	if err != nil || root == "" {
		return
	}
	dir := filepath.Join(root, "DeskPing")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return
	}
	path := filepath.Join(dir, "mirror.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1<<20 {
		_ = os.Remove(path + ".prev")
		_ = os.Rename(path, path+".prev")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s | %s | %s\n", time.Now().Format(time.RFC3339), agentVersion, failure)
}
func mirrorHR(stage string, hr uintptr) error {
	if err := hrError(hr); err != nil {
		return fmt.Errorf("%s: %w", stage, err)
	}
	return nil
}
func mirrorLocalError(stage string, err error) error {
	if err == nil {
		return nil
	}
	var code syscall.Errno
	status := "failed"
	if errors.As(err, &code) {
		status = fmt.Sprintf("Win32 %d", uint32(code))
	}
	return fmt.Errorf("%s: %s", stage, status)
}
func mirrorMissing(stage string) error {
	return fmt.Errorf("%s: missing output", stage)
}
func mirrorInit(stage string, mode int) error {
	if cachedProc(combase, "RoInitialize").Find() != nil {
		return mirrorMissing(stage)
	}
	return mirrorHR(stage, call(combase, "RoInitialize", mode))
}
func comCall(obj uintptr, index int, args ...any) uintptr {
	table := *(*uintptr)(unsafe.Pointer(obj))
	f := *(*uintptr)(unsafe.Pointer(table + uintptr(index)*unsafe.Sizeof(uintptr(0))))
	vals := make([]uintptr, 1, len(args)+1)
	vals[0] = obj
	for _, arg := range args {
		switch v := arg.(type) {
		case uintptr:
			vals = append(vals, v)
		case int:
			vals = append(vals, uintptr(v))
		case uint32:
			vals = append(vals, uintptr(v))
		case unsafe.Pointer:
			vals = append(vals, pinPointer(v))
		default:
			panic("invalid COM ABI argument")
		}
	}
	r, _, _ := syscall.SyscallN(f, vals...)
	runtime.KeepAlive(args)
	return r
}
func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}
func comQuery(obj uintptr, id string) (uintptr, error) {
	g := guid(id)
	var out uintptr
	r := comCall(obj, 0, ptr(&g), ptr(&out))
	runtime.KeepAlive(&g)
	runtime.KeepAlive(&out)
	if err := mirrorHR("QueryInterface "+id, r); err != nil {
		return 0, err
	}
	if out == 0 {
		return 0, mirrorMissing("QueryInterface " + id)
	}
	return out, nil
}
func hstring(s string) (uintptr, error) {
	a, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, mirrorLocalError("WindowsCreateString.UTF16", err)
	}
	var h uintptr
	r := call(combase, "WindowsCreateString", ptr(&a[0]), len(a)-1, ptr(&h))
	return h, mirrorHR("WindowsCreateString", r)
}
func deleteHstring(h uintptr) {
	if h != 0 {
		call(combase, "WindowsDeleteString", h)
	}
}
func winrtFactory(class, id string) (uintptr, error) {
	h, e := hstring(class)
	if e != nil {
		return 0, e
	}
	defer deleteHstring(h)
	g := guid(id)
	var out uintptr
	r := call(combase, "RoGetActivationFactory", h, ptr(&g), ptr(&out))
	if err := mirrorHR("RoGetActivationFactory "+class, r); err != nil {
		return 0, err
	}
	if out == 0 {
		return 0, mirrorMissing("RoGetActivationFactory " + class)
	}
	return out, nil
}
func mirrorShow(n notice, tag string) error {
	xmlText := mirrorXML(n, tag)
	if xmlText == "" {
		return errors.New("invalid toast token")
	}
	s, err := hstring("Windows.Data.Xml.Dom.XmlDocument")
	if err != nil {
		return err
	}
	defer deleteHstring(s)
	var doc uintptr
	if err = mirrorHR("RoActivateInstance XmlDocument", call(combase, "RoActivateInstance", s, ptr(&doc))); err != nil {
		return err
	}
	if doc == 0 {
		return mirrorMissing("RoActivateInstance XmlDocument")
	}
	defer comRelease(doc)
	dio, err := comQuery(doc, "6cd0e74e-ee65-4489-9ebf-ca43e87ba637")
	if err != nil {
		return err
	}
	defer comRelease(dio)
	x, err := hstring(xmlText)
	if err != nil {
		return err
	}
	defer deleteHstring(x)
	if err = mirrorHR("IXmlDocumentIO.LoadXml", comCall(dio, 6, x)); err != nil {
		return err
	}
	f, err := winrtFactory("Windows.UI.Notifications.ToastNotification", "04124b20-82c6-4229-b109-fd9ed4662b53")
	if err != nil {
		return err
	}
	defer comRelease(f)
	// RoActivateInstance returns IInspectable; the factory requires IXmlDocument.
	xmlDoc, err := comQuery(doc, "f7f3a506-1e87-42d6-bcfb-b8c809fa5494")
	if err != nil {
		return err
	}
	defer comRelease(xmlDoc)
	var toast uintptr
	if err = mirrorHR("CreateToastNotification", comCall(f, 6, xmlDoc, ptr(&toast))); err != nil {
		return err
	}
	if toast == 0 {
		return mirrorMissing("CreateToastNotification")
	}
	defer comRelease(toast)
	t2, err := comQuery(toast, "9dfb9fd1-143a-490e-90bf-b9fba7132de7")
	if err != nil {
		return err
	}
	defer comRelease(t2)
	th, err := hstring(tag)
	if err != nil {
		return err
	}
	defer deleteHstring(th)
	gh, err := hstring(mirrorGroup)
	if err != nil {
		return err
	}
	defer deleteHstring(gh)
	if err = mirrorHR("put_Tag", comCall(t2, 6, th)); err != nil {
		return err
	}
	if err = mirrorHR("put_Group", comCall(t2, 8, gh)); err != nil {
		return err
	}
	// Do not show if suppression fails: never fall back to a second banner.
	if err = mirrorHR("put_SuppressPopup", comCall(t2, 10, 1)); err != nil {
		return err
	}
	manager, err := winrtFactory(mirrorManagerClass, "50ac103f-d235-4598-bbef-98fe4d1a3ad4")
	if err != nil {
		return err
	}
	defer comRelease(manager)
	ah, err := hstring(mirrorAUMID)
	if err != nil {
		return err
	}
	defer deleteHstring(ah)
	var notifier uintptr
	if err = mirrorHR("CreateToastNotifierWithId", comCall(manager, 7, ah, ptr(&notifier))); err != nil {
		return err
	}
	if notifier == 0 {
		return mirrorMissing("CreateToastNotifierWithId")
	}
	defer comRelease(notifier)
	var setting int32
	hr := comCall(notifier, 8, ptr(&setting))
	if err := mirrorSettingPermission(hr, setting); err != nil {
		return err
	}
	return mirrorHR("ToastNotifier.Show", comCall(notifier, 6, toast))
}

// A newly registered desktop AUMID can have no notification setting entry yet.
// Let Windows evaluate Show in that case; never bypass an explicit disable.
func mirrorSettingPermission(hr uintptr, setting int32) error {
	if uint32(hr) == 0x80070490 {
		return nil
	}
	if err := hrError(hr); err != nil {
		return fmt.Errorf("ToastNotifier.Setting: %w", err)
	}
	if setting != 0 {
		return fmt.Errorf("Windows notification setting: %d", setting)
	}
	return nil
}
func mirrorHistory() (uintptr, error) {
	manager, err := winrtFactory(mirrorManagerClass, "7ab93c52-0e48-4750-ba9d-1a4113981847")
	if err != nil {
		return 0, err
	}
	defer comRelease(manager)
	var h uintptr
	err = mirrorHR("get_History", comCall(manager, 6, ptr(&h)))
	if err == nil && h == 0 {
		return 0, mirrorMissing("get_History")
	}
	return h, err
}
func mirrorRemove(tag string) error {
	if !validMirrorTag(tag) {
		return nil
	}
	h, err := mirrorHistory()
	if err != nil {
		return err
	}
	defer comRelease(h)
	th, err := hstring(tag)
	if err != nil {
		return err
	}
	defer deleteHstring(th)
	gh, err := hstring(mirrorGroup)
	if err != nil {
		return err
	}
	defer deleteHstring(gh)
	ah, err := hstring(mirrorAUMID)
	if err != nil {
		return err
	}
	defer deleteHstring(ah)
	return mirrorHR("History.RemoveGroupedTagWithId", comCall(h, 8, th, gh, ah))
}
func mirrorClear() error {
	h, err := mirrorHistory()
	if err != nil {
		return err
	}
	defer comRelease(h)
	gh, err := hstring(mirrorGroup)
	if err != nil {
		return err
	}
	defer deleteHstring(gh)
	ah, err := hstring(mirrorAUMID)
	if err != nil {
		return err
	}
	defer deleteHstring(ah)
	return mirrorHR("History.RemoveGroupWithId", comCall(h, 7, gh, ah))
}

type propertyKey struct {
	FmtID windows.GUID
	PID   uint32
}
type propVariant struct {
	VT, R1, R2, R3 uint16
	Val, Val2      uintptr
}

func registerMirrorShortcut(exe string) error {
	// Register under HKCU; no external files need shipping alongside the EXE.
	key, _, err := registry.CreateKey(registry.CURRENT_USER, "Software\\Classes\\CLSID\\"+mirrorCLSID+"\\LocalServer32", registry.SET_VALUE)
	if err = mirrorLocalError("Registry.CreateKey CLSID", err); err != nil {
		return err
	}
	err = key.SetStringValue("", `"`+exe+`" -Embedding`)
	key.Close()
	if err = mirrorLocalError("Registry.SetStringValue LocalServer32", err); err != nil {
		return err
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return mirrorMissing("APPDATA")
	}
	dir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
	if err = mirrorLocalError("StartMenu.MkdirAll", os.MkdirAll(dir, 0700)); err != nil {
		return err
	}
	cls := guid("00021401-0000-0000-c000-000000000046")
	iid := guid("000214f9-0000-0000-c000-000000000046")
	var link uintptr
	if err = mirrorHR("CoCreateInstance ShellLink", call(ole32, "CoCreateInstance", ptr(&cls), 0, 1, ptr(&iid), ptr(&link))); err != nil {
		return err
	}
	if link == 0 {
		return mirrorMissing("CoCreateInstance ShellLink")
	}
	defer comRelease(link)
	if err = mirrorHR("ShellLink.SetPath", comCall(link, 20, ptr(utf16(exe)))); err != nil {
		return err
	}
	if err = mirrorHR("ShellLink.SetWorkingDirectory", comCall(link, 9, ptr(utf16(filepath.Dir(exe))))); err != nil {
		return err
	}
	props, err := comQuery(link, "886d8eeb-8cf2-4446-8d02-cdba1dbdcf99")
	if err != nil {
		return err
	}
	defer comRelease(props)
	appID := utf16(mirrorAUMID)
	pk := propertyKey{guid("9f4c2855-9f79-4b39-a8d0-e1d42de1d5f3"), 5}
	pv := propVariant{VT: 31, Val: pinPointer(ptr(appID))}
	if err = mirrorHR("PropertyStore.SetValue AUMID", comCall(props, 6, ptr(&pk), ptr(&pv))); err != nil {
		return err
	}
	runtime.KeepAlive(appID)
	activator := guid(mirrorCLSID)
	pk.PID = 26
	pv = propVariant{VT: 72, Val: pinPointer(ptr(&activator))}
	if err = mirrorHR("PropertyStore.SetValue CLSID", comCall(props, 6, ptr(&pk), ptr(&pv))); err != nil {
		return err
	}
	runtime.KeepAlive(&activator)
	if err = mirrorHR("PropertyStore.Commit", comCall(props, 7)); err != nil {
		return err
	}
	persist, err := comQuery(link, "0000010b-0000-0000-c000-000000000046")
	if err != nil {
		return err
	}
	defer comRelease(persist)
	return mirrorHR("PersistFile.Save", comCall(persist, 6, ptr(utf16(filepath.Join(dir, "DeskPing.lnk"))), 1))
}

var factoryVT, activatorVT [5]uintptr
var factoryObj, activatorObj uintptr
var factoryRefs, activatorRefs atomic.Uint32
var iidUnknown = guid("00000000-0000-0000-c000-000000000046")
var iidFactory = guid("00000001-0000-0000-c000-000000000046")
var iidActivator = guid("53e31837-6600-4a81-9395-75cffe746f94")

func mirrorQuery(self, riid, out uintptr) uintptr {
	if out == 0 || riid == 0 {
		return 0x80004003
	}
	p := (*uintptr)(unsafe.Pointer(out))
	*p = 0
	id := *(*windows.GUID)(unsafe.Pointer(riid))
	if id == iidUnknown || (self == uintptr(unsafe.Pointer(&factoryObj)) && id == iidFactory) || (self == uintptr(unsafe.Pointer(&activatorObj)) && id == iidActivator) {
		*p = self
		mirrorAddRef(self)
		return 0
	}
	return 0x80004002
}
func mirrorRefCounter(self uintptr) *atomic.Uint32 {
	if self == uintptr(unsafe.Pointer(&factoryObj)) {
		return &factoryRefs
	}
	return &activatorRefs
}
func mirrorAddRef(self uintptr) uintptr { return uintptr(mirrorRefCounter(self).Add(1)) }
func mirrorRelease(self uintptr) uintptr {
	c := mirrorRefCounter(self)
	for {
		n := c.Load()
		if n == 0 {
			return 0
		}
		if c.CompareAndSwap(n, n-1) {
			return uintptr(n - 1)
		}
	}
}
func mirrorCreate(self, outer, riid, out uintptr) uintptr {
	if outer != 0 {
		return 0x80040110
	}
	return mirrorQuery(uintptr(unsafe.Pointer(&activatorObj)), riid, out)
}
func mirrorLock(self, lock uintptr) uintptr { return 0 }
func mirrorActivate(self, appID, args, data, count uintptr) uintptr {
	if appID == 0 || args == 0 || active == nil {
		return 0x80004005
	}
	if windows.UTF16PtrToString((*uint16)(unsafe.Pointer(appID))) != mirrorAUMID {
		return 0x80070057
	}
	tag := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(args)))
	if !validMirrorTag(tag) {
		return 0x80070057
	}
	// COM callback is dispatched to the STA UI message loop.
	active.activateMirror(tag)
	return 0
}
func registerMirrorActivator(exe string) (uint32, error) {
	if cachedProc(shell, "SetCurrentProcessExplicitAppUserModelID").Find() != nil {
		return 0, mirrorMissing("SetCurrentProcessExplicitAppUserModelID")
	}
	if err := mirrorHR("SetCurrentProcessExplicitAppUserModelID", call(shell, "SetCurrentProcessExplicitAppUserModelID", ptr(utf16(mirrorAUMID)))); err != nil {
		return 0, err
	}
	if err := registerMirrorShortcut(exe); err != nil {
		return 0, err
	}
	factoryVT = [5]uintptr{syscall.NewCallback(mirrorQuery), syscall.NewCallback(mirrorAddRef), syscall.NewCallback(mirrorRelease), syscall.NewCallback(mirrorCreate), syscall.NewCallback(mirrorLock)}
	activatorVT = [5]uintptr{syscall.NewCallback(mirrorQuery), syscall.NewCallback(mirrorAddRef), syscall.NewCallback(mirrorRelease), syscall.NewCallback(mirrorActivate)}
	factoryObj = uintptr(unsafe.Pointer(&factoryVT[0]))
	activatorObj = uintptr(unsafe.Pointer(&activatorVT[0]))
	cls := guid(mirrorCLSID)
	var cookie uint32
	err := mirrorHR("CoRegisterClassObject", call(ole32, "CoRegisterClassObject", ptr(&cls), ptr(&factoryObj), 4, 1, ptr(&cookie)))
	return cookie, err
}
func (t *tray) activateMirror(tag string) {
	i := t.history.mirrorIndex(tag)
	if i < 0 {
		t.showCenter()
		return
	}
	item := t.history[i]
	if item.Read {
		t.showCenter()
		return
	}
	if item.Notice.URL != "" && t.open(item.Notice.URL) {
		t.markRead(item.Notice.ID)
		t.closeNoticeCard(item.Notice.ID)
		return
	}
	if t.showCenterFor(item.Notice.ID) && item.Notice.URL == "" {
		t.markRead(item.Notice.ID)
		t.closeNoticeCard(item.Notice.ID)
	}
}

func (t *tray) revokeMirror() {
	if t.mirrorCookie != 0 {
		_ = mirrorHR("CoRevokeClassObject", call(ole32, "CoRevokeClassObject", t.mirrorCookie))
		t.mirrorCookie = 0
	}
}

// Reconcile only stale DeskPing mirror entries, never re-post Windows-cleared
// notifications. This also cleans up if a prior process exited after saving a read.
func mirrorReconcile(h inbox) error {
	history, err := mirrorHistory()
	if err != nil {
		return err
	}
	defer comRelease(history)
	h2, err := comQuery(history, "3bc3d253-2f31-4092-9129-8ad5abf067da")
	if err != nil {
		return err
	}
	defer comRelease(h2)
	ah, err := hstring(mirrorAUMID)
	if err != nil {
		return err
	}
	defer deleteHstring(ah)
	var list uintptr
	if err = mirrorHR("History.GetHistoryWithId", comCall(h2, 7, ah, ptr(&list))); err != nil {
		return err
	}
	if list == 0 {
		return mirrorMissing("History.GetHistoryWithId")
	}
	defer comRelease(list)
	var count uint32
	if err = mirrorHR("HistoryList.get_Size", comCall(list, 7, ptr(&count))); err != nil {
		return err
	}
	var remove []string
	more := false
	getString := func(obj uintptr, slot int) (string, error) {
		var h uintptr
		if e := mirrorHR(fmt.Sprintf("HistoryToast.get_String.%d", slot), comCall(obj, slot, ptr(&h))); e != nil {
			return "", e
		}
		defer deleteHstring(h)
		var length uint32
		raw := call(combase, "WindowsGetStringRawBuffer", h, ptr(&length))
		if length == 0 {
			return "", nil
		}
		if raw == 0 || length > 64 {
			return "", mirrorMissing("HistoryToast.get_String")
		}
		return windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(raw)), int(length))), nil
	}
	// A normal successful pass is small; bound stale removals per pass.
	for i := uint32(0); i < min(count, 1000); i++ {
		var toast uintptr
		if e := mirrorHR("HistoryList.GetAt", comCall(list, 6, uintptr(i), ptr(&toast))); e != nil {
			return e
		}
		if toast == 0 {
			return mirrorMissing("HistoryList.GetAt")
		}
		t2, e := comQuery(toast, "9dfb9fd1-143a-490e-90bf-b9fba7132de7")
		comRelease(toast)
		if e != nil {
			return e
		}
		group, ge := getString(t2, 9)
		tag, te := getString(t2, 7)
		comRelease(t2)
		if ge != nil {
			return ge
		}
		if te != nil {
			return te
		}
		if mirrorStaleTag(h, group, tag) {
			if len(remove) == mirrorCleanupBatch {
				more = true
				break
			}
			remove = append(remove, tag)
		}
	}
	for _, tag := range remove {
		if e := mirrorRemove(tag); e != nil {
			err = e
		}
	}
	if err == nil && (more || count > 1000) {
		return errMirrorReconcileMore
	}
	return err
}
