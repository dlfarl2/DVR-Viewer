// DVR Viewer desktop program: reads a Teswell DVR SD card (or an image of one) and serves
// the viewer to the local web browser. The shared code lives in the dvr package.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

func main() {
	port := flag.Int("port", 8765, "port for the local web viewer")
	noBrowser := flag.Bool("no-browser", false, "don't open the browser automatically")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "DVR Viewer %s - view Teswell DVR SD cards in your browser\n\n", dvr.Version)
		fmt.Fprintf(os.Stderr, "Usage: dvrviewer [options] [card device or image file]\n\n")
		fmt.Fprintf(os.Stderr, "With no path, the SD card is found automatically.\n\nOptions:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	// The viewer only answers the browser it opens (see dvr's guard): the address includes a key.
	token := dvr.NewToken()
	s := dvr.NewServer(dvr.Options{Version: dvr.Version, Platform: "desktop", AllowPaths: true, UseFFmpeg: true, Token: token})
	if p := s.FFmpegPath(); p != "" {
		log.Printf("ffmpeg found at %s: MP4 export available", p)
	} else {
		log.Printf("ffmpeg not found: exports will be .mov (see README for adding MP4 export)")
	}
	if flag.NArg() > 0 {
		if err := s.OpenPath(flag.Arg(0)); err != nil {
			s.SetError(err.Error())
			log.Print(err)
		}
	} else {
		d := dvr.DetectCards()
		switch {
		case len(d.Found) > 0:
			if err := s.OpenPath(d.Found[0]); err != nil {
				s.SetError(err.Error())
				log.Print(err)
			}
		case d.PermissionHint:
			s.SetError("No SD card found that could be read. " + dvr.AdminHint())
			log.Print("No SD card found that could be read. " + dvr.AdminHint())
		default:
			msg := "No DVR SD card found. Insert the card (or attach a card image) and press Search again, or enter an image file path."
			s.SetError(msg)
			log.Print(msg)
		}
	}

	// Remove temporary export files when quitting with Ctrl+C or closing the window.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		s.Shutdown()
		os.Exit(0)
	}()

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatalf("Could not start on port %d (is DVR Viewer already running?): %v", *port, err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/?k=%s", *port, token)
	fmt.Printf("\nDVR Viewer %s is running at %s\nLeave this window open while you use it; press Ctrl+C to quit.\n\n", dvr.Version, url)
	if !*noBrowser {
		go openBrowser(url)
	}
	log.Fatal(http.Serve(ln, s.Handler()))
}

func openBrowser(url string) {
	time.Sleep(300 * time.Millisecond)
	var cmd *exec.Cmd
	user := os.Getenv("SUDO_USER")
	switch runtime.GOOS {
	case "darwin":
		if user != "" {
			cmd = exec.Command("sudo", "-u", user, "open", url)
		} else {
			cmd = exec.Command("open", url)
		}
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		if user != "" {
			cmd = exec.Command("sudo", "-u", user, "xdg-open", url)
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("Open this address in your browser:", url)
	}
}
