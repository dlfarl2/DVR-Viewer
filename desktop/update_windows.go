package main

// Windows: the update is the release's installer. A copy of this program in the temporary
// folder waits for the app to quit, runs the installer silently (Windows asks for
// permission, as for any install) and starts the updated app. The copy is needed because
// the installer replaces DVRViewer.exe.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const updateFileKind = "windows"

const updaterFlag = "--apply-update"

func canInstallUpdates() bool { return true }

func installUpdate(setup string, quit func()) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// Remove updater copies left by earlier updates.
	if old, _ := filepath.Glob(filepath.Join(os.TempDir(), "DVRViewer-updater-*.exe")); len(old) > 0 {
		for _, f := range old {
			os.Remove(f)
		}
	}
	updater := filepath.Join(os.TempDir(), fmt.Sprintf("DVRViewer-updater-%d.exe", os.Getpid()))
	if err := copyFile(exe, updater); err != nil {
		return fmt.Errorf("couldn't prepare the update: %w", err)
	}
	cmd := exec.Command(updater, updaterFlag, setup, strconv.Itoa(os.Getpid()), exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := cmd.Start(); err != nil {
		return err
	}
	go quit()
	return nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

// runUpdater handles "--apply-update <setup.exe> <app pid> <app exe>".
func runUpdater() bool {
	if len(os.Args) != 5 || os.Args[1] != updaterFlag {
		return false
	}
	setup, appExe := os.Args[2], os.Args[4]
	if pid, err := strconv.Atoi(os.Args[3]); err == nil {
		if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid)); err == nil {
			windows.WaitForSingleObject(h, 30000)
			windows.CloseHandle(h)
		}
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(setup)
	par, _ := windows.UTF16PtrFromString("/S")
	sei := shellExecuteInfo{fMask: seeMaskNoCloseProcess | seeMaskNoAsync, lpVerb: verb, lpFile: file,
		lpParameters: par, nShow: windows.SW_SHOWNORMAL}
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	ok := false
	if r, _, _ := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei))); r != 0 {
		windows.WaitForSingleObject(sei.hProcess, windows.INFINITE)
		var code uint32
		windows.GetExitCodeProcess(sei.hProcess, &code)
		windows.CloseHandle(sei.hProcess)
		ok = code == 0
	}
	if !ok {
		msg, _ := windows.UTF16PtrFromString(tr("The DVR Viewer update wasn't installed (permission was declined or the installer failed). DVR Viewer is unchanged; you can try again later."))
		title, _ := windows.UTF16PtrFromString("DVR Viewer")
		windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONWARNING)
	}
	os.RemoveAll(filepath.Dir(setup))
	exec.Command(appExe).Start()
	os.Exit(0)
	return true
}
