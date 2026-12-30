package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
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
	return out, hrError(r)
}
func hstring(s string) (uintptr, error) {
	a, err := windows.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var h uintptr
	r := call(combase, "WindowsCreateString", ptr(&a[0]), len(a)-1, ptr(&h))
	return h, hrError(r)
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
	if out == 0 {
		return 0, fmt.Errorf("activation factory unavailable: 0x%08x", uint32(r))
	}
	return out, hrError(r)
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
	if r := call(combase, "RoActivateInstance", s, ptr(&doc)); hrError(r) != nil || doc == 0 {
		return fmt.Errorf("XML activation failed: %x", r)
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
	if err = hrError(comCall(dio, 6, x)); err != nil {
		return err
	}
	f, err := winrtFactory("Windows.UI.Notifications.ToastNotification", "04124b20-82c6-4229-b109-fd9ed4662b53")
	if err != nil {
		return err
	}
	defer comRelease(f)
	var toast uintptr
	if err = hrError(comCall(f, 6, doc, ptr(&toast))); err != nil {
		return err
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
	if err = hrError(comCall(t2, 6, th)); err != nil {
		return err
	}
	if err = hrError(comCall(t2, 8, gh)); err != nil {
		return err
	}
	// Do not show if suppression fails: never fall back to a second banner.
	if err = hrError(comCall(t2, 10, 1)); err != nil {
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
	if err = hrError(comCall(manager, 7, ah, ptr(&notifier))); err != nil {
		return err
	}
	defer comRelease(notifier)
	var setting int32
	if err = hrError(comCall(notifier, 8, ptr(&setting))); err != nil {
		return err
	}
	if setting != 0 {
		return fmt.Errorf("Windows notification setting: %d", setting)
	}
	return hrError(comCall(notifier, 6, toast))
}
func mirrorHistory() (uintptr, error) {
	manager, err := winrtFactory(mirrorManagerClass, "7ab93c52-0e48-4750-ba9d-1a4113981847")
	if err != nil {
		return 0, err
	}
	defer comRelease(manager)
	var h uintptr
	err = hrError(comCall(manager, 6, ptr(&h)))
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
	return hrError(comCall(h, 8, th, gh, ah))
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
	return hrError(comCall(h, 7, gh, ah))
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
	if err != nil {
		return err
	}
	err = key.SetStringValue("", `"`+exe+`" -Embedding`)
	key.Close()
	if err != nil {
		return err
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return errors.New("APPDATA missing")
	}
	dir := filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	cls := guid("00021401-0000-0000-c000-000000000046")
	iid := guid("000214f9-0000-0000-c000-000000000046")
	var link uintptr
	if err = hrError(call(ole32, "CoCreateInstance", ptr(&cls), 0, 1, ptr(&iid), ptr(&link))); err != nil {
		return err
	}
	defer comRelease(link)
	if err = hrError(comCall(link, 20, ptr(utf16(exe)))); err != nil {
		return err
	}
	if err = hrError(comCall(link, 9, ptr(utf16(filepath.Dir(exe))))); err != nil {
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
	if err = hrError(comCall(props, 6, ptr(&pk), ptr(&pv))); err != nil {
		return err
	}
	runtime.KeepAlive(appID)
	activator := guid(mirrorCLSID)
	pk.PID = 26
	pv = propVariant{VT: 72, Val: pinPointer(ptr(&activator))}
	if err = hrError(comCall(props, 6, ptr(&pk), ptr(&pv))); err != nil {
		return err
	}
	runtime.KeepAlive(&activator)
	if err = hrError(comCall(props, 7)); err != nil {
		return err
	}
	persist, err := comQuery(link, "0000010b-0000-0000-c000-000000000046")
	if err != nil {
		return err
	}
	defer comRelease(persist)
	return hrError(comCall(persist, 6, ptr(utf16(filepath.Join(dir, "DeskPing.lnk"))), 1))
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
	call(shell, "SetCurrentProcessExplicitAppUserModelID", ptr(utf16(mirrorAUMID)))
	if err := registerMirrorShortcut(exe); err != nil {
		return 0, err
	}
	factoryVT = [5]uintptr{syscall.NewCallback(mirrorQuery), syscall.NewCallback(mirrorAddRef), syscall.NewCallback(mirrorRelease), syscall.NewCallback(mirrorCreate), syscall.NewCallback(mirrorLock)}
	activatorVT = [5]uintptr{syscall.NewCallback(mirrorQuery), syscall.NewCallback(mirrorAddRef), syscall.NewCallback(mirrorRelease), syscall.NewCallback(mirrorActivate)}
	factoryObj = uintptr(unsafe.Pointer(&factoryVT[0]))
	activatorObj = uintptr(unsafe.Pointer(&activatorVT[0]))
	cls := guid(mirrorCLSID)
	var cookie uint32
	err := hrError(call(ole32, "CoRegisterClassObject", ptr(&cls), ptr(&factoryObj), 4, 1, ptr(&cookie)))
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
	t.center.selected = item.Notice.ID
	if t.showCenter() && item.Notice.URL == "" {
		t.markRead(item.Notice.ID)
		t.closeNoticeCard(item.Notice.ID)
	}
}

func (t *tray) revokeMirror() {
	if t.mirrorCookie != 0 {
		call(ole32, "CoRevokeClassObject", t.mirrorCookie)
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
	if err = hrError(comCall(h2, 7, ah, ptr(&list))); err != nil {
		return err
	}
	defer comRelease(list)
	var count uint32
	if err = hrError(comCall(list, 7, ptr(&count))); err != nil {
		return err
	}
	var remove []string
	getString := func(obj uintptr, slot int) string {
		var h uintptr
		if hrError(comCall(obj, slot, ptr(&h))) != nil {
			return ""
		}
		defer deleteHstring(h)
		var length uint32
		raw := call(combase, "WindowsGetStringRawBuffer", h, ptr(&length))
		if raw == 0 || length > 64 {
			return ""
		}
		return windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(raw)), int(length)))
	}
	for i := uint32(0); i < min(count, 1000); i++ {
		var toast uintptr
		if hrError(comCall(list, 6, uintptr(i), ptr(&toast))) != nil {
			continue
		}
		t2, e := comQuery(toast, "9dfb9fd1-143a-490e-90bf-b9fba7132de7")
		comRelease(toast)
		if e != nil {
			continue
		}
		group, tag := getString(t2, 9), getString(t2, 7)
		comRelease(t2)
		if group != mirrorGroup || !validMirrorTag(tag) {
			continue
		}
		if idx := h.mirrorIndex(tag); idx < 0 || h[idx].Read {
			remove = append(remove, tag)
		}
	}
	for _, tag := range remove {
		if e := mirrorRemove(tag); e != nil {
			err = e
		}
	}
	return err
}
