//go:build windows

// KeyboardSwap: select text typed on the wrong layout (English <-> Hebrew),
// press Ctrl+Alt+Space, and the selection is replaced with the converted text.
package main

import (
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/mattkup1/keyboard-swap/layout"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	pRegisterHotKey      = user32.NewProc("RegisterHotKey")
	pGetMessage          = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pRegisterClassEx     = user32.NewProc("RegisterClassExW")
	pCreateWindowEx      = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pSendInput           = user32.NewProc("SendInput")
	pGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	pOpenClipboard       = user32.NewProc("OpenClipboard")
	pCloseClipboard      = user32.NewProc("CloseClipboard")
	pEmptyClipboard      = user32.NewProc("EmptyClipboard")
	pGetClipboardData    = user32.NewProc("GetClipboardData")
	pSetClipboardData    = user32.NewProc("SetClipboardData")
	pClipboardSeq        = user32.NewProc("GetClipboardSequenceNumber")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pLoadIcon            = user32.NewProc("LoadIconW")
	pLoadCursor          = user32.NewProc("LoadCursorW")
	pMessageBox          = user32.NewProc("MessageBoxW")
	pGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	pGlobalLock          = kernel32.NewProc("GlobalLock")
	pGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	pGetModuleHandle     = kernel32.NewProc("GetModuleHandleW")
	pShellNotifyIcon     = shell32.NewProc("Shell_NotifyIconW")
)

const (
	modAlt, modControl, modNoRepeat   = 0x1, 0x2, 0x4000
	vkSpace, vkControl, vkMenu        = 0x20, 0x11, 0x12
	vkShift, vkLWin, vkRWin, vkC, vkV = 0x10, 0x5B, 0x5C, 0x43, 0x56

	wmDestroy, wmCommand, wmHotkey = 0x0002, 0x0111, 0x0312
	wmUser                         = 0x0400
	wmTray                         = wmUser + 1
	wmRButtonUp                    = 0x0205
	wmLButtonUp                    = 0x0202

	nimAdd, nimDelete           = 0, 2
	nifMessage, nifIcon, nifTip = 0x1, 0x2, 0x4

	cfUnicodeText = 13
	gmemMoveable  = 0x2
	idExit        = 1001
)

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

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconData struct {
	Size             uint32
	Hwnd             uintptr
	ID               uint32
	Flags            uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GuidItem         [16]byte
	BalloonIcon      uintptr
}

type keybdInput struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type input struct {
	Type uint32
	_    uint32
	Ki   keybdInput
	_    [8]byte
}

func utf16Ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func keyEvent(vk uint16, up bool) input {
	in := input{Type: 1}
	in.Ki.Vk = vk
	if up {
		in.Ki.Flags = 0x2
	}
	return in
}

func sendKeys(ins ...input) {
	pSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

func ctrlCombo(vk uint16) {
	sendKeys(keyEvent(vkControl, false), keyEvent(vk, false), keyEvent(vk, true), keyEvent(vkControl, true))
}

func waitModifiersReleased() {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		down := false
		for _, vk := range []uintptr{vkControl, vkMenu, vkShift, vkLWin, vkRWin, uintptr(hotkeyVK)} {
			if s, _, _ := pGetAsyncKeyState.Call(vk); s&0x8000 != 0 {
				down = true
			}
		}
		if !down {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func openClipboard() bool {
	for i := 0; i < 20; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func getClipboard() (string, bool) {
	if !openClipboard() {
		return "", false
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return "", false
	}
	defer pGlobalUnlock.Call(h)
	var u []uint16
	for i := uintptr(0); ; i += 2 {
		c := *(*uint16)(unsafe.Pointer(p + i))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u)), true
}

func setClipboard(s string) bool {
	if !openClipboard() {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	u := utf16.Encode([]rune(s + "\x00"))
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return false
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	pGlobalUnlock.Call(h)
	r, _, _ := pSetClipboardData.Call(cfUnicodeText, h)
	return r != 0
}

var busy = make(chan struct{}, 1)

func swapSelection() {
	select {
	case busy <- struct{}{}:
		defer func() { <-busy }()
	default:
		return
	}
	waitModifiersReleased()

	orig, hadText := getClipboard()
	before, _, _ := pClipboardSeq.Call()
	ctrlCombo(vkC)

	changed := false
	for i := 0; i < 40; i++ {
		time.Sleep(15 * time.Millisecond)
		if now, _, _ := pClipboardSeq.Call(); now != before {
			changed = true
			break
		}
	}
	if !changed {
		return // nothing was selected
	}
	sel, ok := getClipboard()
	if !ok || sel == "" {
		return
	}
	if !setClipboard(layout.Convert(sel)) {
		return
	}
	ctrlCombo(vkV)
	time.Sleep(250 * time.Millisecond)
	if hadText {
		setClipboard(orig)
	}
}

type hotkey struct {
	mods uint
	vk   uint
	name string
}

var (
	hotkeyVK   uint
	hotkeyName string
)

// Tried in order. A -hotkey flag (e.g. ctrl+alt+j) is tried first.
var defaultHotkeys = []hotkey{
	{modControl | modAlt, vkSpace, "Ctrl+Alt+Space"},
	{modControl | modAlt, 'K', "Ctrl+Alt+K"},
	{modControl | modAlt, 'H', "Ctrl+Alt+H"},
	{modControl | modAlt | 0x4, 'K', "Ctrl+Alt+Shift+K"},
}

func parseHotkey(s string) (hotkey, bool) {
	h := hotkey{}
	var names []string
	for _, part := range strings.Split(strings.ToLower(s), "+") {
		switch part = strings.TrimSpace(part); part {
		case "ctrl", "control":
			h.mods |= modControl
			names = append(names, "Ctrl")
		case "alt":
			h.mods |= modAlt
			names = append(names, "Alt")
		case "shift":
			h.mods |= 0x4
			names = append(names, "Shift")
		case "win":
			h.mods |= 0x8
			names = append(names, "Win")
		case "space":
			h.vk = vkSpace
			names = append(names, "Space")
		default:
			if len(part) == 1 && (part[0] >= 'a' && part[0] <= 'z' || part[0] >= '0' && part[0] <= '9') {
				h.vk = uint(strings.ToUpper(part)[0])
				names = append(names, strings.ToUpper(part))
			} else {
				return h, false
			}
		}
	}
	h.name = strings.Join(names, "+")
	return h, h.vk != 0 && h.mods != 0
}

func candidates() []hotkey {
	list := defaultHotkeys
	for i, a := range os.Args {
		if (a == "-hotkey" || a == "--hotkey") && i+1 < len(os.Args) {
			if h, ok := parseHotkey(os.Args[i+1]); ok {
				list = append([]hotkey{h}, list...)
			}
		}
	}
	return list
}

func candidateNames() (n []string) {
	for _, h := range candidates() {
		n = append(n, h.name)
	}
	return
}

func registerHotkey(hwnd uintptr) bool {
	for _, h := range candidates() {
		if r, _, _ := pRegisterHotKey.Call(hwnd, 1, uintptr(h.mods|modNoRepeat), uintptr(h.vk)); r != 0 {
			hotkeyVK, hotkeyName = h.vk, h.name
			return true
		}
	}
	return false
}

func fail(text string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(unsafe.Pointer(utf16Ptr("KeyboardSwap"))), 0x10)
}

func wndProc(hwnd, m, wp, lp uintptr) uintptr {
	switch uint32(m) {
	case wmHotkey:
		go swapSelection()
		return 0
	case wmTray:
		if uint32(lp) == wmRButtonUp || uint32(lp) == wmLButtonUp {
			menu, _, _ := pCreatePopupMenu.Call()
			pAppendMenu.Call(menu, 0x1|0x2, 0, uintptr(unsafe.Pointer(utf16Ptr(hotkeyName+": swap selection"))))
			pAppendMenu.Call(menu, 0, idExit, uintptr(unsafe.Pointer(utf16Ptr("Exit"))))
			var pt point
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
			pSetForegroundWindow.Call(hwnd)
			pTrackPopupMenu.Call(menu, 0, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
		}
		return 0
	case wmCommand:
		if wp&0xFFFF == idExit {
			pPostQuitMessage.Call(0)
		}
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wp, lp)
	return r
}

func main() {
	runtime.LockOSThread()

	pCreateMutex := kernel32.NewProc("CreateMutexW")
	pGetLastError := kernel32.NewProc("GetLastError")
	pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(utf16Ptr("KeyboardSwapSingleInstance"))))
	if e, _, _ := pGetLastError.Call(); e == 183 { // ERROR_ALREADY_EXISTS
		fail("KeyboardSwap is already running (check the system tray).")
		return
	}

	hInst, _, _ := pGetModuleHandle.Call(0)
	className := utf16Ptr("KeyboardSwapWnd")
	icon, _, _ := pLoadIcon.Call(0, 32512) // IDI_APPLICATION
	cursor, _, _ := pLoadCursor.Call(0, 32512)
	wc := wndClassEx{
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  hInst,
		Icon:      icon,
		Cursor:    cursor,
		ClassName: className,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(utf16Ptr("KeyboardSwap"))), 0, 0, 0, 0, 0, 0, 0, hInst, 0)

	if hwnd == 0 {
		fail("Could not create the hidden window.")
		return
	}
	if !registerHotkey(hwnd) {
		fail("Could not register any hotkey (tried " + strings.Join(candidateNames(), ", ") + ").\n\n" +
			"Another program is using them. Start with a custom one, e.g.:\nKeyboardSwap.exe -hotkey ctrl+alt+j")
		return
	}

	nid := notifyIconData{Hwnd: hwnd, ID: 1, Flags: nifMessage | nifIcon | nifTip, CallbackMessage: wmTray, Icon: icon}
	nid.Size = uint32(unsafe.Sizeof(nid))
	copy(nid.Tip[:], utf16.Encode([]rune("KeyboardSwap - "+hotkeyName)))
	pShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))

	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
