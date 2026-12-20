// Package mobile is the bridge used by the Android app (built with `gomobile bind`).
// The app supplies a Device that reads sectors from the USB card reader; this package runs
// the same local web server as the desktop program, which the app shows in a WebView.
package mobile

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

// Device reads 512-byte sectors from the card. Implemented by the Android app.
type Device interface {
	// ReadSectors returns count*512 bytes starting at sector.
	ReadSectors(sector int64, count int32) ([]byte, error)
	// SectorCount returns the card's size in 512-byte sectors, or 0 if unknown.
	// Reads past the end are answered here without asking the card reader.
	SectorCount() int64
	Close() error
}

// Host is implemented by the Android app.
type Host interface {
	// FindCard looks for a connected card reader holding a DVR card (asking the user for
	// USB permission if needed) and returns it. Called when the viewer's Search button is
	// pressed.
	FindCard() (Device, error)
}

var (
	mu      sync.Mutex
	srv     *dvr.Server
	httpSrv *http.Server
	baseURL string
)

// Version returns the DVR Viewer version.
func Version() string { return dvr.Version }

// Start runs the viewer's server on a free localhost port and returns its URL.
// tempDir is where exported clips are kept until saved (the app's cache folder).
func Start(host Host, tempDir string) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if httpSrv != nil {
		return baseURL, nil
	}
	// Other apps on the phone can reach 127.0.0.1 too: the viewer only answers this app's
	// page, which gets the key through its start address (see dvr's guard).
	token := dvr.NewToken()
	s := dvr.NewServer(dvr.Options{
		Version:  dvr.Version,
		Platform: "android",
		TempDir:  tempDir,
		// The app's own files folder, next to its cache: place search's saved index.
		DataDir: filepath.Join(filepath.Dir(tempDir), "files"),
		Token:   token,
		Detect: func() (dvr.DiskReader, string, error) {
			if host == nil {
				return nil, "", errors.New("no card reader support")
			}
			d, err := host.FindCard()
			if err != nil {
				return nil, "", err
			}
			if d == nil {
				return nil, "", errors.New("no card reader found")
			}
			return newDevReader(d), "USB card reader", nil
		},
	})
	s.SetError("Plug in the card reader with the DVR's SD card, then press Search for SD card.")
	ln, err := dvr.ListenLocal(47816)
	if err != nil {
		return "", err
	}
	srv = s
	httpSrv = &http.Server{Handler: s.Handler()}
	baseURL = fmt.Sprintf("http://127.0.0.1:%d/?k=%s", ln.Addr().(*net.TCPAddr).Port, token)
	go httpSrv.Serve(ln)
	return baseURL, nil
}

// SetCard opens a card from a device the app has already connected to.
func SetCard(d Device, name string) error {
	mu.Lock()
	s := srv
	mu.Unlock()
	if s == nil {
		return errors.New("not started")
	}
	return s.OpenReader(newDevReader(d), name)
}

// CardRemoved tells the viewer the card reader was unplugged.
func CardRemoved(message string) {
	mu.Lock()
	s := srv
	mu.Unlock()
	if s != nil {
		s.CloseCard(message)
	}
}

// Stop shuts the server down and removes temporary export files.
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if httpSrv != nil {
		httpSrv.Close()
		httpSrv = nil
	}
	if srv != nil {
		srv.Shutdown()
		srv = nil
	}
}

// devReader adapts a Device to dvr.DiskReader.
type devReader struct {
	d       Device
	sectors int64 // card size in sectors; 0 = unknown
}

func newDevReader(d Device) *devReader {
	return &devReader{d: d, sectors: d.SectorCount()}
}

const maxSectorsPerRead = 2048 // 1 MiB

func (r *devReader) ReadAt(b []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	if off%512 != 0 || len(b)%512 != 0 {
		// Widen to whole sectors.
		start := off / 512 * 512
		end := (off + int64(len(b)) + 511) / 512 * 512
		tmp := make([]byte, end-start)
		n, err := r.ReadAt(tmp, start)
		avail := n - int(off-start)
		if avail < 0 {
			avail = 0
		}
		c := copy(b, tmp[off-start:off-start+int64(avail)])
		if c < len(b) && err == nil {
			err = io.ErrUnexpectedEOF
		}
		return c, err
	}
	sector := off / 512
	total := len(b) / 512
	var short error
	if r.sectors > 0 {
		// Past the end of the card: answer without a (possibly slow) failing USB read.
		if sector >= r.sectors {
			return 0, io.EOF
		}
		if sector+int64(total) > r.sectors {
			total = int(r.sectors - sector)
			short = io.EOF
		}
	}
	done := 0
	for done < total {
		n := min(maxSectorsPerRead, total-done)
		data, err := r.d.ReadSectors(sector+int64(done), int32(n))
		c := copy(b[done*512:], data)
		if err != nil {
			return done*512 + c, err
		}
		if c < n*512 {
			return done*512 + c, io.ErrUnexpectedEOF
		}
		done += n
	}
	if short != nil {
		return total * 512, short
	}
	return len(b), nil
}

func (r *devReader) Close() error { return r.d.Close() }
