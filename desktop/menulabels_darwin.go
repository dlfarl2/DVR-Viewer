//go:build darwin

package main

// Menu titles in the app's language. Wails builds the Mac's menus (the app menu, Edit,
// Window) with English titles; they're retitled here, which keeps what each item does.

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

static void relabelMenu(NSMenu *menu, NSDictionary *map, int depth) {
	if (menu == nil || depth > 8) return;
	for (NSMenuItem *item in [menu itemArray]) {
		NSString *t = [map objectForKey:[item title]];
		if (t != nil) [item setTitle:t];
		NSMenu *sub = [item submenu];
		if (sub != nil) {
			NSString *st = [map objectForKey:[sub title]];
			if (st != nil) [sub setTitle:st];
			relabelMenu(sub, map, depth + 1);
		}
	}
}

// from and to are n UTF-8 strings each; they're copied, so the caller can free them.
static void dvrRelabelMenus(char **from, char **to, int n) {
	@autoreleasepool {
		NSMutableDictionary *map = [[NSMutableDictionary alloc] initWithCapacity:n];
		for (int i = 0; i < n; i++) {
			NSString *f = [NSString stringWithUTF8String:from[i]];
			NSString *t = [NSString stringWithUTF8String:to[i]];
			if (f != nil && t != nil) [map setObject:t forKey:f];
		}
		// AppKit may only be used on the main thread.
		dispatch_async(dispatch_get_main_queue(), ^{
			relabelMenu([NSApp mainMenu], map, 0);
			[map release];
		});
	}
}
*/
import "C"

import "unsafe"

// relabelMenus changes the menu titles that are keys of m to their values.
func relabelMenus(m map[string]string) {
	n := len(m)
	if n == 0 {
		return
	}
	from := C.malloc(C.size_t(n) * C.size_t(unsafe.Sizeof(uintptr(0))))
	to := C.malloc(C.size_t(n) * C.size_t(unsafe.Sizeof(uintptr(0))))
	defer C.free(from)
	defer C.free(to)
	f := unsafe.Slice((**C.char)(from), n)
	t := unsafe.Slice((**C.char)(to), n)
	i := 0
	for k, v := range m {
		f[i], t[i] = C.CString(k), C.CString(v)
		i++
	}
	C.dvrRelabelMenus((**C.char)(from), (**C.char)(to), C.int(n))
	for j := 0; j < n; j++ {
		C.free(unsafe.Pointer(f[j]))
		C.free(unsafe.Pointer(t[j]))
	}
}
