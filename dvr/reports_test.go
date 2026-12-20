package dvr

import (
	"context"
	"encoding/binary"
	"testing"
	"time"
)

// report builds one sector as the DVR writes a location report.
func report(t time.Time, lat, lon float64, kmh10, hdg uint16, status uint32, tlv ...byte) []byte {
	body := make([]byte, 28, 64)
	binary.BigEndian.PutUint32(body[0:], 1<<7) // undervoltage alarm
	binary.BigEndian.PutUint32(body[4:], status)
	binary.BigEndian.PutUint32(body[8:], uint32(int32(lat*1e6)))
	binary.BigEndian.PutUint32(body[12:], uint32(int32(lon*1e6)))
	binary.BigEndian.PutUint16(body[18:], kmh10)
	binary.BigEndian.PutUint16(body[20:], hdg)
	bcd := func(v int) byte { return byte(v/10<<4 | v%10) }
	copy(body[22:], []byte{bcd(t.Year() - 2000), bcd(int(t.Month())), bcd(t.Day()), bcd(t.Hour()), bcd(t.Minute()), bcd(t.Second())})
	body = append(body, tlv...)
	s := make([]byte, sectorSize)
	binary.BigEndian.PutUint16(s, uint16(len(body)))
	copy(s[2:], body)
	return s
}

func TestParseReport(t *testing.T) {
	at := time.Date(2026, 5, 3, 14, 22, 9, 0, time.UTC)
	s := report(at, 40.123456, 74.5, 653, 271, 2|8,
		0x15, 4, 0, 0, 0, 8, // camera 4 has no signal
		0x17, 2, 0, 1, // storage 1 fault
		0x31, 1, 14) // 14 satellites
	p, ok := parseReport(s)
	if !ok {
		t.Fatal("not parsed")
	}
	if p.T != at.Unix() || p.Lat != 40123456 || p.Lon != -74500000 || p.Kmh10 != 653 || p.Hdg != 271 {
		t.Errorf("got %+v", p)
	}
	if p.Alarm != 1<<7 || p.VLoss != 8 || !p.HasVideo || p.Storage != 1 || p.Sats != 14 {
		t.Errorf("items: %+v", p)
	}
	// Not reports: empty, a length past the sector, a bad time.
	if _, ok := parseReport(make([]byte, sectorSize)); ok {
		t.Error("empty sector parsed")
	}
	bad := report(at, 1, 1, 0, 0, 2)
	binary.BigEndian.PutUint16(bad, 600)
	if _, ok := parseReport(bad); ok {
		t.Error("overlong length parsed")
	}
	bad = report(at, 1, 1, 0, 0, 2)
	bad[2+22+1] = 0x13 // month 13
	if _, ok := parseReport(bad); ok {
		t.Error("month 13 parsed")
	}
}

func TestBCDTime(t *testing.T) {
	if tm, ok := bcdTime([]byte{0x26, 0x12, 0x31, 0x23, 0x59, 0x58}); !ok || tm != time.Date(2026, 12, 31, 23, 59, 58, 0, time.UTC) {
		t.Errorf("got %v %v", tm, ok)
	}
	for _, b := range [][]byte{
		{0x26, 0x00, 0x01, 0, 0, 0}, // month 0
		{0x26, 0x01, 0x32, 0, 0, 0}, // day 32
		{0x26, 0x01, 0x01, 0x24, 0, 0},
		{0x26, 0x01, 0x01, 0, 0x60, 0},
		{0x2A, 0x01, 0x01, 0, 0, 0}, // not BCD
	} {
		if _, ok := bcdTime(b); ok {
			t.Errorf("% x accepted", b)
		}
	}
}

// The placeholder position the DVR reports before its first fix is dropped, as are
// unlocated reports and repeats of the same second; a real move to a new place is kept
// once three positions agree on it.
func TestCleanReports(t *testing.T) {
	const located = 2
	p := func(sec int64, lat, lon float64, status uint32) jtPoint {
		return jtPoint{T: 1_700_000_000 + sec, Lat: int32(lat * 1e6), Lon: int32(lon * 1e6), Status: status}
	}
	pts := []jtPoint{
		p(0, 40.0000, -74.0000, located),
		p(1, 40.0001, -74.0000, located),
		p(1, 40.0002, -74.0000, located),  // same second
		p(2, 22.6306, 113.9311, located),  // placeholder
		p(3, 40.0003, -74.0000, 0),        // not located
		p(4, 40.0004, -74.0000, located),  // good again
		p(10000, 35.0, -80.0, located),    // a long gap later, somewhere new...
		p(10001, 35.0001, -80.0, located), // ...and it agrees with itself
		p(10002, 35.0002, -80.0, located), //
		p(10003, 22.6306, 113.9311, located),
	}
	cleanReports(pts)
	want := []bool{true, true, false, false, false, true, true, true, true, false}
	for i := range pts {
		if pts[i].good != want[i] {
			t.Errorf("point %d: good %v, want %v", i, pts[i].good, want[i])
		}
	}
}

// track makes one fix a second from a list of (km/h, heading) pairs.
func track(sp ...[2]int) []evPoint {
	out := make([]evPoint, len(sp))
	for i, v := range sp {
		out[i] = evPoint{T: int64(i), Kmh: v[0], Hdg: v[1]}
	}
	return out
}

func steady(n, kmh, hdg int) [][2]int {
	out := make([][2]int, n)
	for i := range out {
		out[i] = [2]int{kmh, hdg}
	}
	return out
}

func TestDetectBrake(t *testing.T) {
	// 60 → 20 km/h in 3 s: about 0.38 g; then a gentle 0.1 g slow-down later.
	sp := steady(5, 60, 90)
	sp = append(sp, [2]int{47, 90}, [2]int{33, 90}, [2]int{20, 90})
	sp = append(sp, steady(10, 20, 90)...)
	for k := 20; k > 0; k -= 2 {
		sp = append(sp, [2]int{k + 15, 90})
	}
	ev := detectEvents(track(sp...), sensFor("normal", "off"))
	if len(ev) != 1 || ev[0].Kind != "brake" || ev[0].FromKmh != 60 || ev[0].ToKmh != 20 || ev[0].G < 0.35 || ev[0].G > 0.40 {
		t.Fatalf("got %+v", ev)
	}
	if ev := detectEvents(track(sp...), sensFor("high", "off")); len(ev) != 0 {
		t.Errorf("the high threshold found %+v", ev)
	}
	// A fix dropping to 0 for a second and back is a glitch, not a 3 g stop.
	gl := append(steady(5, 80, 90), [2]int{0, 90}, [2]int{0, 90}, [2]int{80, 90}, [2]int{80, 90})
	if ev := detectEvents(track(gl...), sensFor("low", "off")); len(ev) != 0 {
		t.Errorf("glitch found %+v", ev)
	}
}

func TestDetectTurn(t *testing.T) {
	// 40 km/h turning 30° a second for 4 s: 11.1 m/s × 0.52 rad/s ≈ 0.59 g.
	sp := steady(5, 40, 0)
	for h := 30; h <= 120; h += 30 {
		sp = append(sp, [2]int{40, h})
	}
	sp = append(sp, steady(5, 40, 120)...)
	ev := detectEvents(track(sp...), sensFor("off", "normal"))
	if len(ev) != 1 || ev[0].Kind != "turn" || ev[0].G < 0.5 || ev[0].G > 0.65 {
		t.Fatalf("got %+v", ev)
	}
	// Heading wobbling back and forth by 20° each second (GPS jitter) is no turn,
	// even though each single second looks like a hard one.
	wob := steady(3, 50, 100)
	for i := 0; i < 10; i++ {
		wob = append(wob, [2]int{50, 100 + 20*(i%2)})
	}
	if ev := detectEvents(track(wob...), sensFor("off", "low")); len(ev) != 0 {
		t.Errorf("jitter found %+v", ev)
	}
	// Too slow to count.
	slow := steady(3, 10, 0)
	for h := 30; h <= 180; h += 30 {
		slow = append(slow, [2]int{10, h})
	}
	if ev := detectEvents(track(slow...), sensFor("off", "low")); len(ev) != 0 {
		t.Errorf("slow turn found %+v", ev)
	}
}

func TestTrackEventsOff(t *testing.T) {
	var pts []TrackPoint
	for i, v := range append(steady(5, 60, 0), [2]int{40, 30}, [2]int{25, 60}, [2]int{15, 90}, [2]int{15, 120}) {
		pts = append(pts, TrackPoint{Offset: float64(i), Speed: v[0], Heading: v[1]})
	}
	if ev := TrackEvents(pts, "low", "off"); len(ev) != 1 || ev[0].Kind != "brake" || ev[0].Offset != 3 {
		t.Errorf("brake: %+v", ev)
	}
	for _, e := range TrackEvents(pts, "off", "off") {
		t.Errorf("found %+v with both off", e)
	}
}

func TestPrintable(t *testing.T) {
	if s := printable([]byte("ON\x01ok\x00junk")); s != "ONok" {
		t.Errorf("got %q", s)
	}
}

// On a real card image: the log reads, newest first, with known messages, and the
// reports split into drives.
func TestCardLogAndReports(t *testing.T) {
	c, err := OpenCard(testImage(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	log := c.DVRLog()
	if len(log) == 0 {
		t.Skip("no DVR log on this image")
	}
	for i, e := range log {
		if e.Msg < 1 || e.Msg > 255 || e.Cat < 0 {
			t.Fatalf("entry %d: %+v", i, e)
		}
		if i > 0 && e.Time > log[i-1].Time {
			t.Fatalf("not newest first at %d", i)
		}
	}
	x := newCardReports(c, &cardActivity{}, "")
	x.run(t.Context(), make(chan struct{}))
	if !x.status().Done {
		t.Fatal("reports not done")
	}
	pts := x.points()
	if len(pts) == 0 {
		t.Skip("no reports on this image")
	}
	for _, d := range x.routeDrives() {
		a, _ := time.Parse(timeLayout, d.Start)
		b, _ := time.Parse(timeLayout, d.End)
		if !b.After(a) || b.Sub(a) > 24*time.Hour || d.Km < 0.2 || d.Km > 2000 {
			t.Errorf("odd drive %+v", d)
		}
	}
}

// The reports are saved after a full read; the next opening reads only what's new (here:
// nothing) and gives the same reports. A card whose sector no longer matches reads all.
func TestReportCache(t *testing.T) {
	c, err := OpenCard(testImage(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, _, ok := c.reportArea(); !ok {
		t.Skip("no reports on this image")
	}
	dir := t.TempDir()
	read := func() (*cardReports, time.Duration) {
		x := newCardReports(c, &cardActivity{}, dir)
		t0 := time.Now()
		x.run(t.Context(), make(chan struct{}))
		return x, time.Since(t0)
	}
	a, ta := read()
	b, tb := read()
	if len(a.points()) == 0 || len(a.points()) != len(b.points()) {
		t.Fatalf("first %d reports, then %d", len(a.points()), len(b.points()))
	}
	if b.read > 4096 {
		t.Errorf("second opening read %d sectors", b.read)
	}
	t.Logf("%d reports: %v full, %v from the saved file (%d sectors read)", len(a.points()), ta, tb, b.read)
	// The saved file says the latest report is elsewhere: no match, read all again.
	f := a.load(0, 0)
	if f != nil {
		t.Fatal("loaded for another area")
	}
}

// A track read for playing gives the index exactly what the indexer would have read.
func TestAddTrackMatchesIndexer(t *testing.T) {
	c, err := OpenCard(testImage(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var r *Recording
	for _, x := range c.Recordings {
		if pts, _ := c.Track(x.ID); len(pts) > 100 {
			r = x
			break
		}
	}
	if r == nil {
		t.Skip("no recording with GPS")
	}
	a := newPlaceIndex(c, "", &cardActivity{})
	a.prefer([]*Recording{r})
	ctx, cancel := context.WithCancel(t.Context())
	a.mu.Lock()
	a.running = true
	a.mu.Unlock()
	go func() { // stop once r is indexed
		for {
			a.mu.RLock()
			_, ok := a.recs[recKey(r)]
			a.mu.RUnlock()
			if ok {
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	a.run(ctx, make(chan struct{}))
	b := newPlaceIndex(c, "", &cardActivity{})
	pts, _ := c.Track(r.ID)
	b.addTrack(r, pts)
	pa, pb := a.recs[recKey(r)].P, b.recs[recKey(r)].P
	if len(pa) == 0 || len(pa) != len(pb) {
		t.Fatalf("indexer %d values, from the track %d", len(pa), len(pb))
	}
	for i := range pa {
		if pa[i] != pb[i] {
			t.Fatalf("value %d: %d vs %d", i, pa[i], pb[i])
		}
	}
}
