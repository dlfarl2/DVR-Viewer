// android-sim runs the viewer exactly as the Android app does (same mobile package,
// platform "android"), with a card image or partial image folder standing in for the USB
// card reader. Open the printed URL in a browser with a phone-sized window.
//
//	go run ./dev/android-sim ~/dvr-sample
//
// -card-gb N simulates a card of N GB in a USB reader: reads past its end fail slowly, as
// a real reader does, unless the app knows the card's size (-report-size=true, as the
// Android app does).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"sync"
	"time"

	"github.com/dlfarl2/dvr-viewer/dvr"
	"github.com/dlfarl2/dvr-viewer/mobile"
)

type fileDevice struct {
	mu      sync.Mutex
	r       dvr.DiskReader
	sectors int64 // card size reported to the app (0 = unknown)
	limit   int64 // simulated card size: reads past it fail slowly
	calls   int
}

func (f *fileDevice) ReadSectors(sector int64, count int32) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.limit > 0 && sector+int64(count) > f.limit {
		time.Sleep(2 * time.Second) // a USB reader timing out / resetting
		return nil, errors.New("simulated read past end of card")
	}
	b := make([]byte, int(count)*512)
	n, err := f.r.ReadAt(b, sector*512)
	if err == io.EOF {
		err = nil
	}
	return b[:n], err
}

func (f *fileDevice) SectorCount() int64 { return f.sectors }

func (f *fileDevice) Close() error { return f.r.Close() }

type host struct {
	path       string
	limit      int64
	reportSize bool
}

func (h host) FindCard() (mobile.Device, error) {
	r, err := dvr.OpenSource(h.path)
	if err != nil {
		return nil, err
	}
	d := &fileDevice{r: r, limit: h.limit}
	if h.reportSize {
		d.sectors = h.limit
	}
	return d, nil
}

func main() {
	cardGB := flag.Float64("card-gb", 0, "simulate a card of this size in a USB reader")
	reportSize := flag.Bool("report-size", true, "tell the app the card's size (as the Android app does)")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: android-sim [-card-gb N] <card image or partial image folder>")
		os.Exit(2)
	}
	tmp, err := os.MkdirTemp("", "android-sim-")
	if err != nil {
		log.Fatal(err)
	}
	h := host{path: flag.Arg(0), limit: int64(*cardGB * 1e9 / 512), reportSize: *reportSize}
	url, err := mobile.Start(h, tmp)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("Simulated Android viewer at", url)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	mobile.Stop()
	os.RemoveAll(tmp)
}
