package dvr

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A satellite layer with a transparent roads overlay: both are drawn, in order.
func TestMapLayers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 256, 256))
		if strings.HasPrefix(r.URL.Path, "/base/") {
			for i := range img.Pix {
				img.Pix[i] = []byte{0, 128, 0, 255}[i%4] // green photo
			}
		} else {
			for x := 0; x < 256; x++ { // a white road across an otherwise transparent tile
				img.Set(x, 128, color.RGBA{255, 255, 255, 255})
			}
		}
		png.Encode(w, img)
	}))
	defer srv.Close()
	t0 := time.Now()
	pts := []geoPoint{{t: t0, lat: 40.0, lon: -75.0}, {t: t0.Add(time.Minute), lat: 40.001, lon: -75.001}}
	m, err := newMapRenderer(pts, 640, 360, srv.URL+"/base/{z}/{y}/{x}|"+srv.URL+"/roads/{z}/{y}/{x}")
	if err != nil {
		t.Fatal(err)
	}
	if !m.TilesOK {
		t.Fatal("tiles not loaded")
	}
	green, white := 0, 0
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			c := m.base.RGBAAt(x, y)
			if c == (color.RGBA{0, 128, 0, 255}) {
				green++
			}
			if c == (color.RGBA{255, 255, 255, 255}) {
				white++
			}
		}
	}
	if green < 640*360/2 || white < 600 {
		t.Fatalf("green %d white %d", green, white)
	}
	if tileCredit("https://server.arcgisonline.com/x|y") == "" || maxTileZoom("https://basemap.nationalmap.gov/z") != 16 {
		t.Fatal("credit / zoom")
	}
	for _, r := range tileCredit("https://server.arcgisonline.com/") + tileCredit("https://basemap.nationalmap.gov/") {
		if _, ok := glyphs[r]; !ok && r != ' ' {
			t.Errorf("no glyph for %q", r)
		}
	}
}

// The map zooms so that the route fills it (within the margin), not to the nearest whole
// tile level.
func TestMapFitsRoute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		png.Encode(w, image.NewRGBA(image.Rect(0, 0, 256, 256)))
	}))
	defer srv.Close()
	t0 := time.Now()
	for _, size := range [][2]int{{960, 540}, {480, 810}, {536, 302}} {
		for _, d := range []float64{0.0005, 0.003, 0.02, 0.15} { // a few hundred metres to ~15 km
			pts := []geoPoint{{t: t0, lat: 40.0, lon: -75.0}, {t: t0.Add(time.Minute), lat: 40.0 + d*0.6, lon: -75.0 + d}}
			m, err := newMapRenderer(pts, size[0], size[1], srv.URL+"/{z}/{x}/{y}")
			if err != nil {
				t.Fatal(err)
			}
			ax, ay := m.px(pts[0])
			bx, by := m.px(pts[1])
			margin := 0.06*math.Min(float64(size[0]), float64(size[1])) + 10*m.scale
			fx := math.Abs(bx-ax) / (float64(size[0]) - 2*margin)
			fy := math.Abs(by-ay) / (float64(size[1]) - 2*margin)
			fill := math.Max(fx, fy)
			if fill > 1.001 || (m.z < 18 && fill < 0.99) {
				t.Errorf("%dx%d, %.4f°: zoom %.2f fills %.0f%% of the map", size[0], size[1], d, m.z, fill*100)
			}
			for _, x := range []float64{ax, bx} {
				if x < margin-1 || x > float64(size[0])-margin+1 {
					t.Errorf("route outside the map: %.0f", x)
				}
			}
		}
	}
}

// A tile server can't make the exporter decode a huge picture.
func TestTileLimits(t *testing.T) {
	big := image.NewGray(image.Rect(0, 0, 4000, 4))
	var b bytes.Buffer
	png.Encode(&b, big)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b.Bytes()) }))
	defer srv.Close()
	if _, err := fetchTile(srv.URL + "/big.png"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("a 4000-pixel tile was accepted: %v", err)
	}
}
