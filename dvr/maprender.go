package dvr

// Map frames for combined exports: street map tiles (OpenStreetMap by default) behind the
// route, with an arrow at the vehicle's position. Tiles are fetched only for the area shown
// (typically 10-20 tiles per export), with an identifying User-Agent, and kept in memory
// while DVR Viewer runs, per the OpenStreetMap tile usage policy.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// A map can have several layers, e.g. satellite photos with a roads and labels overlay:
// tile addresses separated by "|", drawn in order.
func tileLayers(tileURL string) []string {
	var out []string
	for _, u := range strings.Split(tileURL, "|") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		out = []string{defaultTileURL}
	}
	return out
}

// tileCredit is the attribution printed on the map for known tile services.
func tileCredit(tileURL string) string {
	switch {
	case strings.Contains(tileURL, "openstreetmap.org"):
		return "(c) OpenStreetMap contributors"
	case strings.Contains(tileURL, "arcgisonline.com"):
		return "Esri, Maxar, Earthstar Geographics"
	case strings.Contains(tileURL, "nationalmap.gov"):
		return "USGS The National Map"
	}
	return ""
}

// maxTileZoom: how close the map may zoom in (a street at 18; the USGS photos only go to 16).
func maxTileZoom(tileURL string) int {
	if strings.Contains(tileURL, "nationalmap.gov") {
		return 16
	}
	return 18
}

// scaleDown draws src into dst at f times its size (0.5 < f <= 1), averaging the source
// pixels that each destination pixel covers.
func scaleDown(dst, src *image.RGBA, f float64) {
	W, H := dst.Bounds().Dx(), dst.Bounds().Dy()
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	span := func(i, max int) (int, int) {
		a := int(float64(i) / f)
		b := int(math.Ceil(float64(i+1)/f)) - 1
		if b < a {
			b = a
		}
		return min(a, max-1), min(b, max-1)
	}
	for y := 0; y < H; y++ {
		y0, y1 := span(y, sh)
		for x := 0; x < W; x++ {
			x0, x1 := span(x, sw)
			var r, g, b, n int
			for sy := y0; sy <= y1; sy++ {
				o := src.PixOffset(x0, sy)
				for sx := x0; sx <= x1; sx++ {
					r += int(src.Pix[o])
					g += int(src.Pix[o+1])
					b += int(src.Pix[o+2])
					o += 4
					n++
				}
			}
			d := dst.PixOffset(x, y)
			dst.Pix[d], dst.Pix[d+1], dst.Pix[d+2], dst.Pix[d+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
}

type geoPoint struct {
	t        time.Time
	lat, lon float64
	kmh, hdg int
}

var tileCache sync.Map // url -> image.Image
var tileCount atomic.Int32

// Tiles are small (256 or 512 pixels square); anything much bigger isn't a map tile.
const maxTileBytes = 8 << 20
const maxTileSide = 2048

var tileClient = &http.Client{Timeout: 15 * time.Second}

func fetchTile(url string) (image.Image, error) {
	if v, ok := tileCache.Load(url); ok {
		return v.(image.Image), nil
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "DVRViewer/"+Version+" (Teswell DVR card viewer)")
	resp, err := tileClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("tile server: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxTileBytes {
		return nil, errors.New("tile server: tile too large")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width > maxTileSide || cfg.Height > maxTileSide {
		return nil, errors.New("tile server: tile too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// Keep the most recent tiles only (a few hundred MB at most over many exports).
	if tileCount.Add(1) > 1000 {
		tileCache.Range(func(k, _ any) bool { tileCache.Delete(k); return true })
		tileCount.Store(1)
	}
	tileCache.Store(url, img)
	return img, nil
}

// worldPx converts a position to Web Mercator pixel coordinates at zoom z (which may be
// fractional: between two tile levels).
func worldPx(lat, lon float64, z float64) (float64, float64) {
	n := 256 * math.Exp2(z)
	phi := lat * math.Pi / 180
	return (lon + 180) / 360 * n, (1 - math.Log(math.Tan(phi)+1/math.Cos(phi))/math.Pi) / 2 * n
}

type mapRenderer struct {
	w, h     int
	z        float64 // zoom; may be between tile levels
	ox, oy   float64 // world pixel of the image's top-left corner
	base     *image.RGBA
	pts      []geoPoint
	TilesOK  bool
	scale    float64
	frameBuf *image.RGBA
}

// newMapRenderer prepares the background (tiles + route) for a w x h map of the points.
func newMapRenderer(pts []geoPoint, w, h int, tileURL string) (*mapRenderer, error) {
	if len(pts) == 0 {
		return blankMap(w, h), nil
	}
	layers := tileLayers(tileURL)
	m := &mapRenderer{w: w, h: h, pts: pts, scale: math.Max(1, float64(h)/540)}
	// The closest zoom at which the whole route fits with a margin: not just whole tile
	// levels, so a route fills the map whatever its size. Tiles come from the next level up
	// (sharper) and are scaled down.
	minLat, maxLat, minLon, maxLon := 90.0, -90.0, 180.0, -180.0
	for _, p := range pts {
		minLat, maxLat = math.Min(minLat, p.lat), math.Max(maxLat, p.lat)
		minLon, maxLon = math.Min(minLon, p.lon), math.Max(maxLon, p.lon)
	}
	margin := 0.06*math.Min(float64(w), float64(h)) + 10*m.scale
	maxZ := float64(maxTileZoom(tileURL))
	x0, y0 := worldPx(maxLat, minLon, 0)
	x1, y1 := worldPx(minLat, maxLon, 0)
	m.z = maxZ
	if dx, dy := x1-x0, y1-y0; dx > 0 || dy > 0 {
		fit := math.Inf(1)
		if dx > 0 {
			fit = math.Min(fit, math.Log2((float64(w)-2*margin)/dx))
		}
		if dy > 0 {
			fit = math.Min(fit, math.Log2((float64(h)-2*margin)/dy))
		}
		m.z = math.Max(2, math.Min(maxZ, fit))
	}
	x0, y0 = worldPx(maxLat, minLon, m.z)
	x1, y1 = worldPx(minLat, maxLon, m.z)
	m.ox, m.oy = (x0+x1)/2-float64(w)/2, (y0+y1)/2-float64(h)/2

	// Tiles at level zt, drawn into a picture 1/f times larger, then scaled down by f.
	zt := int(math.Ceil(m.z - 1e-9))
	f := math.Exp2(m.z - float64(zt)) // 0.5 < f <= 1
	bw, bh := int(math.Ceil(float64(w)/f)), int(math.Ceil(float64(h)/f))
	box, boy := m.ox/f, m.oy/f // the big picture's top-left, in world pixels at zt
	big := image.NewRGBA(image.Rect(0, 0, bw, bh))
	draw.Draw(big, big.Bounds(), &image.Uniform{color.RGBA{223, 227, 232, 255}}, image.Point{}, draw.Src)
	n := int(math.Exp2(float64(zt)))
	okAll := true
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 2) // the tile policy asks for few parallel requests
	for ty := int(math.Floor(boy / 256)); ty <= int(math.Floor((boy+float64(bh)-1)/256)); ty++ {
		for tx := int(math.Floor(box / 256)); tx <= int(math.Floor((box+float64(bw)-1)/256)); tx++ {
			if ty < 0 || ty >= n {
				continue
			}
			wx := ((tx % n) + n) % n
			rep := strings.NewReplacer("{z}", fmt.Sprint(zt), "{x}", fmt.Sprint(wx), "{y}", fmt.Sprint(ty))
			dst := image.Pt(int(math.Round(float64(tx*256)-box)), int(math.Round(float64(ty*256)-boy)))
			wg.Add(1)
			go func() {
				defer wg.Done()
				imgs := make([]image.Image, len(layers))
				for i, l := range layers {
					sem <- struct{}{}
					img, err := fetchTile(rep.Replace(l))
					<-sem
					if err != nil {
						mu.Lock()
						okAll = false
						mu.Unlock()
						continue
					}
					imgs[i] = img
				}
				mu.Lock()
				defer mu.Unlock()
				for i, img := range imgs {
					if img == nil {
						continue
					}
					op := draw.Over // overlays (roads, labels) are transparent
					if i == 0 {
						op = draw.Src
					}
					draw.Draw(big, image.Rectangle{dst, dst.Add(image.Pt(256, 256))}, img, img.Bounds().Min, op)
				}
			}()
		}
	}
	wg.Wait()
	m.base = image.NewRGBA(image.Rect(0, 0, w, h))
	scaleDown(m.base, big, f)
	m.TilesOK = okAll
	// Route: dark outline, then blue line; start and end dots.
	s := m.scale
	for pass, wd := range []float64{9 * s, 6 * s} {
		c := color.RGBA{20, 50, 90, 255}
		if pass == 1 {
			c = color.RGBA{79, 156, 247, 255}
		}
		for i := 1; i < len(pts); i++ {
			ax, ay := m.px(pts[i-1])
			bx, by := m.px(pts[i])
			drawLine(m.base, ax, ay, bx, by, wd, c)
		}
	}
	sx, sy := m.px(pts[0])
	ex, ey := m.px(pts[len(pts)-1])
	for _, d := range []struct {
		x, y float64
		c    color.RGBA
	}{{sx, sy, color.RGBA{63, 185, 80, 255}}, {ex, ey, color.RGBA{255, 90, 82, 255}}} {
		fillCircle(m.base, d.x, d.y, 8*s, color.RGBA{255, 255, 255, 255})
		fillCircle(m.base, d.x, d.y, 6*s, d.c)
	}
	// Credit (required for OpenStreetMap tiles), or a note when tiles couldn't be loaded.
	ts := int(math.Max(1, math.Round(s*1.5)))
	note := tileCredit(tileURL)
	if !okAll {
		note = strings.TrimSpace("map partly unavailable (offline) " + note)
	}
	if note != "" {
		tw, th := textWidth(note, ts)+6*ts, 7*ts+6*ts
		fillRect(m.base, w-tw, h-th, tw, th, color.RGBA{255, 255, 255, 255})
		drawText(m.base, w-tw+3*ts, h-th+3*ts, note, ts, color.RGBA{40, 40, 40, 255})
	}
	m.frameBuf = image.NewRGBA(m.base.Bounds())
	return m, nil
}

// blankMap is shown for a clip without GPS positions (in a joined video whose other clips
// have them, so the layout stays the same).
func blankMap(w, h int) *mapRenderer {
	m := &mapRenderer{w: w, h: h, scale: math.Max(1, float64(h)/540)}
	m.base = image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m.base, m.base.Bounds(), &image.Uniform{color.RGBA{60, 64, 70, 255}}, image.Point{}, draw.Src)
	ts := int(math.Max(2, math.Round(m.scale*3)))
	msg := "no gps for this clip"
	drawText(m.base, (w-textWidth(msg, ts))/2, (h-7*ts)/2, msg, ts, color.RGBA{200, 200, 200, 255})
	m.frameBuf = image.NewRGBA(m.base.Bounds())
	return m
}

func (m *mapRenderer) px(p geoPoint) (float64, float64) {
	x, y := worldPx(p.lat, p.lon, m.z)
	return x - m.ox, y - m.oy
}

// at interpolates the position at time t.
func pointAt(pts []geoPoint, t time.Time) (geoPoint, bool) {
	if len(pts) == 0 {
		return geoPoint{}, false
	}
	if !t.After(pts[0].t) {
		return pts[0], true
	}
	last := pts[len(pts)-1]
	if !t.Before(last.t) {
		return last, true
	}
	lo, hi := 0, len(pts)-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if pts[mid].t.After(t) {
			hi = mid
		} else {
			lo = mid
		}
	}
	a, b := pts[lo], pts[hi]
	f := t.Sub(a.t).Seconds() / math.Max(1e-6, b.t.Sub(a.t).Seconds())
	p := geoPoint{t: t, lat: a.lat + (b.lat-a.lat)*f, lon: a.lon + (b.lon-a.lon)*f, kmh: a.kmh, hdg: a.hdg}
	if f >= 0.5 {
		p.kmh, p.hdg = b.kmh, b.hdg
	}
	return p, true
}

// frame returns the map with the vehicle's arrow at time t (valid until the next call).
func (m *mapRenderer) frame(t time.Time) *image.RGBA {
	copy(m.frameBuf.Pix, m.base.Pix)
	if p, ok := pointAt(m.pts, t); ok {
		x, y := m.px(p)
		drawArrow(m.frameBuf, x, y, p.hdg, m.scale)
	}
	return m.frameBuf
}

// trackBetween collects GPS fixes from from to to across recordings.
// A recording without a GPS fix (nofix.go) is left out when fixLog is given.
func (c *Card) trackBetween(from, to time.Time, fixLog func() fixVerdict) []geoPoint {
	var out []geoPoint
	for _, r := range c.recordingsIn(from.Add(-5*time.Second), to.Add(5*time.Second)) {
		pts, err := c.Track(r.ID)
		if err != nil {
			continue
		}
		if fixLog != nil && notShown(trackFixes(r, pts), fixLog()) {
			continue
		}
		for _, p := range pts {
			t, err := time.Parse(timeLayout, p.Time)
			if err != nil || t.Before(from.Add(-5*time.Second)) || t.After(to.Add(5*time.Second)) {
				continue
			}
			out = append(out, geoPoint{t: t, lat: p.Lat, lon: p.Lon, kmh: p.Speed, hdg: p.Heading})
		}
	}
	return out
}
