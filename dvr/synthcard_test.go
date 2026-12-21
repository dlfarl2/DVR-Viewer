package dvr

// A made-up DVR card for the tests that need a whole card (exports, layouts, streams, the
// place index, the DVR log and reports). Nothing in it comes from a real card: the video is
// a test pattern (dvr/testdata, see dev/make-test-clips.sh), the drives are straight roads
// near 40.x, -105.x, and the times are neutral. It is built as a card would be laid out
// (docs/FORMAT.md) but only when read: each 64 KiB packet is made when asked for, so the
// "card" costs no memory and no disk.
//
// A developer with a real card can set DVR_TEST_IMAGE to run the same tests on it instead
// (see openTestCard).

import (
	"bytes"
	"embed"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"sync"
	"testing"
	"time"
)

//go:embed testdata/cam1080.h264 testdata/cam720.h264
var synthClipFS embed.FS

const (
	synthPktsPerSec = 8 // two 64 KiB packets a second for each of the 4 cameras
	synthDataStart  = headerSector + 1024
	synthReports    = 2048 // sectors in the made-up reports area
)

// testIDs names the recordings the image tests use, whichever card they run on: A, B, C
// and D follow one another (C has D right after it, D is a few seconds long, B ends and C
// starts with the car standing still); Other is on an earlier day; Gap is the first
// recording with video after some whose video was recorded over; Extra is anywhere else.
type testIDs struct{ A, B, C, D, Other, Gap, Extra int }

// realIDs are the recordings on the owner's full test card (DVR_TEST_IMAGE).
var realIDs = testIDs{A: 1432, B: 1433, C: 1434, D: 1435, Other: 751, Gap: 1430, Extra: 700}

type synthRec struct {
	start time.Time
	secs  int
	kind  int  // recording type: 1 normal, 3 cut short by the power going off
	gone  bool // recorded over: the list has it, the card doesn't
	drive int
	off   int // seconds from the start of the drive
	// set when laid out
	sector uint32
	end    uint32
}

func (r *synthRec) packets() int { return r.secs * synthPktsPerSec }

type knot struct{ g, kmh float64 }

// A road: straight east from a point, at a speed that changes between knots (km/h by second
// of the drive). dist is metres travelled; accel is m/s² (negative when braking).
type synthRoute struct {
	lat0, lon0 float64
	dist, kmh  []float64
	accel      []float64
}

func newSynthRoute(lat0, lon0 float64, knots []knot, secs int) *synthRoute {
	r := &synthRoute{lat0: lat0, lon0: lon0}
	speed := func(g float64) float64 { // km/h
		k := knots
		if g <= k[0].g {
			return k[0].kmh
		}
		for i := 1; i < len(k); i++ {
			if g <= k[i].g {
				f := (g - k[i-1].g) / (k[i].g - k[i-1].g)
				return k[i-1].kmh + f*(k[i].kmh-k[i-1].kmh)
			}
		}
		return k[len(k)-1].kmh
	}
	d := 0.0
	for g := 0; g <= secs+1; g++ {
		r.kmh = append(r.kmh, speed(float64(g)))
		r.dist = append(r.dist, d)
		d += (speed(float64(g)) + speed(float64(g+1))) / 2 / 3.6
		r.accel = append(r.accel, (speed(float64(g+1))-speed(float64(g)))/3.6)
	}
	return r
}

func (r *synthRoute) at(g int) (lat, lon, kmh, accel float64) {
	g = max(0, min(g, len(r.kmh)-1))
	lat = r.lat0
	lon = r.lon0 + r.dist[g]/(111320*math.Cos(r.lat0*math.Pi/180))
	return lat, lon, r.kmh[g], r.accel[g]
}

var (
	// Starts and stops, then 60 km/h; stands still from 0 to 10 s.
	profileShort = []knot{{0, 0}, {10, 0}, {40, 60}, {700, 60}, {740, 0}, {900, 0}}
	// Starts, one hard braking at 140 s, a stop that spans 576 s (where B ends and C starts).
	profileLong = []knot{{0, 0}, {25, 0}, {45, 50}, {140, 50}, {142, 5}, {165, 70}, {540, 70}, {552, 0}, {612, 0}, {640, 60}, {1200, 60}}
)

type synthCard struct {
	recs   []*synthRec
	routes []*synthRoute // by drive
	drives []synthDrive  // every drive, with or without video
	ids    testIDs
	head   []byte // the header, day index and recording list: 1024 sectors
	tail   []byte // the DVR log and the tracking reports
	tailAt int64  // where the tail is, in bytes
	size   int64
	gops   [2][][]byte // 1080p and 720p, a keyframe's worth each
	tone   []byte      // one 40 ms block of A-law sound
}

type synthDrive struct {
	start time.Time
	secs  int // how long the drive's reports go on
	route int
}

var (
	synthOnce sync.Once
	synthC    *synthCard
)

func synth() *synthCard {
	synthOnce.Do(func() { synthC = buildSynth() })
	return synthC
}

func splitGOPs(b []byte) [][]byte {
	var out [][]byte
	sps := []byte{0, 0, 0, 1, 0x67}
	var at []int
	for i := 0; i+len(sps) <= len(b); i++ {
		if bytes.Equal(b[i:i+len(sps)], sps) {
			at = append(at, i)
		}
	}
	for i, a := range at {
		end := len(b)
		if i+1 < len(at) {
			end = at[i+1]
		}
		out = append(out, b[a:end])
	}
	return out
}

// alaw encodes one 16-bit sample as G.711 A-law.
func alaw(s int16) byte {
	v := int(s)
	mask := byte(0xD5)
	if v < 0 {
		mask = 0x55
		v = -v - 1
	}
	v >>= 3
	var seg, mant int
	switch {
	case v >= 0x20:
		seg = 1
		for t := v >> 5; t > 1 && seg < 7; t >>= 1 {
			seg++
		}
		mant = (v >> seg) & 0x0f
	default:
		mant = (v >> 1) & 0x0f
	}
	return byte(seg<<4|mant) ^ mask
}

func buildSynth() *synthCard {
	c := &synthCard{}
	for i, name := range []string{"testdata/cam1080.h264", "testdata/cam720.h264"} {
		b, err := synthClipFS.ReadFile(name)
		if err != nil {
			panic(err)
		}
		c.gops[i] = splitGOPs(b)
	}
	c.tone = make([]byte, 320)
	for i := range c.tone {
		c.tone[i] = alaw(int16(6000 * math.Sin(2*math.Pi*float64(i)/8)))
	}
	day := func(m, d, h, mi int) time.Time { return time.Date(2026, time.Month(m), d, h, mi, 0, 0, time.UTC) }
	// Drives: 0 (June 14) and 2 (June 16) are short, 1 (June 15) is long; drive 3 (June 13)
	// has no video at all, only its tracking reports, as when the video has been recorded over.
	c.routes = []*synthRoute{
		newSynthRoute(40.010, -105.300, profileShort, 900),
		newSynthRoute(40.030, -105.250, profileLong, 1200),
		newSynthRoute(40.050, -105.200, profileLong, 1200),
		newSynthRoute(40.070, -105.150, profileShort, 900),
	}
	c.drives = []synthDrive{
		{day(6, 14, 8, 0), 864, 0},
		{day(6, 15, 9, 30), 870, 1},
		{day(6, 16, 9, 0), 696, 2},
		{day(6, 13, 10, 0), 600, 3},
	}
	add := func(drive, off, secs, kind int, gone bool) {
		c.recs = append(c.recs, &synthRec{start: c.drives[drive].start.Add(time.Duration(off) * time.Second),
			secs: secs, kind: kind, gone: gone, drive: drive, off: off})
	}
	add(0, 0, 288, 1, true) // 0, 1: recorded over
	add(0, 288, 288, 1, true)
	add(0, 576, 288, 3, false) // 2: Other, and the first with video
	add(1, 0, 288, 1, false)   // 3: A
	add(1, 288, 288, 1, false) // 4: B
	add(1, 576, 288, 1, false) // 5: C
	add(1, 864, 6, 3, false)   // 6: D
	add(2, 0, 288, 1, false)   // 7
	add(2, 288, 288, 1, false) // 8
	add(2, 576, 120, 3, false) // 9
	c.ids = testIDs{A: 3, B: 4, C: 5, D: 6, Other: 2, Gap: 2, Extra: 8}

	// Lay the recordings out one after the other from the start of the data area.
	sector := uint32(synthDataStart)
	for _, r := range c.recs {
		r.sector = sector
		r.end = sector + uint32(r.packets()*packetSectors) - 1
		sector = r.end + 1
	}
	logAt := (int64(sector) + 127) / 128 * 128
	c.tailAt = logAt * sectorSize
	repAt := logAt + 300
	c.head = c.buildHead(logAt, repAt)
	logBytes := c.buildLog()
	c.tail = make([]byte, (300+2+synthReports)*sectorSize)
	copy(c.tail, logBytes)
	copy(c.tail[300*sectorSize:], c.buildReports(repAt))
	c.size = c.tailAt + int64(len(c.tail))
	return c
}

func put3(b []byte, t time.Time) {
	b[0], b[1], b[2], b[3], b[4], b[5] = byte(t.Year()-1900), byte(t.Month()), byte(t.Day()), byte(t.Hour()), byte(t.Minute()), byte(t.Second())
}

func (c *synthCard) buildHead(logAt, repAt int64) []byte {
	h := make([]byte, 1024*sectorSize)
	copy(h, "Teswell")
	h[511] = 1
	u32 := binary.LittleEndian.PutUint32
	u32(h[8:], synthDataStart)
	u32(h[16:], c.recs[len(c.recs)-1].end)
	u32(h[28:], headerSector+2) // the day index is left empty: the viewer doesn't use it
	u32(h[36:], headerSector+8)
	binary.LittleEndian.PutUint16(h[44:], uint16(len(c.recs)))
	u32(h[60:], uint32(logAt))
	u32(h[72:], uint32(repAt))
	table := h[8*sectorSize:]
	for i, r := range c.recs {
		e := table[i*32:]
		binary.LittleEndian.PutUint16(e, uint16(i))
		e[2], e[4] = byte(r.kind), 0x0f
		put3(e[6:], r.start)
		u32(e[12:], r.sector)
		u32(e[16:], r.end)
		copy(e[22:], "000000")
	}
	return h
}

// The DVR's log: a header sector, then 32-byte entries (docs/FORMAT.md).
func (c *synthCard) buildLog() []byte {
	var ents [][32]byte
	add := func(t time.Time, ch, msg, cat int, text string) {
		var e [32]byte
		binary.LittleEndian.PutUint16(e[0:], uint16(len(ents)))
		put3(e[2:], t)
		binary.LittleEndian.PutUint16(e[8:], uint16(ch))
		e[10], e[11] = byte(msg), byte(cat)
		copy(e[12:], text)
		ents = append(ents, e)
	}
	for _, d := range c.drives[:3] {
		add(d.start, 0, 1, 1, "")                      // open device
		add(d.start, 4, 4, 1, "")                      // video loss, camera 4
		add(d.start, 0, 2, 1, "")                      // start record
		add(d.start.Add(40*time.Second), 0, 17, 1, "") // GPS position OK
		for s := 60; s < d.secs; s += 203 {
			t := d.start.Add(time.Duration(s) * time.Second)
			add(t, 0, 43, 1, "")
			add(t.Add(4*time.Second), 0, 45, 1, "")
			add(t.Add(8*time.Second), 0, 44, 1, "")
		}
	}
	sectors := (len(ents)*32 + sectorSize - 1) / sectorSize
	out := make([]byte, (1+sectors)*sectorSize)
	binary.LittleEndian.PutUint16(out[0:], 1)
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], uint16(len(ents)))
	binary.LittleEndian.PutUint16(out[6:], 4800)
	logAt := uint32(c.tailAt / sectorSize)
	binary.LittleEndian.PutUint32(out[8:], logAt+1)
	binary.LittleEndian.PutUint32(out[12:], logAt+uint32(sectors))
	for i, e := range ents {
		copy(out[sectorSize+i*32:], e[:])
	}
	return out
}

func bcd(v int) byte { return byte(v/10<<4 | v%10) }

// The tracking reports (JT/T 808 location reports, one per sector), one every 10 seconds
// while a drive lasts.
func (c *synthCard) buildReports(at int64) []byte {
	out := make([]byte, (2+synthReports)*sectorSize)
	binary.LittleEndian.PutUint32(out[8:], synthReports)
	binary.LittleEndian.PutUint32(out[12:], uint32(at+2))
	n := 0
	for _, d := range c.drives {
		rt := c.routes[d.route]
		for g := 0; g <= d.secs && n < synthReports; g += 10 {
			t := d.start.Add(time.Duration(g) * time.Second)
			lat, lon, kmh, _ := rt.at(g)
			b := make([]byte, 0, 40)
			b32 := func(v uint32) { b = binary.BigEndian.AppendUint32(b, v) }
			b32(0)
			b32(3 | 8) // ACC on, located, west
			b32(uint32(math.Round(lat * 1e6)))
			b32(uint32(math.Round(-lon * 1e6)))
			b = binary.BigEndian.AppendUint16(b, 1600)
			b = binary.BigEndian.AppendUint16(b, uint16(kmh*10))
			b = binary.BigEndian.AppendUint16(b, 90)
			b = append(b, bcd(t.Year()-2000), bcd(int(t.Month())), bcd(t.Day()), bcd(t.Hour()), bcd(t.Minute()), bcd(t.Second()))
			b = append(b, 0x15, 4, 0, 0, 0, 0) // no camera without a signal
			sats := byte(9)
			if g < 60 {
				sats = 5 + byte(g/20)
			}
			b = append(b, 0x31, 1, sats)
			s := out[(2+n)*sectorSize:]
			binary.BigEndian.PutUint16(s, uint16(len(b)))
			copy(s[2:], b)
			n++
		}
	}
	return out
}

func degMinText(v float64, deg int) string { // DDMM.MMMM or DDDMM.MMMM
	d := int(v)
	return fmt.Sprintf("%0*d%07.4f", deg, d, (v-float64(d))*60)
}

// packet makes packet i of recording r into buf (65536 zero bytes).
func (c *synthCard) packet(r *synthRec, i int, buf []byte) {
	sec, k := i/synthPktsPerSec, i%synthPktsPerSec
	cam, half := k/2, k%2
	t := r.start.Add(time.Duration(sec) * time.Second)
	binary.LittleEndian.PutUint16(buf[0:], uint16(i))
	put3(buf[2:], t)
	buf[8] = byte(cam)
	// The picture: a second of video, in two halves; camera 2 is 720p, the others 1080p.
	clip := c.gops[0]
	if cam == 1 {
		clip = c.gops[1]
	}
	g := clip[sec%len(clip)]
	v := g[:len(g)/2]
	if half == 1 {
		v = g[len(g)/2:]
	}
	// Sound is recorded with camera 1 only: 25 blocks a second, 12 and 13 in the halves.
	audio := 0
	if cam == 0 {
		audio = (12 + half) * 324
	}
	binary.LittleEndian.PutUint16(buf[10:], uint16(audio))
	lat, lon, kmh, accel := c.routes[r.drive].at(r.off + sec)
	copy(buf[12:], degMinText(lat, 2))
	buf[21] = 'N'
	copy(buf[22:], degMinText(-lon, 3))
	buf[32] = 'W'
	buf[34], buf[35] = byte(math.Round(kmh)), 25
	copy(buf[36:], "000000")
	buf[51] = 45 // heading east
	buf[52] = byte(int8(max(-100, min(100, math.Round(-accel/9.81*11.1)))))
	buf[54] = 11 // gravity
	copy(buf[packetHdrLen:], v)
	for q := 0; q < audio/324; q++ {
		blk := buf[packetSize-audio+q*324:]
		copy(blk, []byte{0, 1, 0xa0, 0})
		copy(blk[4:], c.tone)
	}
}

// fill writes the card's bytes at off into p (already zero).
func (c *synthCard) fill(p []byte, off int64) {
	end := off + int64(len(p))
	overlap := func(start int64, data []byte) {
		lo, hi := max(off, start), min(end, start+int64(len(data)))
		if lo < hi {
			copy(p[lo-off:hi-off], data[lo-start:hi-start])
		}
	}
	overlap(headerSector*sectorSize, c.head)
	overlap(c.tailAt, c.tail)
	var pkt [packetSize]byte
	for _, r := range c.recs {
		if r.gone {
			continue
		}
		start := int64(r.sector) * sectorSize
		lo, hi := max(off, start), min(end, start+int64(r.packets())*packetSize)
		for pos := lo; pos < hi; {
			i := int((pos - start) / packetSize)
			in := (pos - start) % packetSize
			clear(pkt[:])
			c.packet(r, i, pkt[:])
			n := copy(p[pos-off:hi-off], pkt[in:])
			pos += int64(n)
		}
	}
}

// synthDisk is the made-up card as a disk to read.
type synthDisk struct{ c *synthCard }

func (d synthDisk) ReadAt(p []byte, off int64) (int, error) {
	if off >= d.c.size {
		return 0, io.EOF
	}
	n := len(p)
	var err error
	if off+int64(n) > d.c.size {
		n, err = int(d.c.size-off), io.EOF
	}
	clear(p[:n])
	d.c.fill(p[:n], off)
	return n, err
}
func (synthDisk) Close() error { return nil }

// testDisk is the card the image tests run on: the made-up one, or, if DVR_TEST_IMAGE is
// set, that real card image (or partial image folder), with the recording numbers the tests
// use on it.
func testDisk(t *testing.T) (DiskReader, string, testIDs) {
	t.Helper()
	if img := os.Getenv("DVR_TEST_IMAGE"); img != "" {
		d, err := OpenSource(img)
		if err != nil {
			t.Fatal(err)
		}
		return d, img, realIDs
	}
	return synthDisk{synth()}, "made-up test card", synth().ids
}

// openTestCard opens the card the image tests run on (see testDisk).
func openTestCard(t *testing.T) (*Card, testIDs) {
	t.Helper()
	d, name, ids := testDisk(t)
	c, err := NewCard(d, name)
	if err != nil {
		t.Fatal(err)
	}
	return c, ids
}

// Checks of the made-up card itself: what the other tests rely on.
func TestSynthCard(t *testing.T) {
	c, err := NewCard(synthDisk{synth()}, "made-up")
	if err != nil {
		t.Fatal(err)
	}
	ids := synth().ids
	if len(c.Recordings) != 10 {
		t.Fatalf("%d recordings", len(c.Recordings))
	}
	for _, r := range c.Recordings {
		info, _ := c.Info(r.ID)
		want := r.ID >= 2
		if info.Available != want {
			t.Errorf("recording %d: available %v", r.ID, info.Available)
		}
		if want && (len(r.Cameras) != 4 || info.Duration < 1) {
			t.Errorf("recording %d: %+v", r.ID, info)
		}
	}
	if info, _ := c.Info(ids.C); math.Abs(info.Duration-287) > 1 {
		t.Errorf("C lasts %.0f s", info.Duration)
	}
	if info, _ := c.Info(ids.D); math.Abs(info.Duration-5) > 1 {
		t.Errorf("D lasts %.0f s", info.Duration)
	}
	// B ends standing still where C starts.
	b, _ := c.Track(ids.B)
	cc, _ := c.Track(ids.C)
	if len(b) < 100 || b[len(b)-1].Lat != cc[0].Lat || b[len(b)-1].Lon != cc[0].Lon || cc[0].Speed != 0 {
		t.Errorf("B's end %+v, C's start %+v", b[len(b)-1], cc[0])
	}
	// Sound: camera 1 only.
	if s := c.soundCams(c.byID[ids.B]); len(s) != 1 || s[0] != 0 {
		t.Errorf("sound on cameras %v", s)
	}
	if len(c.DVRLog()) == 0 {
		t.Error("no DVR log")
	}
	x := newCardReports(c, &cardActivity{}, "")
	x.run(t.Context(), make(chan struct{}))
	if len(x.points()) < 200 || len(x.routeDrives()) != 1 {
		t.Errorf("%d reports, %d drives without video", len(x.points()), len(x.routeDrives()))
	}
}
