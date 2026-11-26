//go:build windows

package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows shows an app's notification-area balloon as a toast. MyGo's
// balloons carry the NIIF_USER flag, which puts the tray icon in the body as
// a large picture beside the app's own in the header; Carrel's carry none.
// A message-only window on a thread of its own owns their icons and hears
// their clicks.

var (
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	user32               = windows.NewLazySystemDLL("user32.dll")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procSHChangeNotify   = shell32.NewProc("SHChangeNotify")
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostMessage      = user32.NewProc("PostMessageW")
	procLoadIcon         = user32.NewProc("LoadIconW")
	procLoadImage        = user32.NewProc("LoadImageW")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetModuleHandleW = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procUnregisterClass  = user32.NewProc("UnregisterClassW")
)

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     uintptr
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

const (
	nimAdd, nimModify, nimDelete = 0, 1, 2
	nifMessage, nifIcon, nifInfo = 0x01, 0x02, 0x10
	niifNone                     = 0x00

	wmUser              = 0x0400
	wmApp               = 0x8000
	wmTrayCallback      = wmApp + 1
	wmWake              = wmApp + 2
	ninBalloonTimeout   = wmUser + 4
	ninBalloonUserClick = wmUser + 5
	hwndMessage         = ^uintptr(2) // HWND_MESSAGE, -3

	// balloonLinger is how long an icon stays for a toast that parks in
	// the notification center, which never says it is done.
	balloonLinger = 6 * time.Minute
)

// balloons shows the toasts; one serves the app.
type balloons struct {
	once    sync.Once
	hwnd    uintptr
	err     error
	jobs    chan func()
	onClick func(id string)
	// shown maps an icon's number to its notification's ID, and back.
	shown      map[uint32]string
	ids        map[string]uint32
	icon       uintptr
	done       chan struct{}
	expires    map[uint32]*time.Timer
	generation map[uint32]uint64
	serial     uint64
}

var appBalloons = &balloons{}

// start makes the window and its thread, once.
func (b *balloons) start() error {
	b.once.Do(func() {
		b.jobs = make(chan func(), 16)
		b.done = make(chan struct{})
		b.shown, b.ids = map[uint32]string{}, map[string]uint32{}
		b.expires, b.generation = map[uint32]*time.Timer{}, map[uint32]uint64{}
		ready := make(chan error, 1)
		go b.loop(ready)
		b.err = <-ready
	})
	return b.err
}

func (b *balloons) loop(ready chan<- error) {
	runtime.LockOSThread()
	defer close(b.done)
	instance, _, _ := procGetModuleHandleW.Call(0)
	// The app's small icon from its resources, as the notification area
	// and a toast's header show it: the one drawn for that size, where
	// LoadIcon's large one would be scaled down.
	const imageIcon, smCxSmIcon, smCySmIcon = 1, 49, 50
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	b.icon, _, _ = procLoadImage.Call(instance, 1, imageIcon, cx, cy, 0)
	if b.icon != 0 {
		defer procDestroyIcon.Call(b.icon)
	}
	if b.icon == 0 {
		b.icon, _, _ = procLoadIcon.Call(instance, 1)
	}
	if b.icon == 0 {
		b.icon, _, _ = procLoadIcon.Call(0, 32512) // IDI_APPLICATION
	}
	name, _ := windows.UTF16PtrFromString("CarrelNotifications")
	wc := wndClassEx{WndProc: windows.NewCallback(b.wndProc), Instance: instance, ClassName: name}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- err
		return
	}
	defer procUnregisterClass.Call(uintptr(unsafe.Pointer(name)), instance)
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
	if hwnd == 0 {
		ready <- err
		return
	}
	b.hwnd = hwnd
	defer procDestroyWindow.Call(hwnd)
	defer func() {
		for id := range b.shown {
			b.remove(id)
		}
	}()
	ready <- nil
	var m winMsg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (b *balloons) wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmWake:
		for {
			select {
			case job := <-b.jobs:
				job()
			default:
				return 0
			}
		}
	case wmTrayCallback:
		// Without NOTIFYICON_VERSION_4, wparam is the icon's number and
		// lparam the event.
		id := uint32(wparam)
		switch uint32(lparam) & 0xffff {
		case ninBalloonUserClick:
			n := b.shown[id]
			b.remove(id)
			if n != "" && b.onClick != nil {
				b.onClick(n)
			}
		case ninBalloonTimeout:
			b.remove(id)
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return r
}

// do runs job on the window's thread.
func (b *balloons) do(job func()) {
	select {
	case <-b.done:
		return
	case b.jobs <- job:
		procPostMessage.Call(b.hwnd, wmWake, 0, 0)
	}
}

func shutdownNotifications() {
	b := appBalloons
	if b.done == nil {
		return
	}
	b.do(func() { procPostQuitMessage.Call(0) })
	<-b.done
}

func (b *balloons) data(id uint32) notifyIconData {
	d := notifyIconData{Wnd: b.hwnd, ID: id}
	d.Size = uint32(unsafe.Sizeof(d))
	return d
}

func (b *balloons) remove(id uint32) {
	if timer := b.expires[id]; timer != nil {
		timer.Stop()
		delete(b.expires, id)
	}
	delete(b.generation, id)
	if n, ok := b.shown[id]; ok {
		delete(b.shown, id)
		if b.ids[n] == id {
			delete(b.ids, n)
		}
		d := b.data(id)
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	}
}

// show puts up a toast under an ID: one shown again replaces the one before.
func (b *balloons) show(id, title, body string, onClick func(string), done func(error)) {
	if err := b.start(); err != nil {
		done(err)
		return
	}
	b.do(func() {
		b.onClick = onClick
		if old, ok := b.ids[id]; ok {
			b.remove(old)
		}
		// The lowest free number: Windows names a balloon's sender by its
		// icon, and keeps settings for each name it saw.
		n := uint32(1)
		for _, used := b.shown[n]; used; _, used = b.shown[n] {
			n++
		}
		d := b.data(n)
		d.Flags, d.CallbackMessage, d.Icon = nifMessage|nifIcon, wmTrayCallback, b.icon
		if r, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&d))); r == 0 {
			done(err)
			return
		}
		b.shown[n], b.ids[id] = id, n
		d.Flags |= nifInfo
		copyUTF16(d.InfoTitle[:], title)
		copyUTF16(d.Info[:], body)
		d.InfoFlags = niifNone
		if r, _, err := procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&d))); r == 0 {
			b.remove(n)
			done(err)
			return
		}
		b.serial++
		generation := b.serial
		b.generation[n] = generation
		b.expires[n] = time.AfterFunc(balloonLinger, func() { b.do(func() { b.expire(n, generation) }) })
		done(nil)
	})
}

func (b *balloons) expire(id uint32, generation uint64) {
	if b.generation[id] == generation {
		b.remove(id)
	}
}

// copyUTF16 copies s into a fixed field, cut to fit with its NUL.
func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
		u[len(u)-1] = 0
	}
	copy(dst, u)
}

// desktopNotification shows a toast whose click reveals the terminal, and
// MyGo's when Carrel's own cannot show.
func (a *App) desktopNotification(id, title, body string) {
	appBalloons.show(id, title, body, func(n string) {
		a.post(func() { a.revealNotification(n) })
	}, func(err error) {
		if err != nil {
			a.post(func() { a.mygoNotification(id, title, body) })
		}
	})
}

// refreshShellIcon has Explorer read the app's icon again when the
// executable changed since the last start: an update keeps the path, and
// the shell's icon cache, which toasts take their header from, would
// keep the old icon.
func refreshShellIcon(data string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	st, err := os.Stat(exe)
	if err != nil {
		return
	}
	stamp := exe + "\n" + strconv.FormatInt(st.Size(), 10) + "\n" + strconv.FormatInt(st.ModTime().UnixNano(), 10)
	file := filepath.Join(data, "shell-icon")
	if old, err := os.ReadFile(file); err == nil && string(old) == stamp {
		return
	}
	if p, err := windows.UTF16PtrFromString(exe); err == nil {
		const shcneUpdateItem, shcnfPathW = 0x00002000, 0x0005
		procSHChangeNotify.Call(shcneUpdateItem, shcnfPathW, uintptr(unsafe.Pointer(p)), 0)
	}
	const shcneAssocChanged, shcnfIDList = 0x08000000, 0x0000
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
	forgetToastIcons("Carrel")
	_ = os.WriteFile(file, []byte(stamp), 0o600)
}

// forgetToastIcons deletes the pictures Windows keeps of the icons of the
// app's toasts. Windows names the sender of a notification-area toast after
// the executable's path, and draws the toast's header from a picture of its
// icon saved under HKCU\Software\Classes\AppUserModelId the first time, which
// it never saves again: an update keeps the path, and its toasts would keep
// the old icon. Without the picture, the next toast saves the icon anew.
// name is the executable's description, as the keys name the app.
func forgetToastIcons(name string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	defer k.Close()
	ids, _ := k.ReadSubKeyNames(-1)
	for _, id := range ids {
		if !strings.HasPrefix(id, "NotifyIconGeneratedAumid_") {
			continue
		}
		sub, err := registry.OpenKey(k, id, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		shown, _, _ := sub.GetStringValue("DisplayName")
		picture, _, _ := sub.GetStringValue("IconUri")
		sub.Close()
		// Only the picture Windows made for this key.
		if shown == name && strings.EqualFold(filepath.Base(picture), id+".png") {
			_ = os.Remove(picture)
		}
	}
}
