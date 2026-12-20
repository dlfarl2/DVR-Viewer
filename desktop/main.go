// DVR Viewer as an installable desktop app: the same viewer and card reader as the
// browser version, shown in the app's own window (Wails, using the system's web view).
//
// The viewer is served by the dvr package on a private address (127.0.0.1, random port,
// secret cookie) and the window opens that address, so video streaming works exactly as
// in the browser version. Native dialogs (Save As, Open, the Mac password prompt for the
// SD card) are provided through dvr.NativeHooks.
//
// Build: see desktop/README.md (needs the build tags "desktop,production").
package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/dlfarl2/dvr-viewer/dvr"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/menu/keys"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// buildID is set by the build script, e.g. "build 3, c448364".
var buildID = "development build"

//go:embed build/appicon.png
var appIcon []byte

func main() {
	curLang = savedLanguage()        // the menus and dialogs start in the language last used
	if runHelper() || runUpdater() { // short-lived copies that open the card / apply an update
		return
	}
	logToFile()
	log.Printf("DVR Viewer %s (%s)", dvr.Version, buildID)
	var ctx context.Context // set when the window starts; needed by the dialogs

	token := dvr.NewToken()

	hooks := &dvr.NativeHooks{
		OpenDevice: openDevice,
		ChooseOpen: func(folder bool) (string, error) {
			if folder {
				return wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{
					Title: tr("Open a card image folder (with dvr-manifest.txt)")})
			}
			return wr.OpenFileDialog(ctx, wr.OpenDialogOptions{Title: tr("Open a card image file")})
		},
		ChooseSave: func(name string) (string, error) {
			return wr.SaveFileDialog(ctx, wr.SaveDialogOptions{Title: tr("Save exported video"),
				DefaultFilename: name, DefaultDirectory: defaultSaveDir(), CanCreateDirectories: true})
		},
		ChooseFolder: func(title string) (string, error) {
			return wr.OpenDirectoryDialog(ctx, wr.OpenDialogOptions{Title: tr(title),
				DefaultDirectory: defaultSaveDir(), CanCreateDirectories: true})
		},
		OpenURL:     func(u string) error { wr.BrowserOpenURL(ctx, u); return nil },
		Reveal:      reveal,
		SetLanguage: setLanguage,
	}
	if !isMac {
		// The Mac's web view takes the window full screen itself; elsewhere the video only
		// fills the window, so the window follows. Wails leaves the menu bar showing in full
		// screen there, so it's hidden first and shown again afterwards.
		hooks.WindowFullscreen = func(on bool) {
			if on {
				showMenuBar(false)
				wr.WindowFullscreen(ctx)
			} else {
				wr.WindowUnfullscreen(ctx)
				showMenuBar(true)
			}
		}
	}
	if canInstallUpdates() {
		hooks.InstallUpdate = func(file string) error {
			return installUpdate(file, func() { wr.Quit(ctx) })
		}
	}
	s := dvr.NewServer(dvr.Options{Version: dvr.Version, Platform: "desktop", AllowPaths: true,
		UseFFmpeg: true, Native: hooks, Token: token, Detect: detectCard, UpdateFile: updateFileKind})
	if p := s.FFmpegPath(); p != "" {
		log.Printf("ffmpeg found at %s: MP4 export available", p)
	}
	if len(os.Args) > 1 && !isMacProcessArg(os.Args[1]) {
		if err := s.OpenPath(os.Args[1]); err != nil {
			s.SetError(err.Error())
		}
	} else {
		s.SetError("") // the viewer asks to search for the card
	}

	ln, err := dvr.ListenLocal(47815)
	if err != nil {
		log.Fatal(err)
	}
	go http.Serve(ln, s.Handler())
	start := fmt.Sprintf("http://%s/?k=%s", ln.Addr(), token)

	// The window's own page just moves on to the viewer's address.
	loader := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><style>html{background:#111}</style></head>`+
			`<body><script>location.replace(%q)</script></body></html>`, start)
	})

	appMenu := menu.NewMenu()
	if isMac {
		appMenu.Append(menu.AppMenu())
	}
	file := appMenu.AddSubmenu("File")
	file.AddText("Open SD Card / Image…", keys.CmdOrCtrl("o"), func(*menu.CallbackData) {
		wr.WindowExecJS(ctx, `typeof openSourceDialog === 'function' && openSourceDialog('')`)
	})
	// For the developer tools' partial card images; not in the open dialog.
	file.AddText("Open Card Image Folder…", nil, func(*menu.CallbackData) {
		wr.WindowExecJS(ctx, `typeof openCardFolder === 'function' && openCardFolder()`)
	})
	if !isMac {
		file.AddSeparator()
		file.AddText("Quit", keys.CmdOrCtrl("q"), func(*menu.CallbackData) { wr.Quit(ctx) })
	}
	if isMac {
		// Copy and paste in the text fields need these on a Mac; elsewhere the window handles
		// them itself (and Wails would show Edit as an empty, unnamed menu).
		appMenu.Append(menu.EditMenu())
		appMenu.Append(menu.WindowMenu())
	}
	// Help: the page's keyboard shortcuts sheet, and (outside the Mac, whose app menu has
	// its own About) a short About box.
	help := appMenu.AddSubmenu("Help")
	help.AddText("Keyboard Shortcuts", nil, func(*menu.CallbackData) {
		wr.WindowExecJS(ctx, `typeof showKeys === 'function' && showKeys()`)
	})
	if !isMac {
		help.AddSeparator()
		help.AddText("About DVR Viewer", nil, func(*menu.CallbackData) {
			wr.WindowExecJS(ctx, `typeof showAbout === 'function' && showAbout()`)
		})
	}

	err = wails.Run(&options.App{
		Title:            "DVR Viewer",
		Width:            1280,
		Height:           820,
		MinWidth:         720,
		MinHeight:        500,
		BackgroundColour: &options.RGBA{R: 17, G: 17, B: 17, A: 255},
		AssetServer:      &assetserver.Options{Handler: loader},
		Menu:             appMenu,
		OnStartup:        func(c context.Context) { ctx = c },
		OnDomReady: func(context.Context) {
			// The menus are built in English: put them in the language last used. The page
			// says which language it shows as soon as it starts.
			if l := currentLang(); l != "en" {
				relabelMenus(menuLabels("en", l))
			}
		},
		OnShutdown: func(context.Context) { s.Shutdown() },
		Mac: &mac.Options{
			About: &mac.AboutInfo{Title: "DVR Viewer " + dvr.Version, Icon: appIcon,
				Message: buildID + "\n\nPlays the recordings on Teswell vehicle DVR SD cards.\nhttps://github.com/dlfarl2/DVR-Viewer"},
			Preferences: &mac.Preferences{FullscreenEnabled: mac.Enabled},
		},
		Windows: &windows.Options{},
		Linux:   &linux.Options{ProgramName: "DVR Viewer", Icon: appIcon},
	})
	if err != nil {
		log.Fatal(err)
	}
}

// Finder passes "-psn_…" when launching older apps; ignore it.
func isMacProcessArg(a string) bool { return len(a) > 5 && a[:5] == "-psn_" }

func defaultSaveDir() string {
	home, _ := os.UserHomeDir()
	for _, d := range []string{"Movies", "Videos", "Downloads"} {
		p := filepath.Join(home, d)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return home
}

// logToFile keeps a log for troubleshooting, since an app has no Terminal window.
func logToFile() {
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "DVR Viewer")
	os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "dvrviewer.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		log.SetOutput(f)
	}
}
