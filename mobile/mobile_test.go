package mobile

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

// fileDevice stands in for the Android USB reader, backed by a card image or partial
// image folder (DVR_TEST_IMAGE).
type fileDevice struct {
	mu      sync.Mutex
	r       dvr.DiskReader
	sectors int64 // simulated card size (0 = unknown)
	calls   int
}

func (f *fileDevice) ReadSectors(sector int64, count int32) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	b := make([]byte, int(count)*512)
	n, err := f.r.ReadAt(b, sector*512)
	if err == io.EOF {
		err = nil
	}
	return b[:n], err
}

func (f *fileDevice) SectorCount() int64 { return f.sectors }

func (f *fileDevice) Close() error { return f.r.Close() }

type testHost struct{ path string }

func (h testHost) FindCard() (Device, error) {
	r, err := dvr.OpenSource(h.path)
	if err != nil {
		return nil, err
	}
	return &fileDevice{r: r}, nil
}

func TestBridge(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	start, err := Start(testHost{img}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer Stop()
	// Like the app's WebView: open the start address (with its key) to get the cookie.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	url, _, _ := strings.Cut(start, "?")
	if resp, err := http.Get(url + "api/status"); err != nil || resp.StatusCode != 403 {
		t.Fatalf("without the key: %v %v", resp.StatusCode, err)
	}
	if resp, err := client.Get(start); err != nil || resp.StatusCode != 200 {
		t.Fatalf("start address: %v", err)
	}
	get := func(path string) map[string]any {
		resp, err := client.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v map[string]any
		json.NewDecoder(resp.Body).Decode(&v)
		return v
	}
	if st := get("api/status"); st["platform"] != "android" || st["source"] != nil {
		t.Fatalf("unexpected status before detect: %v", st)
	}
	if d := get("api/detect"); d["source"] != "USB card reader" {
		t.Fatalf("detect: %v", d)
	}
	st := get("api/status")
	t.Logf("status after detect: %v", st)
	if st["count"].(float64) == 0 {
		t.Fatal("no recordings")
	}
	// Stream a little video through the device adapter.
	resp, err := client.Get(url + "api/stream?id=1434&camera=0&t=0")
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64*1024)
	n, _ := io.ReadFull(resp.Body, buf)
	resp.Body.Close()
	if resp.StatusCode != 200 || n < len(buf) {
		t.Fatalf("stream: status %d, %d bytes", resp.StatusCode, n)
	}
	CardRemoved("Card reader unplugged.")
	if st := get("api/status"); !strings.Contains(st["error"].(string), "unplugged") {
		t.Fatalf("after removal: %v", st)
	}
}

func TestPastEnd(t *testing.T) {
	img := os.Getenv("DVR_TEST_IMAGE")
	if img == "" {
		t.Skip("DVR_TEST_IMAGE not set")
	}
	src, err := dvr.OpenSource(img)
	if err != nil {
		t.Fatal(err)
	}
	f := &fileDevice{r: src, sectors: 22325248} // size of the packed test card data
	r := newDevReader(f)
	buf := make([]byte, 1<<20)
	if n, err := r.ReadAt(buf, 300000000*512); n != 0 || err != io.EOF || f.calls != 0 {
		t.Fatalf("past end: n=%d err=%v calls=%d", n, err, f.calls)
	}
	if n, err := r.ReadAt(buf, (22325248-4)*512); n != 4*512 || err != io.EOF {
		t.Fatalf("straddling end: n=%d err=%v", n, err)
	}
	if n, err := r.ReadAt(buf, 20480000*512); n != len(buf) || err != nil {
		t.Fatalf("inside: n=%d err=%v", n, err)
	}
}
