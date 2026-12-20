//go:build windows

package main

// Wails takes the window full screen on Windows by dropping its border and stretching it
// over the monitor, but leaves the menu bar (File, Edit) attached across the top. The menu
// is taken off the window while it's full screen and put back afterwards.

import (
	"os"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetMenu                  = user32.NewProc("GetMenu")
	procSetMenu                  = user32.NewProc("SetMenu")
	procDrawMenuBar              = user32.NewProc("DrawMenuBar")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
)

var menuBar struct {
	sync.Mutex
	hwnd, hmenu uintptr // the window and its menu, while the menu is off it
}

// mainWindow finds this program's visible top-level window that has a menu.
func mainWindow() uintptr {
	pid := uint32(os.Getpid())
	var found uintptr
	cb := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		var p uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		if p != pid {
			return 1
		}
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			return 1
		}
		if m, _, _ := procGetMenu.Call(hwnd); m == 0 {
			return 1
		}
		found = hwnd
		return 0 // stop
	})
	procEnumWindows.Call(cb, 0)
	return found
}

// showMenuBar takes the menu bar off the main window (false) or puts it back (true).
func showMenuBar(show bool) {
	menuBar.Lock()
	defer menuBar.Unlock()
	if !show {
		if menuBar.hmenu != 0 {
			return // already off
		}
		hwnd := mainWindow()
		if hwnd == 0 {
			return
		}
		m, _, _ := procGetMenu.Call(hwnd)
		procSetMenu.Call(hwnd, 0) // keeps the menu itself, which is put back later
		menuBar.hwnd, menuBar.hmenu = hwnd, m
		return
	}
	if menuBar.hmenu == 0 {
		return
	}
	procSetMenu.Call(menuBar.hwnd, menuBar.hmenu)
	procDrawMenuBar.Call(menuBar.hwnd)
	// Have the window work out its frame again so the page fits below the menu.
	const swpNoSize, swpNoMove, swpNoZOrder, swpNoOwnerZOrder, swpFrameChanged = 0x1, 0x2, 0x4, 0x200, 0x20
	procSetWindowPos.Call(menuBar.hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged)
	menuBar.hwnd, menuBar.hmenu = 0, 0
}

// ---------- menu titles in the app's language ----------

var (
	procGetMenuItemCount = user32.NewProc("GetMenuItemCount")
	procGetMenuItemInfoW = user32.NewProc("GetMenuItemInfoW")
	procSetMenuItemInfoW = user32.NewProc("SetMenuItemInfoW")
)

// MENUITEMINFOW
type menuItemInfo struct {
	cbSize        uint32
	fMask         uint32
	fType         uint32
	fState        uint32
	wID           uint32
	hSubMenu      uintptr
	hbmpChecked   uintptr
	hbmpUnchecked uintptr
	dwItemData    uintptr
	dwTypeData    *uint16
	cch           uint32
	hbmpItem      uintptr
}

const (
	miimSubmenu   = 0x4
	miimString    = 0x40
	miimFType     = 0x100
	mftSeparator  = 0x800
	byPosition    = 1
	maxMenuLength = 512
)

// relabelMenus changes the main window's menu titles that are keys of m to their values.
// An item's shortcut ("Open…\tCtrl+O") is kept.
func relabelMenus(m map[string]string) {
	menuBar.Lock()
	hwnd, h := menuBar.hwnd, menuBar.hmenu // the menu is off the window in full screen
	menuBar.Unlock()
	if h == 0 {
		if hwnd = mainWindow(); hwnd == 0 {
			return
		}
		h, _, _ = procGetMenu.Call(hwnd)
	}
	relabelHMenu(h, m, 0)
	procDrawMenuBar.Call(hwnd)
}

func relabelHMenu(h uintptr, m map[string]string, depth int) {
	if h == 0 || depth > 4 {
		return
	}
	n, _, _ := procGetMenuItemCount.Call(h)
	for i := 0; i < int(int32(n)); i++ {
		buf := make([]uint16, maxMenuLength)
		mi := menuItemInfo{fMask: miimString | miimSubmenu | miimFType, dwTypeData: &buf[0], cch: maxMenuLength - 1}
		mi.cbSize = uint32(unsafe.Sizeof(mi))
		if r, _, _ := procGetMenuItemInfoW.Call(h, uintptr(i), byPosition, uintptr(unsafe.Pointer(&mi))); r == 0 {
			continue
		}
		if mi.fType&mftSeparator == 0 {
			text := windows.UTF16ToString(buf)
			label, keys, hasKeys := strings.Cut(text, "\t")
			if t, ok := m[label]; ok && t != label {
				if hasKeys {
					t += "\t" + keys
				}
				p, err := windows.UTF16PtrFromString(t)
				if err == nil {
					set := menuItemInfo{fMask: miimString, dwTypeData: p}
					set.cbSize = uint32(unsafe.Sizeof(set))
					procSetMenuItemInfoW.Call(h, uintptr(i), byPosition, uintptr(unsafe.Pointer(&set)))
				}
			}
		}
		relabelHMenu(mi.hSubMenu, m, depth+1)
	}
}
