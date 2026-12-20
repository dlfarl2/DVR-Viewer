package main

// Reading the SD card on Windows without running the whole app as administrator: when
// the card is needed, a second copy of the app is started with administrator rights
// (Windows asks "Do you want to allow this app to make changes?"). That copy finds the
// card, opens it read-only, hands the open disk to the app (DuplicateHandle) and exits
// at once. Its exit code carries the handle value, since an elevated process can't be
// given a pipe by an ordinary one.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/dlfarl2/dvr-viewer/dvr"
	"golang.org/x/sys/windows"
)

const isMac = false

const helperFlag = "--open-card"

// Helper exit codes that are not handles (handle values are multiples of 4).
const (
	exitNoCard  = 1
	exitBadArgs = 2
	exitDupFail = 3
	exitOpen    = 5
)

var errCancelled = errors.New("the card wasn't opened because Windows' permission request was declined. Press Search to try again")

// runHelper handles "--open-card <app pid> [disk path]" in the elevated copy. It returns
// false when the program was not started as the helper.
func runHelper() bool {
	if len(os.Args) < 3 || os.Args[1] != helperFlag {
		return false
	}
	pid, err := strconv.Atoi(os.Args[2])
	if err != nil {
		os.Exit(exitBadArgs)
	}
	var paths []string
	if len(os.Args) > 3 {
		if !strings.HasPrefix(os.Args[3], `\\.\`) {
			os.Exit(exitBadArgs) // disks only, not files
		}
		paths = []string{os.Args[3]}
	} else {
		for i := 0; i < 32; i++ {
			paths = append(paths, fmt.Sprintf(`\\.\PhysicalDrive%d`, i))
		}
	}
	app, err := windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(pid))
	if err != nil {
		os.Exit(exitBadArgs)
	}
	code := exitNoCard
	for i, p := range paths {
		name, _ := windows.UTF16PtrFromString(p)
		h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
			nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			if len(paths) == 1 {
				code = exitOpen
			}
			continue
		}
		f := os.NewFile(uintptr(h), p)
		// Only a disk that holds a DVR card is handed back, even when one is named: the
		// permission was asked for to read the card, not any disk.
		if ok, _ := dvr.IsTeswell(f); !ok {
			f.Close()
			if len(paths) == 1 {
				code = exitNoCard
			}
			continue
		}
		var target windows.Handle
		err = windows.DuplicateHandle(windows.CurrentProcess(), h, app, &target, 0, false, windows.DUPLICATE_SAME_ACCESS)
		f.Close()
		if err != nil || uint32(target) >= 1<<24 {
			os.Exit(exitDupFail)
		}
		idx := i
		if len(paths) == 1 {
			idx = 0
		}
		// Low 24 bits: the handle; high bits: which disk (+1), for the name shown.
		os.Exit(int(uint32(target) | uint32(idx+1)<<24))
	}
	os.Exit(code)
	return true
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
	errorCancelled        = 1223
)

// elevatedOpen asks Windows for permission and returns the disk opened by the helper.
// path "" means search all disks for the card.
func elevatedOpen(path string) (*os.File, string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, "", err
	}
	params := fmt.Sprintf("%s %d", helperFlag, os.Getpid())
	if path != "" {
		params += ` "` + path + `"`
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	par, _ := windows.UTF16PtrFromString(params)
	sei := shellExecuteInfo{fMask: seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		lpVerb: verb, lpFile: file, lpParameters: par, nShow: windows.SW_HIDE}
	sei.cbSize = uint32(unsafe.Sizeof(sei))
	r, _, e := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if errno, ok := e.(syscall.Errno); ok && errno == errorCancelled {
			return nil, "", errCancelled
		}
		return nil, "", fmt.Errorf("couldn't get permission to read the card: %v", e)
	}
	defer windows.CloseHandle(sei.hProcess)
	windows.WaitForSingleObject(sei.hProcess, windows.INFINITE)
	var code uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &code); err != nil {
		return nil, "", err
	}
	log.Printf("card helper exit code %#x", code)
	switch code {
	case exitNoCard:
		return nil, "", errors.New("no DVR SD card found. Insert the card and press Search again")
	case exitOpen:
		return nil, "", fmt.Errorf("couldn't open %s", path)
	case exitBadArgs, exitDupFail, 0:
		return nil, "", fmt.Errorf("couldn't open the card (code %d)", code)
	}
	h := code & (1<<24 - 1)
	idx := int(code>>24) - 1
	name := path
	if name == "" {
		name = fmt.Sprintf(`\\.\PhysicalDrive%d`, idx)
	}
	return os.NewFile(uintptr(h), name), name, nil
}

// detectCard: if the app happens to run as administrator, read the disks directly;
// otherwise ask for permission once and let the helper search.
func detectCard() (dvr.DiskReader, string, error) {
	if d := dvr.DetectCards(); len(d.Found) > 0 {
		f, err := os.Open(d.Found[0])
		if err == nil {
			return f, d.Found[0], nil
		}
	}
	f, name, err := elevatedOpen("")
	if err != nil {
		return nil, "", err
	}
	return f, name, nil
}

func openDevice(path string) (dvr.DiskReader, error) {
	if !strings.HasPrefix(path, `\\.\`) {
		return nil, fmt.Errorf("permission denied opening %s", path)
	}
	f, _, err := elevatedOpen(path)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func reveal(path string) error {
	cmd := exec.Command("explorer")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer /select,"` + path + `"`}
	return cmd.Start() // explorer's exit code is meaningless
}
