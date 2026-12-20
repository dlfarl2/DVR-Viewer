package dvr

// The DVR's own records beside the recordings (see docs/FORMAT.md):
//   - the tracking reports it keeps for a JT/T 808 server (position, speed and status
//     every few seconds whenever it's on), which outlast the video by months: they give
//     the routes of drives whose video has been recorded over, and the alarm and status
//     flags behind the DVR health panel;
//   - its log (start-ups, recording, video loss, the mobile module...).
// Both are in storage mode 1's header. The reports (a few hundred MB on a large card) are
// read once per opening, in the background, giving way to the viewer like the location
// index does.

import (
	"context"
	"encoding/binary"
	"math"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type jtPoint struct {
	T        int64 // recorder clock as if UTC, seconds
	Lat, Lon int32 // millionths of a degree, signed
	Kmh10    uint16
	Hdg      uint16
	Alarm    uint32
	Status   uint32
	Sats     uint8
	VLoss    uint32 // cameras with no video signal (bit n = camera n+1)
	Storage  uint16 // storage units with a fault
	HasVideo bool   // the video items were present
	good     bool   // a real position (see cleanReports)
}

// parseReport reads one JT/T 808 location report from a sector: a big-endian length,
// then the 0x0200 body.
func parseReport(s []byte) (jtPoint, bool) {
	var p jtPoint
	if len(s) < 30 {
		return p, false
	}
	n := int(binary.BigEndian.Uint16(s))
	if n < 28 || n > len(s)-2 {
		return p, false
	}
	b := s[2 : 2+n]
	t, ok := bcdTime(b[22:28])
	if !ok {
		return p, false
	}
	p.T = t.Unix()
	p.Alarm = binary.BigEndian.Uint32(b[0:])
	p.Status = binary.BigEndian.Uint32(b[4:])
	lat := int32(binary.BigEndian.Uint32(b[8:]))
	lon := int32(binary.BigEndian.Uint32(b[12:]))
	if p.Status&4 != 0 {
		lat = -lat
	}
	if p.Status&8 != 0 {
		lon = -lon
	}
	p.Lat, p.Lon = lat, lon
	p.Kmh10 = binary.BigEndian.Uint16(b[18:])
	p.Hdg = binary.BigEndian.Uint16(b[20:])
	for i := 28; i+2 <= len(b); {
		id, l := b[i], int(b[i+1])
		v := b[min(i+2, len(b)):min(i+2+l, len(b))]
		i += 2 + l
		switch {
		case id == 0x15 && len(v) == 4:
			p.VLoss, p.HasVideo = binary.BigEndian.Uint32(v), true
		case id == 0x17 && len(v) == 2:
			p.Storage = binary.BigEndian.Uint16(v)
		case id == 0x31 && len(v) == 1:
			p.Sats = v[0]
		}
	}
	return p, true
}

func bcdTime(b []byte) (time.Time, bool) {
	var v [6]int
	for i := 0; i < 6; i++ {
		hi, lo := int(b[i]>>4), int(b[i]&15)
		if hi > 9 || lo > 9 {
			return time.Time{}, false
		}
		v[i] = hi*10 + lo
	}
	if v[1] < 1 || v[1] > 12 || v[2] < 1 || v[2] > 31 || v[3] > 23 || v[4] > 59 || v[5] > 59 {
		return time.Time{}, false
	}
	return time.Date(2000+v[0], time.Month(v[1]), v[2], v[3], v[4], v[5], 0, time.UTC), true
}

func (p jtPoint) located() bool { return p.good }

// cleanReports marks the positions to use: located, one per second, and no impossible
// jumps. At start-up, before it has a fix, the DVR reports a fixed placeholder position
// (in China) as valid; the jump there and back gives it away. A run of 3 positions that
// agree with each other but not with the last good one is taken as the truth (a long
// gap, or a bad last position).
func cleanReports(pts []jtPoint) {
	last := -1
	var pending []int
	for i := range pts {
		p := &pts[i]
		p.good = false
		if p.Status&2 == 0 || (p.Lat == 0 && p.Lon == 0) || (last >= 0 && p.T == pts[last].T) {
			continue
		}
		if last < 0 || plausible(pts[last], *p) {
			p.good, last, pending = true, i, pending[:0]
			continue
		}
		if n := len(pending); n > 0 && !plausible(pts[pending[n-1]], *p) {
			pending = pending[:0]
		}
		if pending = append(pending, i); len(pending) >= 3 {
			for _, k := range pending {
				pts[k].good = true
			}
			last, pending = i, pending[:0]
		}
	}
}

// plausible: q could follow p (at most 250 km/h, allowing 1 km of GPS error).
func plausible(p, q jtPoint) bool {
	d := distM(float64(p.Lat)/1e6, float64(p.Lon)/1e6, float64(q.Lat)/1e6, float64(q.Lon)/1e6)
	dt := math.Max(1, float64(q.T-p.T))
	return d <= 1000+dt*250/3.6
}

type cardReports struct {
	card *Card
	act  *cardActivity

	mu      sync.RWMutex
	pts     []jtPoint // time order, once done
	done    bool
	running bool
	read    int // sectors read so far
	total   int
	stopped bool

	cancel context.CancelFunc
	fin    chan struct{}

	path string // where they're saved between openings ("" = not saved): reportcache.go
}

func newCardReports(c *Card, act *cardActivity, dir string) *cardReports {
	x := &cardReports{card: c, act: act}
	if dir != "" && !c.partial() {
		x.path = filepath.Join(dir, cardKey(c)+".reports.gz")
	}
	return x
}

// reportArea gives the reports' first sector and capacity, or ok false.
func (c *Card) reportArea() (first, count uint64, ok bool) {
	h := c.header
	if len(h) < 512 || h[511] != 1 {
		return 0, 0, false
	}
	hs := uint64(binary.LittleEndian.Uint32(h[72:]))
	if hs <= headerSector {
		return 0, 0, false
	}
	b, err := c.readSectors(hs, 1)
	if err != nil {
		return 0, 0, false
	}
	count = uint64(binary.LittleEndian.Uint32(b[8:]))
	first = uint64(binary.LittleEndian.Uint32(b[12:]))
	if first <= hs || first > hs+64 || count < 1000 || count > 16<<20 {
		first, count = hs+2, 2<<20 // read on until it's empty
	}
	return first, count, true
}

func (x *cardReports) start() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.running || x.done || x.stopped {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	x.running, x.cancel, x.fin = true, cancel, make(chan struct{})
	go x.run(ctx, x.fin)
}

func (x *cardReports) stop() {
	x.mu.Lock()
	x.stopped = true
	cancel, fin := x.cancel, x.fin
	x.mu.Unlock()
	if cancel != nil {
		cancel()
		<-fin
	}
}

// reportsWait waits before the next 1 MiB read. These reports only feed DVR health and
// routes without video, so they give way far more than the place index does: hardly at all
// while a video starts, a seek happens or a track loads, a trickle while one plays.
func (x *cardReports) reportsWait(ctx context.Context) bool {
	var wait time.Duration
	switch {
	case x.act.recent(3 * time.Second):
		wait = time.Second
	case x.act.busy.Load() > 0:
		wait = 250 * time.Millisecond
	default:
		wait = time.Millisecond
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (x *cardReports) run(ctx context.Context, fin chan struct{}) {
	defer close(fin)
	var pts []jtPoint
	complete := false
	var newest jtPoint // the latest report read, and where: to carry on from next time
	newestAt := int64(-1)
	var saved *reportFile
	var first, count uint64
	defer func() {
		sort.SliceStable(pts, func(i, j int) bool { return pts[i].T < pts[j].T })
		if complete && x.path != "" && newestAt >= 0 {
			x.save(pts, first, count, uint64(newestAt))
		}
		cleanReports(pts)
		x.mu.Lock()
		x.running, x.cancel = false, nil
		if complete {
			x.pts, x.done = pts, true
		}
		x.mu.Unlock()
	}()
	var ok bool
	if first, count, ok = x.card.reportArea(); !ok {
		complete = true
		return
	}
	// Saved from an earlier opening and still matching the card: only what the DVR has
	// written since (it writes them in order, round the area and back to the start).
	from := uint64(0)
	if f := x.load(first, count); f != nil {
		saved, pts = f, f.points()
		newest, newestAt = f.newest(), int64(f.At)
		from = (f.At + 1) % count
	}
	x.mu.Lock()
	x.total = int(count)
	if saved != nil {
		x.total = 0 // percent: see status
	}
	x.mu.Unlock()
	const chunk = 2048 // sectors (1 MiB) a read
	empty := 0
	for done := uint64(0); done < count; {
		if !x.reportsWait(ctx) {
			return
		}
		at := (from + done) % count
		n := int(min(chunk, count-done, count-at)) // not past the end of the area
		buf, _ := x.card.readSectors(first+at, n)
		older := false
		for i := 0; i+sectorSize <= len(buf); i += sectorSize {
			p, ok := parseReport(buf[i : i+sectorSize])
			if !ok {
				empty++
				continue
			}
			empty = 0
			if saved != nil && p.T < saved.NewestT-60 {
				older = true // round to what was read last time
				break
			}
			pts = append(pts, p)
			if p.T >= newest.T {
				newest, newestAt = p, int64(at)+int64(i/sectorSize)
			}
		}
		x.mu.Lock()
		x.read = int(done) + n
		x.mu.Unlock()
		// Caught up, the end of the card, or 32 MB of nothing (not used yet). After the saved
		// ones the DVR writes them back to back, so 1 MB of nothing means nothing newer.
		limit := 65536
		if saved != nil {
			limit = chunk
		}
		if older || len(buf) < n*sectorSize || (len(pts) > 0 && empty >= limit) {
			break
		}
		done += uint64(n)
	}
	complete = true
}

type reportsStatus struct {
	Done    bool `json:"done"`
	Percent int  `json:"percent"`
}

func (x *cardReports) status() reportsStatus {
	x.mu.RLock()
	defer x.mu.RUnlock()
	st := reportsStatus{Done: x.done}
	if x.done {
		st.Percent = 100
	} else if x.total > 0 {
		st.Percent = min(99, x.read*100/x.total)
	}
	return st
}

func (x *cardReports) points() []jtPoint {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.pts
}

// ---------- routes without video ----------

// RouteDrive is a drive found in the reports with no recording covering it.
type RouteDrive struct {
	Start  string  `json:"start"` // recorder clock
	End    string  `json:"end"`
	Km     float64 `json:"km"`
	TopKmh int     `json:"topKmh"`
	from   int     // index range in the points
	to     int
}

const routeGap = 5 * 60 // seconds without a report that end a drive

// routeDrives splits the reports into drives (moving, located) and keeps those that no
// recording covers.
func (x *cardReports) routeDrives() []RouteDrive {
	pts := x.points()
	// What the recordings cover: from each start until the next (at most 6 minutes).
	recs := x.card.Recordings
	type span struct{ a, b int64 }
	cov := make([]span, 0, len(recs))
	for i, r := range recs {
		a := r.Start.Unix()
		b := a + 6*60
		if i+1 < len(recs) {
			b = min(b, recs[i+1].Start.Unix())
		}
		cov = append(cov, span{a - 30, b + 30})
	}
	covered := func(t int64) bool {
		i := sort.Search(len(cov), func(i int) bool { return cov[i].b >= t })
		return i < len(cov) && cov[i].a <= t
	}
	var out []RouteDrive
	flush := func(from, to int) {
		if to-from < 5 {
			return
		}
		in, moving, n := 0, 0, 0
		d := RouteDrive{from: from, to: to}
		var km float64
		var q jtPoint
		lastGood := from
		for i := from; i < to; i++ {
			p := pts[i]
			if !p.located() {
				continue
			}
			n++
			lastGood = i
			if covered(p.T) {
				in++
			}
			if p.Kmh10 >= 50 {
				moving++
			}
			d.TopKmh = max(d.TopKmh, int(p.Kmh10/10))
			if n > 1 {
				km += distM(float64(q.Lat)/1e6, float64(q.Lon)/1e6, float64(p.Lat)/1e6, float64(p.Lon)/1e6) / 1000
			}
			q = p
		}
		if in*2 >= n || moving < 3 || km < 0.2 {
			return // has video, or never really moved
		}
		d.Km = math.Round(km*10) / 10
		d.Start = time.Unix(pts[from].T, 0).UTC().Format(timeLayout)
		d.End = time.Unix(pts[lastGood].T, 0).UTC().Format(timeLayout)
		out = append(out, d)
	}
	from, prev := -1, int64(0)
	for i, p := range pts {
		if !p.located() {
			continue
		}
		if from >= 0 && p.T-prev > routeGap {
			flush(from, i)
			from = -1
		}
		if from < 0 {
			from = i
		}
		prev = p.T
	}
	if from >= 0 {
		flush(from, len(pts))
	}
	return out
}

// RoutePoint is a position of a route drive, like TrackPoint.
type RoutePoint struct {
	Time    string  `json:"t"`
	Offset  float64 `json:"o"` // seconds from the drive's start
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Speed   int     `json:"kmh"`
	Heading int     `json:"hdg"`
}

// routePoints gives the located positions between start and end (recorder clock).
func (x *cardReports) routePoints(start, end string) []RoutePoint {
	a, err1 := time.Parse(timeLayout, start)
	b, err2 := time.Parse(timeLayout, end)
	out := []RoutePoint{}
	if err1 != nil || err2 != nil {
		return out
	}
	pts := x.points()
	i := sort.Search(len(pts), func(i int) bool { return pts[i].T >= a.Unix() })
	for ; i < len(pts) && pts[i].T <= b.Unix(); i++ {
		p := pts[i]
		if !p.located() {
			continue
		}
		out = append(out, RoutePoint{Time: time.Unix(p.T, 0).UTC().Format(timeLayout), Offset: float64(p.T - a.Unix()),
			Lat: float64(p.Lat) / 1e6, Lon: float64(p.Lon) / 1e6, Speed: int(p.Kmh10 / 10), Heading: int(p.Hdg) % 360})
	}
	return out
}

// routeRecs gives the route drives as index entries, for place search.
func (x *cardReports) routeRecs() []*idxRec {
	pts := x.points()
	var out []*idxRec
	for _, d := range x.routeDrives() {
		r := &idxRec{Key: "route:" + d.Start, Start: pts[d.from].T}
		for i := d.from; i < d.to; i++ {
			p := pts[i]
			if !p.located() {
				continue
			}
			r.P = append(r.P, int32(p.T-r.Start), p.Lat, p.Lon, int32(p.Kmh10/10), int32(p.Hdg%360), 0, 0, 0) // no G-sensor
		}
		out = append(out, r)
	}
	return out
}

// ---------- health ----------

type reportStats struct {
	Reports   int      `json:"reports"`
	From      string   `json:"from,omitempty"`
	To        string   `json:"to,omitempty"`
	AlarmBits [32]int  `json:"alarmBits"` // reports with each JT/T 808 alarm bit set
	VideoN    int      `json:"videoN"`    // reports carrying the video items
	CamLoss   [16]int  `json:"camLoss"`   // of those, reports with each camera's signal lost
	Storage   [12]int  `json:"storage"`   // reports with each storage unit's fault bit
	Located   int      `json:"located"`
	SatsMed   int      `json:"satsMedian"`
	LastLoss  []string `json:"lastLoss"` // per camera: the last report with its signal lost
}

func (x *cardReports) stats() reportStats {
	pts := x.points()
	st := reportStats{Reports: len(pts), LastLoss: make([]string, 16)}
	if len(pts) == 0 {
		return st
	}
	st.From = time.Unix(pts[0].T, 0).UTC().Format(timeLayout)
	st.To = time.Unix(pts[len(pts)-1].T, 0).UTC().Format(timeLayout)
	var sats [256]int
	for _, p := range pts {
		for b := 0; b < 32; b++ {
			if p.Alarm&(1<<b) != 0 {
				st.AlarmBits[b]++
			}
		}
		if p.HasVideo {
			st.VideoN++
			for c := 0; c < 16; c++ {
				if p.VLoss&(1<<c) != 0 {
					st.CamLoss[c]++
					st.LastLoss[c] = time.Unix(p.T, 0).UTC().Format(timeLayout)
				}
			}
		}
		for u := 0; u < 12; u++ {
			if p.Storage&(1<<u) != 0 {
				st.Storage[u]++
			}
		}
		if p.located() {
			st.Located++
			sats[p.Sats]++
		}
	}
	half, acc := st.Located/2, 0
	for s, n := range sats {
		if acc += n; acc > half {
			st.SatsMed = s
			break
		}
	}
	return st
}

// ---------- the DVR's log ----------

type LogEntry struct {
	Time    string `json:"t"`
	Msg     int    `json:"msg"` // message number (docs/FORMAT.md)
	Cat     int    `json:"cat"` // category: the recording type in force
	Channel int    `json:"ch"`
	Text    string `json:"text,omitempty"` // extra text some messages carry
	seq     int
}

// DVRLog reads the log, newest first.
func (c *Card) DVRLog() []LogEntry {
	if v, ok := logCache.Load(c); ok { // the card isn't written while open
		return v.([]LogEntry)
	}
	out := c.readDVRLog()
	logCache.Store(c, out)
	return out
}

var logCache sync.Map // *Card -> []LogEntry

func (c *Card) readDVRLog() []LogEntry {
	h := c.header
	out := []LogEntry{}
	if len(h) < 512 || h[511] != 1 {
		return out
	}
	hs := uint64(binary.LittleEndian.Uint32(h[60:]))
	if hs <= headerSector {
		return out
	}
	lh, err := c.readSectors(hs, 1)
	if err != nil {
		return out
	}
	first := uint64(binary.LittleEndian.Uint32(lh[8:]))
	last := uint64(binary.LittleEndian.Uint32(lh[12:]))
	if first <= hs || last < first || last-first > 4096 {
		return out
	}
	buf, _ := c.readSectors(first, int(last-first+1))
	for i := 0; i+32 <= len(buf); i += 32 {
		e := buf[i : i+32]
		t, ok := parseTime(e[2:8])
		if !ok || e[10] == 0 {
			continue
		}
		le := LogEntry{Time: t.Format(timeLayout), Msg: int(e[10]), Cat: int(e[11]),
			Channel: int(binary.LittleEndian.Uint16(e[8:])), seq: int(binary.LittleEndian.Uint16(e[0:]))}
		if le.Msg == 47 { // "GPS power ..." carries text
			le.Text = printable(e[12:28])
		}
		out = append(out, le)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

func printable(b []byte) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c == 0 {
			break
		}
		if c >= 32 && c < 127 {
			out = append(out, c)
		}
	}
	return string(out)
}
